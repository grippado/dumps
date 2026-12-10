package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	oidcIssuer = "https://idp.example"
	oidcAud    = "dumps-aud"
	oidcHD     = "example.com"
)

type oidcSigner interface {
	kidOf() string
	sign(t *testing.T, header, claims map[string]any) string
	jwk() map[string]string
}

type rsaSigner struct{ keypair }

func (s rsaSigner) kidOf() string          { return s.kid }
func (s rsaSigner) jwk() map[string]string { return jwksEntry(s.keypair) }

func jwksEntry(kp keypair) map[string]string {
	rec := httptest.NewRecorder()
	jwks(kp).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	var doc struct {
		Keys []map[string]string `json:"keys"`
	}
	json.Unmarshal(rec.Body.Bytes(), &doc)
	return doc.Keys[0]
}

type ecSigner struct {
	key *ecdsa.PrivateKey
	kid string
}

func newECSigner(t *testing.T, kid string) ecSigner {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return ecSigner{k, kid}
}

func (s ecSigner) kidOf() string { return s.kid }
func (s ecSigner) jwk() map[string]string {
	return map[string]string{
		"kty": "EC", "crv": "P-256", "kid": s.kid, "alg": "ES256",
		"x": base64.RawURLEncoding.EncodeToString(s.key.X.FillBytes(make([]byte, 32))),
		"y": base64.RawURLEncoding.EncodeToString(s.key.Y.FillBytes(make([]byte, 32))),
	}
}
func (s ecSigner) sign(t *testing.T, header, claims map[string]any) string {
	t.Helper()
	signing := enc(header) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signing))
	r, ss, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := append(r.FillBytes(make([]byte, 32)), ss.FillBytes(make([]byte, 32))...)
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func oidcJWKS(signers ...oidcSigner) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var keys []map[string]string
		for _, s := range signers {
			keys = append(keys, s.jwk())
		}
		json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	})
}

func oidcToken(t *testing.T, s oidcSigner, alg string, mut func(h, c map[string]any)) string {
	t.Helper()
	h := map[string]any{"alg": alg, "kid": s.kidOf()}
	c := map[string]any{
		"iss": oidcIssuer, "aud": oidcAud, "email": "ana@example.com", "hd": oidcHD, "email_verified": true,
		"exp": time.Now().Add(time.Hour).Unix(), "nbf": time.Now().Add(-time.Minute).Unix(),
	}
	if mut != nil {
		mut(h, c)
	}
	return s.sign(t, h, c)
}

