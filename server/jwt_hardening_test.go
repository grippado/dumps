package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ecParts(t *testing.T, s ecSigner, header, claims map[string]any) (string, []byte) {
	t.Helper()
	signing := enc(header) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signing))
	return signing, sum[:]
}

func TestES256MalformedSignatures(t *testing.T) {
	s := newECSigner(t, "k1")
	v := oidcVerifier(t, "ES256", s)
	header := map[string]any{"alg": "ES256", "kid": "k1"}
	claims := map[string]any{
		"iss": oidcIssuer, "aud": oidcAud, "email": "ana@example.com", "hd": oidcHD,
		"exp": time.Now().Add(time.Hour).Unix(),
	}
	signing, sum := ecParts(t, s, header, claims)
	token := func(sig []byte) string { return signing + "." + base64.RawURLEncoding.EncodeToString(sig) }
	pad := func(n *big.Int) []byte { return n.FillBytes(make([]byte, 32)) }

	r, ss, err := ecdsa.Sign(rand.Reader, s.key, sum)
	if err != nil {
		t.Fatal(err)
	}
	valid := append(pad(r), pad(ss)...)
	if _, err := v.verify(token(valid)); err != nil {
		t.Fatalf("controle: %v", err)
	}

	short := valid
	for i := 0; i < 20000 && short[32] != 0; i++ {
		r, ss, _ = ecdsa.Sign(rand.Reader, s.key, sum)
		short = append(pad(r), pad(ss)...)
	}
	if short[32] != 0 {
		t.Fatal("não achou assinatura com s de zero à esquerda")
	}
	n := elliptic.P256().Params().N
	zero := make([]byte, 32)
	cases := map[string][]byte{
		"63 bytes":         short[:63],
		"65 bytes":         append(append(append([]byte{}, valid[:32]...), 0), valid[32:]...),
		"65 bytes com fim": append(append([]byte{}, valid...), 0),
		"vazia":            {},
		"r zero":           append(append([]byte{}, zero...), valid[32:]...),
		"s zero":           append(append([]byte{}, valid[:32]...), zero...),
		"r igual a N":      append(pad(n), valid[32:]...),
		"s igual a N":      append(append([]byte{}, valid[:32]...), pad(n)...),
		"r maior que N":    append(bytes.Repeat([]byte{0xff}, 32), valid[32:]...),
		"s maior que N":    append(append([]byte{}, valid[:32]...), bytes.Repeat([]byte{0xff}, 32)...),
	}
	for name, sig := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := v.verify(token(sig)); err == nil {
				t.Fatal("aceitou assinatura malformada")
			}
		})
	}
}

func tlsVerifier(t *testing.T, ts *httptest.Server, path string) *jwtVerifier {
	t.Helper()
	v, err := newOIDCVerifier(oidcIssuer, oidcAud, ts.URL+path, "RS256", oidcHD, "groups")
	if err != nil {
		t.Fatal(err)
	}
	v.client.Transport = ts.Client().Transport
	return v
}

func TestJWKSFetchOverHTTPS(t *testing.T) {
	signer := rsaSigner{newKeypair(t, "k1")}
	tok := oidcToken(t, signer, "RS256", nil)

	plain := httptest.NewServer(oidcJWKS(signer))
	defer plain.Close()

	mux := http.NewServeMux()
	mux.Handle("/jwks", oidcJWKS(signer))
	mux.HandleFunc("/to-https", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/jwks", http.StatusFound) })
	mux.HandleFunc("/to-http", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) })
	for i := 0; i < 5; i++ {
		next := fmt.Sprintf("/hop%d", i+1)
		if i == 4 {
			next = "/jwks"
		}
		mux.HandleFunc(fmt.Sprintf("/hop%d", i), func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, next, http.StatusFound) })
	}
	mux.HandleFunc("/short-hops", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/hop4", http.StatusFound) })
	huge := func(pad int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := json.Marshal(map[string]any{"pad": strings.Repeat("a", pad), "keys": []map[string]string{signer.jwk()}})
			w.Write(b)
		}
	}
	mux.HandleFunc("/big", huge(2<<20))
	mux.HandleFunc("/almost", huge(512<<10))
	ts := httptest.NewTLSServer(mux)
	defer ts.Close()

	cases := map[string]struct {
		path string
		ok   bool
	}{
		"https direto":          {"/jwks", true},
		"redirect https":        {"/to-https", true},
		"duas voltas https":     {"/short-hops", true},
		"redirect para http":    {"/to-http", false},
		"cadeia longa de https": {"/hop0", false},
		"corpo abaixo do teto":  {"/almost", true},
		"corpo acima de 1 MiB":  {"/big", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := tlsVerifier(t, ts, c.path).verify(tok)
			if (err == nil) != c.ok {
				t.Fatalf("ok=%v err=%v", c.ok, err)
			}
		})
	}
}

