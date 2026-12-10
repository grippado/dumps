package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckListenMatrix(t *testing.T) {
	cases := []struct {
		name      string
		listen    string
		admin     string
		auth      string
		any       bool
		wantError string
	}{
		{"loopback com none", "127.0.0.1:8090", "", "none", false, ""},
		{"loopback com tailscale", "localhost:8090", "", "tailscale", false, ""},
		{"loopback ipv6 com access", "[::1]:8090", "", "access", false, ""},
		{"admin loopback", "127.0.0.1:8090", "127.0.0.1:8091", "none", false, ""},
		{"nao loopback sem flag com access", "0.0.0.0:8090", "", "access", false, "--listen precisa ser loopback"},
		{"nao loopback sem flag com none", "0.0.0.0:8090", "", "none", false, "--listen precisa ser loopback"},
		{"ip do pod sem flag", "10.1.2.3:8090", "", "access", false, "--listen precisa ser loopback"},
		{"vazio sem flag", "", "", "access", false, "--listen precisa ser loopback"},
		{"admin nao loopback sem flag", "127.0.0.1:8090", "0.0.0.0:8091", "access", false, "--admin-listen precisa ser loopback"},
		{"flag com access aceita 0.0.0.0", "0.0.0.0:8090", "", "access", true, ""},
		{"flag com access aceita so a porta", ":8090", "", "access", true, ""},
		{"flag com access aceita ip do pod", "10.1.2.3:8090", "", "access", true, ""},
		{"flag com access aceita ipv6", "[::]:8090", "", "access", true, ""},
		{"flag com access mantem loopback", "127.0.0.1:8090", "", "access", true, ""},
		{"flag com jwt aceita 0.0.0.0", "0.0.0.0:8090", "", "jwt", true, ""},
		{"flag com jwt aceita admin fora do loopback", "127.0.0.1:8090", "0.0.0.0:8091", "jwt", true, ""},
		{"jwt sem flag fora do loopback", "0.0.0.0:8090", "", "jwt", false, "--listen precisa ser loopback"},
		{"flag com none recusa", "0.0.0.0:8090", "", "none", true, "--listen-any só vale com autenticação que verifica identidade"},
		{"flag com tailscale recusa", "0.0.0.0:8090", "", "tailscale", true, "--listen-any só vale com autenticação que verifica identidade"},
		{"flag com none recusa ate no loopback", "127.0.0.1:8090", "", "none", true, "--listen-any só vale com autenticação que verifica identidade"},
		{"flag com tailscale recusa ate no loopback", "127.0.0.1:8090", "", "tailscale", true, "--listen-any só vale com autenticação que verifica identidade"},
		{"flag com porta invalida", "0.0.0.0:abc", "", "access", true, "--listen inválido"},
		{"flag com porta zero", "0.0.0.0:0", "", "access", true, "--listen inválido"},
		{"flag sem porta", "0.0.0.0", "", "access", true, "--listen inválido"},
		{"flag com admin invalido", "127.0.0.1:8090", "0.0.0.0", "access", true, "--admin-listen inválido"},
	}
	for _, c := range cases {
		err := checkListen(c.listen, c.admin, c.auth, c.any)
		switch {
		case c.wantError == "" && err != nil:
			t.Errorf("%s: recusou: %v", c.name, err)
		case c.wantError != "" && err == nil:
			t.Errorf("%s: aceitou", c.name)
		case c.wantError != "" && !strings.Contains(err.Error(), c.wantError):
			t.Errorf("%s: erro %q sem %q", c.name, err, c.wantError)
		}
	}
}

func TestIdentityAuthModes(t *testing.T) {
	for _, m := range []string{"access", "jwt"} {
		if !verifiesIdentity(m) {
			t.Fatalf("%q verifica identidade", m)
		}
	}
	for _, m := range []string{"none", "tailscale", "", "jwt-typo", "JWT"} {
		if verifiesIdentity(m) {
			t.Fatalf("%q não pode abrir o bind", m)
		}
	}
}