func oidcVerifier(t *testing.T, alg string, signers ...oidcSigner) *jwtVerifier {
	t.Helper()
	ts := httptest.NewServer(oidcJWKS(signers...))
	t.Cleanup(ts.Close)
	v, err := newOIDCVerifier(oidcIssuer, oidcAud, ts.URL, alg, oidcHD, "groups")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOIDCVerifierMatrix(t *testing.T) {
	for _, alg := range []string{"RS256", "ES256"} {
		t.Run(alg, func(t *testing.T) {
			var good, other oidcSigner
			if alg == "RS256" {
				good = rsaSigner{newKeypair(t, "k1")}
				other = rsaSigner{newKeypair(t, "k1")}
			} else {
				good = newECSigner(t, "k1")
				other = newECSigner(t, "k1")
			}
			v := oidcVerifier(t, alg, good)
			cases := map[string]struct {
				token string
				ok    bool
			}{
				"válido":                 {oidcToken(t, good, alg, nil), true},
				"email_verified string":  {oidcToken(t, good, alg, func(h, c map[string]any) { c["email_verified"] = "true" }), true},
				"sem email_verified":     {oidcToken(t, good, alg, func(h, c map[string]any) { delete(c, "email_verified") }), true},
				"sem nbf":                {oidcToken(t, good, alg, func(h, c map[string]any) { delete(c, "nbf") }), true},
				"aud lista com a nossa":  {oidcToken(t, good, alg, func(h, c map[string]any) { c["aud"] = []string{"x", oidcAud} }), true},
				"hd com outra caixa":     {oidcToken(t, good, alg, func(h, c map[string]any) { c["hd"] = "Example.COM" }), true},
				"sem token":              {"", false},
				"assinatura de outra":    {oidcToken(t, other, alg, nil), false},
				"iss errado":             {oidcToken(t, good, alg, func(h, c map[string]any) { c["iss"] = "https://evil.example" }), false},
				"aud errado":             {oidcToken(t, good, alg, func(h, c map[string]any) { c["aud"] = "outra" }), false},
				"aud lista sem a nossa":  {oidcToken(t, good, alg, func(h, c map[string]any) { c["aud"] = []string{"a", "b"} }), false},
				"exp vencido":            {oidcToken(t, good, alg, func(h, c map[string]any) { c["exp"] = time.Now().Add(-5 * time.Minute).Unix() }), false},
				"sem exp":                {oidcToken(t, good, alg, func(h, c map[string]any) { delete(c, "exp") }), false},
				"nbf futuro":             {oidcToken(t, good, alg, func(h, c map[string]any) { c["nbf"] = time.Now().Add(10 * time.Minute).Unix() }), false},
				"hd errado":              {oidcToken(t, good, alg, func(h, c map[string]any) { c["hd"] = "evil.example" }), false},
				"hd ausente":             {oidcToken(t, good, alg, func(h, c map[string]any) { delete(c, "hd") }), false},
				"hd vazio":               {oidcToken(t, good, alg, func(h, c map[string]any) { c["hd"] = "" }), false},
				"email_verified false":   {oidcToken(t, good, alg, func(h, c map[string]any) { c["email_verified"] = false }), false},
				"email_verified 'false'": {oidcToken(t, good, alg, func(h, c map[string]any) { c["email_verified"] = "false" }), false},
				"email_verified nulo":    {oidcToken(t, good, alg, func(h, c map[string]any) { c["email_verified"] = nil }), false},
				"alg none":               {oidcToken(t, good, alg, func(h, c map[string]any) { h["alg"] = "none" }), false},
				"alg HS256":              {oidcToken(t, good, alg, func(h, c map[string]any) { h["alg"] = "HS256" }), false},
				"kid desconhecido":       {oidcToken(t, good, alg, func(h, c map[string]any) { h["kid"] = "zz" }), false},
				"sem kid":                {oidcToken(t, good, alg, func(h, c map[string]any) { delete(h, "kid") }), false},
				"claims trocadas":        {tamper(oidcToken(t, good, alg, nil)), false},
			}
			for name, tc := range cases {
				t.Run(name, func(t *testing.T) {
					_, err := v.verify(tc.token)
					if (err == nil) != tc.ok {
						t.Fatalf("ok=%v err=%v", tc.ok, err)
					}
				})
			}
		})
	}
}

func TestOIDCVerifierRejectsOtherAlgorithm(t *testing.T) {
	rs := rsaSigner{newKeypair(t, "k1")}
	ec := newECSigner(t, "k1")
	if _, err := oidcVerifier(t, "RS256", rs).verify(oidcToken(t, ec, "ES256", nil)); err == nil {
		t.Fatal("verificador RS256 aceitou ES256")
	}
	if _, err := oidcVerifier(t, "ES256", ec).verify(oidcToken(t, rs, "RS256", nil)); err == nil {
		t.Fatal("verificador ES256 aceitou RS256")
	}
	if _, err := oidcVerifier(t, "ES256", rs).verify(oidcToken(t, ec, "ES256", nil)); err == nil {
		t.Fatal("verificador ES256 aceitou chave RSA do JWKS")
	}
	if _, err := oidcVerifier(t, "RS256", ec).verify(oidcToken(t, rs, "RS256", nil)); err == nil {
		t.Fatal("verificador RS256 aceitou chave EC do JWKS")
	}
}

func TestOIDCVerifierKeyCache(t *testing.T) {
	k1 := rsaSigner{newKeypair(t, "k1")}
	k2 := rsaSigner{newKeypair(t, "k2")}
	current := []oidcSigner{k1}
	fail := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "x", 500)
			return
		}
		oidcJWKS(current...).ServeHTTP(w, r)
	}))
	defer ts.Close()
	now := time.Now()
	v, err := newOIDCVerifier(oidcIssuer, oidcAud, ts.URL, "RS256", oidcHD, "groups")
	if err != nil {
		t.Fatal(err)
	}
	v.now = func() time.Time { return now }
	tok := func(s oidcSigner) string {
		return oidcToken(t, s, "RS256", func(h, c map[string]any) {
			c["exp"] = now.Add(72 * time.Hour).Unix()
			c["nbf"] = now.Add(-time.Minute).Unix()
		})
	}
	if _, err := v.verify(tok(k1)); err != nil {
		t.Fatal(err)
	}
	current = []oidcSigner{k1, k2}
	if _, err := v.verify(tok(k2)); err == nil {
		t.Fatal("aceitou kid novo antes do intervalo de nova busca")
	}
	now = now.Add(2 * time.Minute)
	if _, err := v.verify(tok(k2)); err != nil {
		t.Fatalf("não buscou a chave nova: %v", err)
	}
	fail = true
	now = now.Add(2 * time.Hour)
	if _, err := v.verify(tok(k1)); err != nil {
		t.Fatalf("chave em cache vencida de idade mas dentro do teto: %v", err)
	}
	now = now.Add(25 * time.Hour)
	if _, err := v.verify(tok(k1)); err == nil {
		t.Fatal("aceitou chave além do teto de idade sem renovação")
	}
}