func TestOIDCVerifierRefusesEmptyHD(t *testing.T) {
	for _, hd := range []string{"", "  "} {
		if _, err := newOIDCVerifier(oidcIssuer, oidcAud, "https://x/j", "RS256", hd, "groups"); err == nil {
			t.Fatalf("aceitou hd %q", hd)
		}
	}
}

func TestOIDCVerifierHDFlagCase(t *testing.T) {
	signer := rsaSigner{newKeypair(t, "k1")}
	ts := httptest.NewServer(oidcJWKS(signer))
	defer ts.Close()
	v, err := newOIDCVerifier(oidcIssuer, oidcAud, ts.URL, "RS256", "Example.COM", "groups")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.verify(oidcToken(t, signer, "RS256", nil)); err != nil {
		t.Fatalf("hd da flag com outra caixa: %v", err)
	}
	if _, err := v.verify(oidcToken(t, signer, "RS256", func(h, c map[string]any) { c["hd"] = "other.example" })); err == nil {
		t.Fatal("hd errado aceito")
	}
}

func TestJWKSKeyWithoutKidIsIgnored(t *testing.T) {
	anon := rsaSigner{newKeypair(t, "")}
	v := oidcVerifier(t, "RS256", anon)
	if _, err := v.verify(oidcToken(t, anon, "RS256", nil)); err == nil {
		t.Fatal("aceitou chave sem kid")
	}
	if _, err := v.verify(oidcToken(t, anon, "RS256", func(h, c map[string]any) { delete(h, "kid") })); err == nil {
		t.Fatal("aceitou token sem kid contra chave sem kid")
	}
}

func rawCall(e roleEnv, method, path, token, origin, ctype, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", token)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	e.s.ServeHTTP(w, r)
	return w
}

func TestJWTCheckOrder(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, []string{"pub@example.com"}, []string{"adm@example.com"})
	reader := e.tok(t, "rd@example.com", nil)
	pub := e.tok(t, "pub@example.com", nil)
	adm := e.tok(t, "adm@example.com", nil)
	const js = "application/json"
	cases := []struct {
		name                                   string
		method, path, tok, origin, ctype, body string
		code                                   int
		msg                                    string
	}{
		{"sem login vence tudo", "GET", "/_dumps/api/nuke", "", "https://evil.example", "text/plain", "x", 403, "acesso negado"},
		{"leitor com método errado", "GET", "/_dumps/api/archive", reader, testOrigin, js, "", 405, "use POST"},
		{"leitor com método errado e origin errado", "GET", "/_dumps/api/archive", reader, "https://evil.example", js, "", 405, "use POST"},
		{"leitor com origin errado", "POST", "/_dumps/api/archive", reader, "https://evil.example", js, `{"id":"abc"}`, 403, "origin não aceito"},
		{"leitor sem origin", "POST", "/_dumps/api/archive", reader, "", js, `{"id":"abc"}`, 403, "origin não aceito"},
		{"leitor com origin errado no publish", "POST", "/_dumps/api/publish", reader, "https://evil.example", "", "", 403, "origin não aceito"},
		{"leitor com origin certo", "POST", "/_dumps/api/archive", reader, testOrigin, js, `{"id":"abc"}`, 403, "sem permissão de admin"},
		{"leitor com tipo errado ainda é papel", "POST", "/_dumps/api/archive", reader, testOrigin, "text/plain", `{"id":"abc"}`, 403, "sem permissão de admin"},
		{"leitor com corpo ruim ainda é papel", "POST", "/_dumps/api/archive", reader, testOrigin, js, `{`, 403, "sem permissão de admin"},
		{"leitor em ação desconhecida", "POST", "/_dumps/api/nuke", reader, testOrigin, js, `{"id":"abc"}`, 403, "sem permissão de admin"},
		{"publisher em ação desconhecida", "POST", "/_dumps/api/nuke", pub, testOrigin, js, `{"id":"abc"}`, 403, "sem permissão de admin"},
		{"admin em ação desconhecida", "POST", "/_dumps/api/nuke", adm, testOrigin, js, `{"id":"abc"}`, 404, "ação desconhecida"},
		{"admin com tipo errado", "POST", "/_dumps/api/archive", adm, testOrigin, "text/plain", `{"id":"abc"}`, 415, "envie application/json"},
		{"leitor no publish", "POST", "/_dumps/api/publish", reader, testOrigin, "", "", 403, "sem permissão para publicar"},
		{"publisher no publish segue ao corpo", "POST", "/_dumps/api/publish", pub, testOrigin, "", "", 415, "envie multipart/form-data"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := rawCall(e, c.method, c.path, c.tok, c.origin, c.ctype, c.body)
			if w.Code != c.code || !strings.Contains(w.Body.String(), c.msg) {
				t.Fatalf("%d %s, quer %d com %q", w.Code, w.Body.String(), c.code, c.msg)
			}
		})
	}
}

