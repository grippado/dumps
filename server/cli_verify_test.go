package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const (
	fakeCredential  = "fake-credential-value-0000"
	wrongCredential = "wrong-fake-credential-1111"
)

type verifyEnv struct {
	t        *testing.T
	home     string
	root     string
	cli      string
	fakebin  string
	creds    string
	srv      *httptest.Server
	mu       sync.Mutex
	seen     map[string]int
	hits     int
	gate     int
	noLoc    bool
	loc      string
	authHdr  string
	openPath string
	homeCode int
	barCode  int
	bar      []byte
}

func newVerifyEnv(t *testing.T) *verifyEnv {
	t.Helper()
	e := &verifyEnv{t: t, home: t.TempDir(), seen: map[string]int{}}
	e.root = filepath.Join(e.home, "root")
	repo := filepath.Join(e.home, "repo")
	e.fakebin = filepath.Join(e.home, "fakebin")
	for _, d := range []string{filepath.Join(e.root, "bin"), filepath.Join(repo, "cli"), filepath.Join(repo, "web"), e.fakebin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src, err := os.ReadFile("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	e.cli = filepath.Join(repo, "cli", "dumps")
	os.WriteFile(e.cli, src, 0o755)
	e.bar, err = os.ReadFile("../web/dumps-bar.js")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "web", "dumps-bar.js"), e.bar, 0o644)
	os.WriteFile(filepath.Join(e.root, "bin", "dumpsd"), []byte("#!/bin/sh\necho 9.9.9\n"), 0o755)
	os.WriteFile(filepath.Join(e.fakebin, "ssh"), []byte("#!/bin/sh\necho \"$SSH_FAKE_ERR\" >&2\nexit \"${SSH_FAKE_RC:-255}\"\n"), 0o755)
	e.creds = filepath.Join(e.home, "creds")
	e.srv = httptest.NewServer(http.HandlerFunc(e.handle))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *verifyEnv) handle(w http.ResponseWriter, r *http.Request) {
	got := r.Header.Get("X-Test-Cred")
	e.mu.Lock()
	e.hits++
	e.seen[got]++
	gate, noLoc, loc, authHdr, openPath, homeCode, barCode, bar := e.gate, e.noLoc, e.loc, e.authHdr, e.openPath, e.homeCode, e.barCode, e.bar
	e.mu.Unlock()
	if gate != 0 && got != fakeCredential && r.URL.Path != openPath {
		if gate/100 == 3 && !noLoc {
			if loc == "" {
				loc = "https://login.invalid/auth"
			}
			if strings.HasSuffix(loc, " ") {
				conn, buf, err := w.(http.Hijacker).Hijack()
				if err == nil {
					buf.WriteString("HTTP/1.1 302 Found\r\nLocation: " + loc + "\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
					buf.Flush()
					conn.Close()
				}
				return
			}
			w.Header().Set("Location", loc)
		}
		if authHdr != "" {
			w.Header().Set(authHdr, "x")
		}
		w.WriteHeader(gate)
		return
	}
	switch r.URL.Path {
	case "/":
		if homeCode != 0 {
			w.WriteHeader(homeCode)
			return
		}
		w.Write([]byte("<html></html>"))
	case "/manifest.webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Write([]byte("{}"))
	case "/_/dumps-bar.js":
		if barCode != 0 {
			w.WriteHeader(barCode)
			return
		}
		w.Write(bar)
	default:
		w.WriteHeader(404)
	}
}

func (e *verifyEnv) set(f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f()
}

func (e *verifyEnv) hitCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.hits
}

func (e *verifyEnv) seenCount(v string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.seen[v]
}

func (e *verifyEnv) withVersion() {
	e.t.Helper()
	repo := filepath.Dir(filepath.Dir(e.cli))
	os.MkdirAll(filepath.Join(repo, "server"), 0o755)
	os.WriteFile(filepath.Join(repo, "server", "x.go"), []byte("package x\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "server"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "x"}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			e.t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	h, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%h", "--", "server").Output()
	if err != nil {
		e.t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.root, "bin", "dumpsd"), []byte("#!/bin/sh\necho "+strings.TrimSpace(string(h))+"\n"), 0o755)
}