func TestAccessVerifierIgnoresHDAndVerified(t *testing.T) {
	kp := newKeypair(t, "k1")
	v := testVerifier(t, kp)
	tok := kp.token(t, func(h, c map[string]any) { c["email_verified"] = false; c["hd"] = "outro.example" })
	if _, err := v.verify(tok); err != nil {
		t.Fatalf("modo access passou a checar hd ou email_verified: %v", err)
	}
	if _, err := v.verify(kp.token(t, func(h, c map[string]any) { h["alg"] = "ES256" })); err == nil {
		t.Fatal("modo access aceitou ES256")
	}
}

func TestNewJWTAuthFlags(t *testing.T) {
	ok := func(mut func(a *[]string)) error {
		args := []string{"https://idp.example", "aud", "https://idp.example/jwks", "Authorization", "RS256", "groups", "example.com"}
		if mut != nil {
			mut(&args)
		}
		_, err := newJWTAuth(args[0], args[1], args[2], args[3], args[4], args[5], args[6], nil, nil, nil)
		return err
	}
	if err := ok(nil); err != nil {
		t.Fatal(err)
	}
	if err := ok(func(a *[]string) { (*a)[4] = "ES256"; (*a)[3] = "X-Goog-Iap-Jwt-Assertion" }); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(a *[]string){
		"jwks http":          func(a *[]string) { (*a)[2] = "http://idp.example/jwks" },
		"jwks sem esquema":   func(a *[]string) { (*a)[2] = "idp.example/jwks" },
		"jwks sem host":      func(a *[]string) { (*a)[2] = "https:///jwks" },
		"sem issuer":         func(a *[]string) { (*a)[0] = "" },
		"sem aud":            func(a *[]string) { (*a)[1] = "" },
		"sem jwks":           func(a *[]string) { (*a)[2] = "" },
		"sem hd":             func(a *[]string) { (*a)[6] = "" },
		"hd com arroba":      func(a *[]string) { (*a)[6] = "@example.com" },
		"alg HS256":          func(a *[]string) { (*a)[4] = "HS256" },
		"alg none":           func(a *[]string) { (*a)[4] = "none" },
		"header inválido":    func(a *[]string) { (*a)[3] = "X Bad\r\nHeader" },
		"header vazio":       func(a *[]string) { (*a)[3] = "" },
		"groups claim vazio": func(a *[]string) { (*a)[5] = "" },
	}
	for name, mut := range bad {
		t.Run(name, func(t *testing.T) {
			if err := ok(mut); err == nil {
				t.Fatal("aceitou configuração inválida")
			}
		})
	}
	for _, entry := range []string{"", "@", "sem-arroba", "a@b@c", "a@", "x y@example.com"} {
		if _, err := newJWTAuth("i", "a", "https://x/j", "Authorization", "RS256", "groups", "example.com", nil, []string{entry}, nil); err == nil {
			t.Fatalf("papel aceitou %q", entry)
		}
	}
}

func busyAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l.Addr().String()
}

func TestServeJWTFlagErrors(t *testing.T) {
	busy, busyAdmin := busyAddr(t), busyAddr(t)
	_, port, _ := net.SplitHostPort(busy)
	serve := func(extra ...string) []string {
		return append([]string{"serve", "--base-url", testBase, "--origin", testOrigin, "--root", t.TempDir()}, extra...)
	}
	good := []string{"--jwt-issuer", "i", "--jwt-audience", "a", "--jwt-jwks-url", "https://x/j", "--hd", "example.com"}
	cases := map[string][]string{
		"sem nada":            {"--auth", "jwt", "--listen", busy},
		"jwks http":           {"--auth", "jwt", "--listen", busy, "--jwt-issuer", "i", "--jwt-audience", "a", "--jwt-jwks-url", "http://x/j", "--hd", "example.com"},
		"sem hd":              {"--auth", "jwt", "--listen", busy, "--jwt-issuer", "i", "--jwt-audience", "a", "--jwt-jwks-url", "https://x/j"},
		"listen fora do loop": append([]string{"--auth", "jwt", "--listen", "0.0.0.0:" + port}, good...),
		"static":              append([]string{"--auth", "jwt", "--listen", busy, "--static", "--admin-listen", busyAdmin}, good...),
		"papel malformado":    append([]string{"--auth", "jwt", "--listen", busy, "--role-admin", "sem-arroba"}, good...),
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			if rc := run(serve(extra...)); rc != 1 {
				t.Fatalf("rc=%d, quer 1 (4 significa que um guard sumiu e o listener tentou subir)", rc)
			}
		})
	}
	for _, flag := range [][]string{
		{"--role-admin", "a@example.com"}, {"--role-publisher", "a@example.com"}, {"--hd", "example.com"},
		{"--jwt-issuer", "i"}, {"--jwt-audience", "a"}, {"--jwt-jwks-url", "https://x/j"},
		{"--jwt-header", "X-Goog-Iap-Jwt-Assertion"}, {"--jwt-alg", "RS256"}, {"--jwt-groups-claim", "groups"},
	} {
		for _, mode := range [][]string{{"--auth", "none"}, {"--auth", "tailscale"}} {
			args := serve(append(append(append([]string{}, mode...), "--listen", busy), flag...)...)
			if rc := run(args); rc != 1 {
				t.Fatalf("%v com %v: rc=%d, quer 1", flag, mode, rc)
			}
		}
	}
}