func TestJWTRolesOnEveryAdminAction(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, []string{"pub@example.com"}, []string{"adm@example.com"})
	root := e.s.root
	read := func() string {
		var out strings.Builder
		for _, rel := range []string{"dumps-meta/abc.json", "dumps/abc/index.html"} {
			b, err := os.ReadFile(filepath.Join(root, rel))
			out.WriteString(rel + ":" + string(b) + fmt.Sprint(err))
		}
		return out.String()
	}
	actions := []struct{ action, body string }{
		{"archive", `{"id":"abc"}`},
		{"unarchive", `{"id":"abc"}`},
		{"title", `{"id":"abc","title":"Novo"}`},
		{"delete", `{"id":"abc"}`},
	}
	before := read()
	for _, who := range []string{"rd@example.com", "pub@example.com"} {
		tok := e.tok(t, who, nil)
		for _, a := range actions {
			w := rawCall(e, "POST", "/_dumps/api/"+a.action, tok, testOrigin, "application/json", a.body)
			if w.Code != 403 || !strings.Contains(w.Body.String(), "sem permissão de admin") {
				t.Fatalf("%s por %s: %d %s", a.action, who, w.Code, w.Body.String())
			}
		}
	}
	if read() != before {
		t.Fatal("ação negada mudou o estado")
	}
	adm := e.tok(t, "adm@example.com", nil)
	for _, a := range actions {
		if w := rawCall(e, "POST", "/_dumps/api/"+a.action, adm, testOrigin, "application/json", a.body); w.Code != 200 {
			t.Fatalf("%s por admin: %d %s", a.action, w.Code, w.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(root, "dumps-meta", "abc.json")); !os.IsNotExist(err) {
		t.Fatal("delete do admin não apagou")
	}
}

func TestJWKSOffCurveECKeyIsIgnored(t *testing.T) {
	good := newECSigner(t, "k1")
	off := map[string]string{
		"kty": "EC", "crv": "P-256", "kid": "off", "alg": "ES256",
		"x": base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)),
		"y": base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)),
	}
	serve := func(keys ...map[string]string) *jwtVerifier {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"keys": keys})
		}))
		t.Cleanup(ts.Close)
		v, err := newOIDCVerifier(oidcIssuer, oidcAud, ts.URL, "ES256", oidcHD, "groups")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if _, err := serve(off).fetch(); err == nil {
		t.Fatal("aceitou ponto fora da curva")
	}
	wrongCurve := good.jwk()
	wrongCurve["crv"] = "P-384"
	if _, err := serve(wrongCurve).fetch(); err == nil {
		t.Fatal("aceitou curva que não é P-256")
	}
	longX := good.jwk()
	longX["x"] = base64.RawURLEncoding.EncodeToString(append([]byte{0}, good.key.X.FillBytes(make([]byte, 32))...))
	if _, err := serve(longX).fetch(); err == nil {
		t.Fatal("aceitou coordenada fora de 32 bytes")
	}
	keys, err := serve(off, good.jwk()).fetch()
	if err != nil || len(keys) != 1 || keys["k1"] == nil {
		t.Fatalf("%v %v", keys, err)
	}
}