func (e *verifyEnv) writeCreds(body string, mode os.FileMode) {
	e.t.Helper()
	if err := os.WriteFile(e.creds, []byte(body), mode); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chmod(e.creds, mode); err != nil {
		e.t.Fatal(err)
	}
}

func (e *verifyEnv) run(env []string, args ...string) (string, int) {
	e.t.Helper()
	cmd := exec.Command("bash", append([]string{e.cli}, args...)...)
	cmd.Env = append([]string{"HOME=" + e.home, "PATH=" + e.fakebin + ":" + os.Getenv("PATH"), "DUMPS_CONFIG=" + filepath.Join(e.home, "none"),
		"DUMPS_HOST=local", "DUMPS_ROOT=" + e.root, "DUMPS_URL=" + e.srv.URL, "DUMPS_SERVICE=none"}, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}

func (e *verifyEnv) count(prefix, out string) int {
	return strings.Count(out, prefix)
}

func TestCLIVerifyOpenInstancePasses(t *testing.T) {
	e := newVerifyEnv(t)
	out, code := e.run(nil, "verify")
	if code != 0 {
		t.Fatalf("instância aberta: %d %s", code, out)
	}
	for _, want := range []string{"ok      versão", "ok      home", "ok      manifesto", "ok      barra", "checagens passaram", "não prova qual processo"} {
		if !strings.Contains(out, want) {
			t.Fatalf("faltou %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "instância saudável") {
		t.Fatalf("a mensagem final prometeu mais do que as checagens provam:\n%s", out)
	}
}

func TestCLIVerifyFinalLineDependsOnVersion(t *testing.T) {
	e := newVerifyEnv(t)
	out, code := e.run(nil, "verify")
	if code != 0 || !strings.Contains(out, "NÃO foi comparada") || strings.Contains(out, "versão esperada") {
		t.Fatalf("sem versão no repo: %d\n%s", code, out)
	}
	e.withVersion()
	out, code = e.run(nil, "verify")
	if code != 0 || !strings.Contains(out, "binário instalado na versão esperada") || strings.Contains(out, "NÃO foi comparada") {
		t.Fatalf("com versão no repo: %d\n%s", code, out)
	}
}

func TestCLIVerifyIgnoresUserCurlrc(t *testing.T) {
	e := newVerifyEnv(t)
	os.WriteFile(filepath.Join(e.home, ".curlrc"), []byte("proxy = \"http://127.0.0.1:9\"\n"), 0o644)
	out, code := e.run(nil, "verify")
	if code != 0 || e.hitCount() != 3 {
		t.Fatalf("o .curlrc do usuário não deve valer no verify: %d hits=%d\n%s", code, e.hitCount(), out)
	}
}

func TestCLIVerifyProtectedWithoutCredentialIsInconclusive(t *testing.T) {
	for _, gate := range []int{301, 302, 303, 307, 308, 401, 403} {
		e := newVerifyEnv(t)
		e.set(func() {
			e.gate = gate
			if gate == 403 {
				e.authHdr = "WWW-Authenticate"
			}
		})
		out, code := e.run(nil, "verify")
		if code != 6 {
			t.Fatalf("%d: saída %d, esperava 6:\n%s", gate, code, out)
		}
		if e.count("inconclusiva  ", out) != 3 || !strings.Contains(out, "NÃO PÔDE RODAR") || !strings.Contains(out, "ok      versão") {
			t.Fatalf("%d: saída inesperada:\n%s", gate, out)
		}
		if strings.Contains(out, "falhou") || strings.Contains(out, "checagens passaram") {
			t.Fatalf("%d: inconclusiva foi tratada como falha ou como aprovada:\n%s", gate, out)
		}
		if strings.Contains(out, "login.invalid") {
			t.Fatalf("%d: a saída imprimiu o Location:\n%s", gate, out)
		}
	}
	for name, mut := range map[string]func(e *verifyEnv){
		"302 sem Location":         func(e *verifyEnv) { e.gate, e.noLoc = 302, true },
		"302 relativo":             func(e *verifyEnv) { e.gate, e.loc = 302, "/login" },
		"302 para o mesmo host":    func(e *verifyEnv) { e.gate, e.loc = 302, e.srv.URL+"/login" },
		"302 mesmo host em https":  func(e *verifyEnv) { e.gate, e.loc = 302, "https://"+strings.TrimPrefix(e.srv.URL, "http://")+"/login" },
		"403 sem sinal de portão":  func(e *verifyEnv) { e.gate = 403 },
		"403 com cabeçalho alheio": func(e *verifyEnv) { e.gate, e.authHdr = 403, "X-Other" },
	} {
		e := newVerifyEnv(t)
		e.set(func() { mut(e) })
		out, code := e.run(nil, "verify")
		if code != 4 || strings.Contains(out, "inconclusiva") || e.count("falhou  ", out) != 3 {
			t.Fatalf("%s é falha real: %d\n%s", name, code, out)
		}
	}
	for _, hdr := range []string{"cf-access-authenticated-user-email", "Cf-Access-Jwt-Assertion"} {
		e := newVerifyEnv(t)
		e.set(func() { e.gate, e.authHdr = 403, hdr })
		out, code := e.run(nil, "verify")
		if code != 6 || e.count("inconclusiva  ", out) != 3 {
			t.Fatalf("403 com %s: %d\n%s", hdr, code, out)
		}
	}
	e := newVerifyEnv(t)
	e.set(func() { e.gate, e.loc = 301, "https://"+strings.TrimPrefix(e.srv.URL, "http://")+"/" })
	out, code := e.run(nil, "verify")
	if code != 4 || e.count("corrija DUMPS_URL para https", out) != 3 || strings.Contains(out, "inconclusiva") || strings.Contains(out, "Defina DUMPS_HTTPS_HEADERS_FILE") {
		t.Fatalf("301 para https no mesmo host: %d\n%s", code, out)
	}
	e = newVerifyEnv(t)
	e.set(func() { e.gate, e.loc = 301, "https://example.invalid/" })
	out, code = e.run([]string{"DUMPS_URL=" + strings.Replace(e.srv.URL, "127.0.0.1", "localhost", 1)}, "verify")
	if code != 6 || !strings.Contains(out, "heurística") || !strings.Contains(out, "DUMPS_HTTPS_HEADERS_FILE") {
		t.Fatalf("origem em loopback http com redirect para outro host: %d\n%s", code, out)
	}
}

func TestCLIVerifyWithCredential(t *testing.T) {
	e := newVerifyEnv(t)
	e.set(func() { e.gate = 302 })
	e.writeCreds("X-Test-Cred: "+fakeCredential+"\n", 0o600)

	out, code := e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds}, "verify")
	if code != 0 || e.count("ok      ", out) != 4 {
		t.Fatalf("credencial certa pelo ambiente: %d\n%s", code, out)
	}
	if e.seenCount(fakeCredential) != 3 {
		t.Fatalf("a credencial deveria ir nas 3 requisições HTTP, foi em %d", e.seenCount(fakeCredential))
	}
	if strings.Contains(out, fakeCredential) {
		t.Fatalf("a credencial apareceu na saída:\n%s", out)
	}
	if want := "credencial: enviada para " + strings.TrimPrefix(e.srv.URL, "http://") + " (arquivo " + e.creds + ")"; !strings.Contains(out, want) {
		t.Fatalf("faltou a linha %q:\n%s", want, out)
	}
	if strings.Index(out, "credencial: enviada") > strings.Index(out, "ok      home") {
		t.Fatalf("a linha da credencial deve vir antes das requisições:\n%s", out)
	}
	open := newVerifyEnv(t)
	if out, _ := open.run(nil, "verify"); strings.Contains(out, "credencial: enviada") {
		t.Fatalf("sem credencial configurada não deve haver a linha:\n%s", out)
	}

	conf := filepath.Join(e.home, "conf")
	os.WriteFile(conf, []byte("DUMPS_HTTPS_HEADERS_FILE="+e.creds+"\n"), 0o644)
	e.set(func() { e.seen = map[string]int{} })
	cmdOut, code := e.run([]string{"DUMPS_CONFIG=" + conf}, "verify")
	if code != 0 || e.seenCount(fakeCredential) != 3 || strings.Contains(cmdOut, fakeCredential) {
		t.Fatalf("credencial certa pela config: %d\n%s", code, cmdOut)
	}

	e.writeCreds("X-Test-Cred: "+wrongCredential+"\n", 0o600)
	e.set(func() { e.seen = map[string]int{} })
	out, code = e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds}, "verify")
	if code != 4 || e.count("falhou  ", out) != 3 || !strings.Contains(out, "recusou a credencial") || strings.Contains(out, "inconclusiva") {
		t.Fatalf("credencial errada deveria ser falha real: %d\n%s", code, out)
	}
	if e.seenCount(wrongCredential) != 3 {
		t.Fatalf("a credencial errada deveria ter chegado ao servidor nas 3 requisições")
	}
	if strings.Contains(out, wrongCredential) || strings.Contains(out, fakeCredential) {
		t.Fatalf("a credencial apareceu na saída:\n%s", out)
	}
}