func TestServeListenAnyWiring(t *testing.T) {
	base := []string{"serve", "--base-url", "https://dumps.example.com", "--origin", "https://admin.example.com"}
	access := []string{"--auth", "access", "--team", "team.example.com", "--aud", "aud-tag"}
	join := func(parts ...[]string) []string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	busy, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("não consegui ocupar uma porta: %v", err)
	}
	defer busy.Close()
	addr := busy.Addr().String()
	root := t.TempDir()
	refused := map[string][]string{
		"0.0.0.0 sem flag com access":  join(base, access, []string{"--listen", addr, "--root", root}),
		"0.0.0.0 sem flag com none":    join(base, []string{"--auth", "none", "--listen", addr, "--root", root}),
		"flag com none":                join(base, []string{"--auth", "none", "--listen-any", "--listen", addr, "--root", root}),
		"flag com tailscale":           join(base, []string{"--auth", "tailscale", "--listen-any", "--listen", addr, "--root", root}),
		"flag com tailscale com allow": join(base, []string{"--auth", "tailscale", "--allow", "ada@example.com", "--listen-any", "--listen", addr, "--root", root}),
	}
	for name, args := range refused {
		if code := run(args); code != 1 {
			t.Errorf("%s: saída %d, esperava 1 (4 significa que o guard sumiu e o bind foi tentado)", name, code)
		}
	}
	if code := run(join(base, access, []string{"--listen-any", "--listen", addr, "--root", root})); code != 4 {
		t.Fatalf("com access e --listen-any a validação devia passar e o bind falhar (4), veio %d", code)
	}
	jwt := []string{"--auth", "jwt", "--jwt-issuer", "https://issuer.example.com", "--jwt-audience", "aud", "--jwt-jwks-url", "https://issuer.example.com/jwks", "--hd", "example.com"}
	if code := run(join(base, jwt, []string{"--listen", addr, "--root", root})); code != 1 {
		t.Errorf("jwt sem flag em 0.0.0.0: saída %d, esperava 1", code)
	}
	if code := run(join(base, jwt, []string{"--listen-any", "--listen", addr, "--root", root})); code != 4 {
		t.Fatalf("com jwt e --listen-any a validação devia passar e o bind falhar (4), veio %d", code)
	}
}

func TestHealthzProbe(t *testing.T) {
	kp := newKeypair(t, "k1")
	root := filepath.Join(t.TempDir(), "volume-ausente")
	roles := []string{roleAPI, rolePublic, roleAdmin}
	for _, role := range roles {
		s := &server{root: root, baseURL: testBase, origin: testOrigin, auth: accessAuth{testVerifier(t, kp)}, role: role, logf: t.Logf}
		r := httptest.NewRequest("GET", "/healthz", nil)
		r.RemoteAddr = "10.1.2.3:4567"
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Body.String() != "ok\n" {
			t.Errorf("role %q: %d %q", role, w.Code, w.Body.String())
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("role %q: cabeçalhos %v", role, w.Header())
		}
		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Fatalf("role %q: o probe tocou o disco", role)
		}
		for _, m := range []string{"POST", "PUT", "DELETE"} {
			r := httptest.NewRequest(m, "/healthz", strings.NewReader("{}"))
			r.RemoteAddr = "10.1.2.3:4567"
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "ok") {
				t.Errorf("role %q %s: o probe aceitou o método: %d %q", role, m, w.Code, w.Body.String())
			}
		}
	}
}

func TestHealthzServesNothingFromDumps(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"dumps/healthz", "dumps-meta", "admin"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "dumps", "healthz", "index.html"), []byte("segredo-do-dump"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", "healthz.json"), []byte(`{"id":"healthz","title":"segredo-do-titulo"}`), 0o644)
	before := listTree(t, root)
	for _, role := range []string{roleAPI, rolePublic, roleAdmin} {
		s := &server{root: root, baseURL: testBase, origin: testOrigin, auth: noAuth{}, role: role, logf: t.Logf}
		control := httptest.NewRecorder()
		cr := httptest.NewRequest("GET", "/healthz/", nil)
		cr.RemoteAddr = "127.0.0.1:1"
		s.ServeHTTP(control, cr)
		if role == rolePublic {
			if control.Body.String() != "segredo-do-dump" {
				t.Errorf("controle: o dump healthz devia sair pelo caminho de dumps: %d %q", control.Code, control.Body.String())
			}
		} else if control.Code != http.StatusNotFound || control.Body.String() == "ok\n" {
			t.Errorf("controle role %q: /healthz/ não é o probe: %d %q", role, control.Code, control.Body.String())
		}
		for _, path := range []string{"/healthz", "/healthz?x=1"} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr = "127.0.0.1:1"
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if strings.Contains(w.Body.String(), "segredo") || strings.Contains(w.Body.String(), "healthz.json") {
				t.Errorf("role %q %s vazou conteúdo: %q", role, path, w.Body.String())
			}
			if w.Code != http.StatusOK || w.Body.String() != "ok\n" {
				t.Errorf("role %q %s: %d %q", role, path, w.Code, w.Body.String())
			}
		}
	}
	if after := listTree(t, root); after != before {
		t.Fatalf("o probe alterou o disco:\n%s\n%s", before, after)
	}
}

func listTree(t *testing.T, root string) string {
	var b strings.Builder
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(p + " " + info.ModTime().String() + "\n")
		return nil
	})
	return b.String()
}