func TestCapabilitiesAdvertiseJWT(t *testing.T) {
	out := captureStdout(t, func() { run([]string{"capabilities"}) })
	if !strings.Contains(" "+strings.TrimSpace(out)+" ", " auth-jwt ") {
		t.Fatalf("capabilities sem auth-jwt: %q", out)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	f()
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

type roleEnv struct {
	s  *server
	rs oidcSigner
}

func newRoleEnv(t *testing.T, header string, allow, publishers, admins []string) roleEnv {
	t.Helper()
	s, _, _ := testServer(t)
	rs := rsaSigner{newKeypair(t, "k1")}
	ja := jwtAuth{v: oidcVerifier(t, "RS256", rs), header: header}
	var err error
	if ja.allow, err = parseRoleSet(allow); err != nil {
		t.Fatal(err)
	}
	if ja.publishers, err = parseRoleSet(publishers); err != nil {
		t.Fatal(err)
	}
	if ja.admins, err = parseRoleSet(admins); err != nil {
		t.Fatal(err)
	}
	s.auth = ja
	s.publish = defaultPublishConfig()
	s.publish.enabled = true
	return roleEnv{s, rs}
}

func (e roleEnv) call(t *testing.T, header, token, path, body string) int {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	if token != "" {
		r.Header.Set(header, token)
	}
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.s.ServeHTTP(w, r)
	return w.Code
}

func (e roleEnv) tok(t *testing.T, email string, extra map[string]any) string {
	return "Bearer " + oidcToken(t, e.rs, "RS256", func(h, c map[string]any) {
		c["email"] = email
		for k, v := range extra {
			c[k] = v
		}
	})
}

func TestJWTRoles(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, []string{"pub@example.com", "@publishers"}, []string{"adm@example.com", "@admins"})
	const publishPath = "/_dumps/api/publish"
	const archivePath = "/_dumps/api/archive"
	body := `{"id":"abc"}`
	cases := []struct {
		name    string
		email   string
		extra   map[string]any
		publish int
		admin   int
	}{
		{"leitor", "rd@example.com", nil, 403, 403},
		{"publisher", "pub@example.com", nil, 415, 403},
		{"publisher caixa alta", "PUB@Example.com", nil, 415, 403},
		{"admin", "adm@example.com", nil, 415, 200},
		{"grupo publisher", "g@example.com", map[string]any{"groups": []string{"x", "Publishers"}}, 415, 403},
		{"grupo admin", "g@example.com", map[string]any{"groups": []string{"admins"}}, 415, 200},
		{"grupo como string", "g@example.com", map[string]any{"groups": "admins"}, 415, 200},
		{"grupo irrelevante", "g@example.com", map[string]any{"groups": []string{"other"}}, 403, 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tok := e.tok(t, c.email, c.extra)
			if got := e.call(t, "Authorization", tok, publishPath, ""); got != c.publish {
				t.Fatalf("publish: %d, quer %d", got, c.publish)
			}
			if got := e.call(t, "Authorization", tok, archivePath, body); got != c.admin {
				t.Fatalf("admin: %d, quer %d", got, c.admin)
			}
		})
	}
}

func TestJWTAdminImpliesPublisher(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, nil, []string{"adm@example.com"})
	if got := e.call(t, "Authorization", e.tok(t, "adm@example.com", nil), "/_dumps/api/publish", ""); got != 415 {
		t.Fatalf("admin sem papel de publisher explícito: %d", got)
	}
}

func TestJWTRejectsBadTokens(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, nil, []string{"adm@example.com"})
	ok := e.tok(t, "adm@example.com", nil)
	cases := map[string]struct{ header, token string }{
		"sem header":     {"Authorization", ""},
		"sem Bearer":     {"Authorization", strings.TrimPrefix(ok, "Bearer ")},
		"esquema Basic":  {"Authorization", "Basic " + strings.TrimPrefix(ok, "Bearer ")},
		"header errado":  {"X-Goog-Iap-Jwt-Assertion", ok},
		"hd errado":      {"Authorization", e.tok(t, "adm@example.com", map[string]any{"hd": "evil.example"})},
		"email_verified": {"Authorization", e.tok(t, "adm@example.com", map[string]any{"email_verified": false})},
		"sem email":      {"Authorization", e.tok(t, "", nil)},
		"expirado":       {"Authorization", e.tok(t, "adm@example.com", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := e.call(t, c.header, c.token, "/_dumps/api/archive", `{"id":"abc"}`); got != 403 {
				t.Fatalf("status %d, quer 403", got)
			}
			if got := e.call(t, c.header, c.token, "/_dumps/api/publish", ""); got != 403 {
				t.Fatalf("publish: status %d, quer 403", got)
			}
		})
	}
	if got := e.call(t, "Authorization", ok, "/_dumps/api/archive", `{"id":"abc"}`); got != 200 {
		t.Fatalf("controle: %d", got)
	}
}