func TestCLIVerifyCredentialFileGuards(t *testing.T) {
	e := newVerifyEnv(t)
	e.set(func() { e.gate = 302 })
	for _, mode := range []os.FileMode{0o644, 0o640, 0o660} {
		e.writeCreds("X-Test-Cred: "+fakeCredential+"\n", mode)
		out, code := e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds}, "verify")
		if code != 1 || !strings.Contains(out, "0600") || strings.Contains(out, fakeCredential) {
			t.Fatalf("modo %v: %d\n%s", mode, code, out)
		}
	}
	if e.hitCount() != 0 {
		t.Fatalf("o verify fez %d requisições com um arquivo de credencial frouxo", e.hitCount())
	}
	e.writeCreds("Authorization Bearer "+fakeCredential+"\n", 0o600)
	out, code := e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds}, "verify")
	if code != 1 || !strings.Contains(out, "linha 1") || strings.Contains(out, fakeCredential) || e.hitCount() != 0 {
		t.Fatalf("linha inválida: %d hits=%d\n%s", code, e.hitCount(), out)
	}
	missing := filepath.Join(e.home, "absent")
	if out, code := e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + missing}, "verify"); code != 1 || !strings.Contains(out, "não é um arquivo") || e.hitCount() != 0 {
		t.Fatalf("arquivo inexistente: %d\n%s", code, out)
	}
	if out, code := e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.home}, "verify"); code != 1 || !strings.Contains(out, "não é um arquivo") || e.hitCount() != 0 {
		t.Fatalf("diretório no lugar do arquivo: %d\n%s", code, out)
	}
	e.writeCreds("X-Test-Cred: "+fakeCredential+"\n", 0o600)
	out, code = e.run([]string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds, "DUMPS_URL=http://192.0.2.1:9"}, "verify")
	if code != 1 || !strings.Contains(out, "só é enviada para https") || strings.Contains(out, fakeCredential) {
		t.Fatalf("http fora do loopback com credencial: %d\n%s", code, out)
	}
}

func TestCLIVerifyExitPrecedence(t *testing.T) {
	e := newVerifyEnv(t)
	e.set(func() { e.gate = 302 })
	out, code := e.run([]string{"SSH_FAKE_RC=255", "DUMPS_HOST=fakehost"}, "verify")
	if code != 3 || !strings.Contains(out, "a saída 3 vale mesmo com falha HTTP") {
		t.Fatalf("ssh perdido deve vencer: %d\n%s", code, out)
	}

	e = newVerifyEnv(t)
	e.set(func() { e.gate, e.openPath, e.homeCode = 302, "/", 500 })
	out, code = e.run([]string{"SSH_FAKE_RC=255", "DUMPS_HOST=fakehost"}, "verify")
	if code != 3 || e.count("falhou  home", out) != 1 {
		t.Fatalf("ssh perdido deve vencer também a falha HTTP real: %d\n%s", code, out)
	}
	e = newVerifyEnv(t)
	e.set(func() { e.gate, e.openPath, e.homeCode = 302, "/", 500 })
	out, code = e.run(nil, "verify")
	if code != 4 || e.count("falhou  home", out) != 1 || e.count("inconclusiva  ", out) != 2 || !strings.Contains(out, "2 checagem(ns) HTTP ficaram inconclusivas") {
		t.Fatalf("falha real deve vencer a inconclusiva: %d\n%s", code, out)
	}
}