func TestJWTCustomHeaderCarriesRawToken(t *testing.T) {
	e := newRoleEnv(t, "X-Goog-Iap-Jwt-Assertion", nil, nil, []string{"adm@example.com"})
	raw := strings.TrimPrefix(e.tok(t, "adm@example.com", nil), "Bearer ")
	if got := e.call(t, "X-Goog-Iap-Jwt-Assertion", raw, "/_dumps/api/archive", `{"id":"abc"}`); got != 200 {
		t.Fatalf("header customizado: %d", got)
	}
	if got := e.call(t, "Authorization", "Bearer "+raw, "/_dumps/api/archive", `{"id":"abc"}`); got != 403 {
		t.Fatalf("Authorization aceito com header customizado: %d", got)
	}
}

func TestJWTAllowlistOfReaders(t *testing.T) {
	e := newRoleEnv(t, "Authorization", []string{"rd@example.com", "@staff"}, []string{"pub@example.com"}, []string{"adm@example.com"})
	cases := []struct {
		name  string
		email string
		extra map[string]any
		want  int
	}{
		{"fora da lista", "out@example.com", nil, 403},
		{"leitor listado nao publica", "rd@example.com", nil, 403},
		{"grupo listado", "x@example.com", map[string]any{"groups": []string{"staff"}}, 403},
		{"publisher fora da lista passa", "pub@example.com", nil, 415},
		{"admin fora da lista passa", "adm@example.com", nil, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tok := e.tok(t, c.email, c.extra)
			path, body := "/_dumps/api/archive", `{"id":"abc"}`
			if c.want == 415 {
				path, body = "/_dumps/api/publish", ""
			}
			if got := e.call(t, "Authorization", tok, path, body); got != c.want {
				t.Fatalf("status %d, quer %d", got, c.want)
			}
		})
	}
}

func TestJWTReaderAllowlistIsAuthenticationGate(t *testing.T) {
	e := newRoleEnv(t, "Authorization", []string{"rd@example.com"}, nil, nil)
	r := httptest.NewRequest("POST", "/_dumps/api/archive", strings.NewReader(`{"id":"abc"}`))
	r.Header.Set("Authorization", e.tok(t, "out@example.com", nil))
	if _, err := identify(e.s.auth, r); err == nil {
		t.Fatal("e-mail fora da allowlist autenticou")
	}
	r.Header.Set("Authorization", e.tok(t, "rd@example.com", nil))
	p, err := identify(e.s.auth, r)
	if err != nil || p.publisher || p.admin || p.user != "rd@example.com" {
		t.Fatalf("leitor listado: %+v %v", p, err)
	}
}

func TestJWTPublisherIdentityIsEmail(t *testing.T) {
	e := newRoleEnv(t, "Authorization", nil, nil, []string{"adm@example.com"})
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Authorization", e.tok(t, "Adm@Example.com", nil))
	p, err := identify(e.s.auth, r)
	if err != nil || p.user != "adm@example.com" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestLegacyModesKeepAdminAndPublisher(t *testing.T) {
	s, kp, _ := testServer(t)
	r := httptest.NewRequest("POST", "/_dumps/api/archive", nil)
	r.Header.Set("Cf-Access-Jwt-Assertion", kp.token(t, nil))
	p, err := identify(s.auth, r)
	if err != nil || !p.admin || !p.publisher || p.user != "g@example.com" {
		t.Fatalf("access: %+v %v", p, err)
	}
	r = httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("Tailscale-User-Login", "a@example.com")
	p, err = identify(tailscaleAuth{allow: map[string]bool{}}, r)
	if err != nil || !p.admin || !p.publisher {
		t.Fatalf("tailscale: %+v %v", p, err)
	}
	r = httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	p, err = identify(noAuth{}, r)
	if err != nil || !p.admin || !p.publisher {
		t.Fatalf("none: %+v %v", p, err)
	}
	s.publish = defaultPublishConfig()
	s.publish.enabled = true
	if w := do(s, "POST", "/_dumps/api/publish", kp.token(t, nil), testOrigin, "application/json", ""); w.Code != 415 {
		t.Fatalf("access não chegou ao publish: %d", w.Code)
	}
}