func TestCLIVerifyHintsCarryDestination(t *testing.T) {
	e := newVerifyEnv(t)
	if out, code := e.run(nil, "dest", "add", "d", "--url", e.srv.URL, "--host", "local", "--root", e.root); code != 0 {
		t.Fatalf("dest add: %d %s", code, out)
	}
	if out, code := e.run(nil, "dest", "add", "r", "--url", e.srv.URL, "--host", "fakehost", "--root", "/srv/x"); code != 0 {
		t.Fatalf("dest add: %d %s", code, out)
	}
	hint := func(out, verb string, withDest bool) {
		t.Helper()
		want := "rode: dumps " + verb
		if withDest {
			want += " --to d"
		}
		for _, line := range strings.Split(out, "\n") {
			if i := strings.Index(line, "rode: dumps "+verb); i >= 0 {
				if (strings.HasPrefix(line[i:], want+" ") || line[i:] == want || strings.HasPrefix(line[i:], want+")")) && strings.Contains(line[i:], " --to d") == withDest {
					return
				}
			}
		}
		t.Fatalf("faltou a dica %q (com destino=%v):\n%s", want, withDest, out)
	}

	e.set(func() { e.barCode = 404 })
	out, code := e.run(nil, "verify", "--to", "d")
	if code != 4 {
		t.Fatalf("barra ausente: %d\n%s", code, out)
	}
	hint(out, "publish", true)
	out, code = e.run(nil, "verify")
	if code != 4 {
		t.Fatalf("barra ausente sem destino: %d\n%s", code, out)
	}
	hint(out, "publish", false)

	e.set(func() { e.barCode = 0; e.bar = append([]byte("// other\n"), e.bar...) })
	out, code = e.run(nil, "verify", "--to", "d")
	if code != 4 || !strings.Contains(out, "a barra servida é") {
		t.Fatalf("barra diferente: %d\n%s", code, out)
	}
	hint(out, "publish", true)
	out, _ = e.run(nil, "verify")
	hint(out, "publish", false)

	os.Remove(filepath.Join(e.root, "bin", "dumpsd"))
	out, code = e.run(nil, "verify", "--to", "d")
	if code != 4 {
		t.Fatalf("binário local ausente: %d\n%s", code, out)
	}
	hint(out, "install-dumpsd", true)

	env := []string{"SSH_FAKE_RC=127", "SSH_FAKE_ERR=bash: bin/dumpsd: No such file or directory"}
	out, code = e.run(env, "verify", "--to", "r")
	if code != 4 || !strings.Contains(out, "bin/dumpsd não existe em fakehost") || !strings.Contains(out, "No such file or directory") {
		t.Fatalf("binário remoto ausente: %d\n%s", code, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "versão") && !strings.Contains(line, "rode: dumps install-dumpsd --to r") {
			t.Fatalf("a dica do ramo remoto perdeu o --to:\n%s", out)
		}
	}
	out, code = e.run(append(env, "DUMPS_HOST=fakehost"), "verify")
	if code != 4 || !strings.Contains(out, "rode: dumps install-dumpsd") || strings.Contains(out, "install-dumpsd --to") {
		t.Fatalf("sem destino não deve haver --to: %d\n%s", code, out)
	}
	out, code = e.run([]string{"SSH_FAKE_RC=1", "SSH_FAKE_ERR=Permission denied (publickey)", "DUMPS_HOST=fakehost"}, "verify")
	if code != 4 || !strings.Contains(out, "Permission denied (publickey)") || !strings.Contains(out, "install-dumpsd") {
		t.Fatalf("erro do ssh deve aparecer: %d\n%s", code, out)
	}
}

func TestCLIVerifySanitizesSSHError(t *testing.T) {
	e := newVerifyEnv(t)
	noisy := "\x1b[31mdenied\x1b[0m " + strings.Repeat("x", 400)
	out, code := e.run([]string{"SSH_FAKE_RC=1", "SSH_FAKE_ERR=" + noisy, "DUMPS_HOST=fakehost"}, "verify")
	if code != 4 || !strings.Contains(out, "denied") || strings.ContainsRune(out, 0x1b) {
		t.Fatalf("erro do ssh sem sanitizar: %d\n%q", code, out)
	}
	if strings.Contains(out, strings.Repeat("x", 300)) {
		t.Fatalf("o erro do ssh passou do limite de 300 bytes:\n%s", out)
	}
	if !strings.Contains(out, strings.Repeat("x", 250)) {
		t.Fatalf("controle: o erro do ssh deveria aparecer truncado:\n%s", out)
	}
}

func TestCLIVerifyLocationHostNormalization(t *testing.T) {
	cases := []struct {
		name string
		url  string
		loc  func(e *verifyEnv) string
		want int
	}{
		{"protocolo relativo, mesmo host", "", func(e *verifyEnv) string { return "//" + strings.TrimPrefix(e.srv.URL, "http://") + "/x" }, 4},
		{"protocolo relativo, outro host", "", func(e *verifyEnv) string { return "//other.invalid/x" }, 6},
		{"relativo com URL no parâmetro", "", func(e *verifyEnv) string { return "/login?next=https://other.invalid" }, 4},
		{"maiúsculas no mesmo host", "localhost", func(e *verifyEnv) string { return "https://LOCALHOST/x" }, 4},
		{"porta diferente no mesmo host", "", func(e *verifyEnv) string { return "https://127.0.0.1:9/x" }, 4},
		{"userinfo no mesmo host", "", func(e *verifyEnv) string { return "https://user@127.0.0.1/x" }, 4},
		{"sufixo do host", "", func(e *verifyEnv) string { return "https://127.0.0.1.evil.net/x" }, 6},
		{"host no query de outro host", "", func(e *verifyEnv) string { return "https://evil.net/?x=127.0.0.1" }, 6},
		{"host como userinfo de outro host", "", func(e *verifyEnv) string { return "https://127.0.0.1@evil.net/x" }, 6},
		{"espaços finais no mesmo host", "localhost", func(e *verifyEnv) string { return "https://localhost   " }, 4},
	}
	for _, c := range cases {
		e := newVerifyEnv(t)
		loc := c.loc(e)
		e.set(func() { e.gate, e.loc = 302, loc })
		var env []string
		if c.url != "" {
			env = []string{"DUMPS_URL=" + strings.Replace(e.srv.URL, "127.0.0.1", c.url, 1)}
		}
		out, code := e.run(env, "verify")
		if code != c.want {
			t.Fatalf("%s: saída %d, esperava %d\n%s", c.name, code, c.want, out)
		}
		if c.want == 4 && !strings.Contains(out, "corrija DUMPS_URL para https") {
			t.Fatalf("%s: faltou a dica de https no 302\n%s", c.name, out)
		}
	}
	e := newVerifyEnv(t)
	e.set(func() { e.gate, e.authHdr = 403, "cf-accessx" })
	if out, code := e.run(nil, "verify"); code != 4 {
		t.Fatalf("cf-accessx não é cabeçalho de portão: %d\n%s", code, out)
	}
}

func TestCLIVerifyCredentialLineFlagsAdminHostMismatch(t *testing.T) {
	e := newVerifyEnv(t)
	e.writeCreds("X-Test-Cred: "+fakeCredential+"\n", 0o600)
	env := []string{"DUMPS_HTTPS_HEADERS_FILE=" + e.creds}
	out, _ := e.run(append(env, "DUMPS_ADMIN_ORIGIN=https://admin.example.com"), "verify")
	if !strings.Contains(out, "(difere do host do admin)") {
		t.Fatalf("faltou o aviso de host diferente:\n%s", out)
	}
	for _, admin := range []string{e.srv.URL, ""} {
		out, _ = e.run(append(env, "DUMPS_ADMIN_ORIGIN="+admin), "verify")
		if !strings.Contains(out, "credencial: enviada") || strings.Contains(out, "difere do host") {
			t.Fatalf("admin %q: não deveria avisar:\n%s", admin, out)
		}
	}
}
