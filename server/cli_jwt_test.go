package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type jwtEnv struct {
	t    *testing.T
	home string
	root string
	unit string
	run  func(env []string, args ...string) (string, int)
	base []string
}

func newJWTEnv(t *testing.T, caps string) *jwtEnv {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, "root")
	stubs := filepath.Join(home, "stubs")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(stubs, 0o755)
	goStub := "#!/bin/sh\ncase \"$1\" in\n  env) case \"$2\" in GOOS) echo linux ;; GOARCH) echo amd64 ;; esac ;;\n  test) exit 0 ;;\n  build) while [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done; cp \"$STUB_DUMPSD\" \"$out\"; chmod 755 \"$out\" ;;\nesac\n"
	os.WriteFile(filepath.Join(stubs, "go"), []byte(goStub), 0o755)
	os.WriteFile(filepath.Join(stubs, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	stub := filepath.Join(home, "dumpsd.stub")
	os.WriteFile(stub, []byte(binScript("new", caps)), 0o755)
	return &jwtEnv{
		t:    t,
		home: home,
		root: root,
		unit: filepath.Join(home, ".config", "systemd", "user", "dumpsd.service"),
		run:  cliRunner(t, home),
		base: []string{"PATH=" + stubs + ":" + os.Getenv("PATH"), "STUB_DUMPSD=" + stub, "DUMPS_HOST=local", "DUMPS_ROOT=" + root,
			"DUMPS_URL=https://dumps.example.com", "DUMPS_ADMIN_ORIGIN=https://admin.example.com", "DUMPS_SERVICE=systemd-user"},
	}
}

func binScript(ver, caps string) string {
	return "#!/bin/sh\ncase \"$1\" in version) echo " + ver + " ;; capabilities) echo \"" + caps + "\" ;; esac\n"
}

func (e *jwtEnv) env(extra ...string) []string {
	return append(append([]string{}, e.base...), extra...)
}

func (e *jwtEnv) unitText() string {
	b, _ := os.ReadFile(e.unit)
	return string(b)
}

func jwtRequired() []string {
	return []string{"DUMPS_AUTH=jwt", "DUMPS_JWT_ISSUER=https://accounts.google.com", "DUMPS_JWT_AUDIENCE=/projects/1/global/backendServices/2",
		"DUMPS_JWT_JWKS_URL=https://www.gstatic.com/iap/verify/public_key-jwk", "DUMPS_HD=example.com"}
}

func TestCLIInstallJWTWritesServiceArgs(t *testing.T) {
	e := newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
	out, code := e.run(e.env(jwtRequired()...), "install-dumpsd")
	if code != 0 {
		t.Fatalf("jwt mínimo: %d %s", code, out)
	}
	u := e.unitText()
	want := "serve --listen 127.0.0.1:8090 --base-url https://dumps.example.com --origin https://admin.example.com --root " + e.root +
		" --auth jwt --jwt-issuer https://accounts.google.com --jwt-audience /projects/1/global/backendServices/2" +
		" --jwt-jwks-url https://www.gstatic.com/iap/verify/public_key-jwk --hd example.com\n"
	if !strings.Contains(u, want) {
		t.Fatalf("args do jwt mínimo:\n%s", u)
	}
	for _, flag := range []string{"--jwt-header", "--jwt-alg", "--jwt-groups-claim", "--role-publisher", "--role-admin", "--allow", "--listen-any"} {
		if strings.Contains(u, flag) {
			t.Fatalf("opcional ausente gerou %s:\n%s", flag, u)
		}
	}

	e = newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
	full := append(jwtRequired(), "DUMPS_JWT_HEADER=X-Goog-IAP-JWT-Assertion", "DUMPS_JWT_ALG=ES256", "DUMPS_JWT_GROUPS_CLAIM=google.groups",
		"DUMPS_ROLE_PUBLISHER=Ada@example.com @Publishers", "DUMPS_ROLE_ADMIN=@admins", "DUMPS_JWT_ALLOW=bob@example.com @staff")
	out, code = e.run(e.env(full...), "install-dumpsd")
	if code != 0 {
		t.Fatalf("jwt completo: %d %s", code, out)
	}
	u = e.unitText()
	want = "--hd example.com --jwt-header X-Goog-IAP-JWT-Assertion --jwt-alg ES256 --jwt-groups-claim google.groups" +
		" --role-publisher Ada@example.com --role-publisher @Publishers --role-admin @admins --allow bob@example.com --allow @staff\n"
	if !strings.Contains(u, want) {
		t.Fatalf("args do jwt completo:\n%s", u)
	}
}

func TestCLIInstallJWTPrecheckRefusals(t *testing.T) {
	e := newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
	without := func(key string) []string {
		var out []string
		for _, kv := range jwtRequired() {
			if !strings.HasPrefix(kv, key+"=") {
				out = append(out, kv)
			}
		}
		return out
	}
	with := func(kv ...string) []string {
		return append(jwtRequired(), kv...)
	}
	cases := []struct {
		name string
		env  []string
		want string
	}{
		{"sem issuer", without("DUMPS_JWT_ISSUER"), "falta DUMPS_JWT_ISSUER"},
		{"sem audience", without("DUMPS_JWT_AUDIENCE"), "falta DUMPS_JWT_AUDIENCE"},
		{"sem jwks", without("DUMPS_JWT_JWKS_URL"), "falta DUMPS_JWT_JWKS_URL"},
		{"sem hd", without("DUMPS_HD"), "falta DUMPS_HD"},
		{"jwks http", append(without("DUMPS_JWT_JWKS_URL"), "DUMPS_JWT_JWKS_URL=http://keys.example.com/jwks"), "https://"},
		{"hd com arroba", append(without("DUMPS_HD"), "DUMPS_HD=ada@example.com"), "DUMPS_HD"},
		{"alg inválido", with("DUMPS_JWT_ALG=HS256"), "DUMPS_JWT_ALG"},
		{"header inválido", with("DUMPS_JWT_HEADER=X_Bad"), "DUMPS_JWT_HEADER"},
		{"publisher sem arroba", with("DUMPS_ROLE_PUBLISHER=ada"), "DUMPS_ROLE_PUBLISHER"},
		{"admin grupo vazio", with("DUMPS_ROLE_ADMIN=@"), "DUMPS_ROLE_ADMIN"},
		{"allow duas arrobas", with("DUMPS_JWT_ALLOW=a@b@c"), "DUMPS_JWT_ALLOW"},
		{"allow termina em arroba", with("DUMPS_JWT_ALLOW=ada@"), "DUMPS_JWT_ALLOW"},
		{"allow com vírgula recusado pelo safe_arg", with("DUMPS_JWT_ALLOW=a@b.com,c@d.com"), "DUMPS_JWT_ALLOW com caracteres não aceitos"},
		{"jwks sem host", append(without("DUMPS_JWT_JWKS_URL"), "DUMPS_JWT_JWKS_URL=https:///x"), "https://"},
		{"listen fora do loopback", with("DUMPS_LISTEN=0.0.0.0:8090"), "DUMPS_LISTEN precisa ser loopback"},
		{"listen com prefixo enganoso", with("DUMPS_LISTEN=127.0.0.1x:8090"), "DUMPS_LISTEN precisa ser loopback"},
		{"item de lista sem arroba", with("DUMPS_ROLE_ADMIN=ada@x.com bob"), "DUMPS_ROLE_ADMIN com item inválido"},
		{"mais proibido fora das listas de papéis", append(without("DUMPS_HD"), "DUMPS_HD=exam+ple.com"), "DUMPS_HD"},
		{"porcento em lista", with("DUMPS_ROLE_ADMIN=a%h@x.com"), "DUMPS_ROLE_ADMIN com caracteres não aceitos"},
		{"dólar em lista", with("DUMPS_ROLE_ADMIN=a$h@x.com"), "DUMPS_ROLE_ADMIN com caracteres não aceitos"},
		{"e comercial em lista", with("DUMPS_ROLE_ADMIN=a&h@x.com"), "DUMPS_ROLE_ADMIN com caracteres não aceitos"},
		{"menor que em lista", with("DUMPS_ROLE_ADMIN=a<h@x.com"), "DUMPS_ROLE_ADMIN com caracteres não aceitos"},
		{"issuer com aspas", append(without("DUMPS_JWT_ISSUER"), "DUMPS_JWT_ISSUER=https://x.example.com/'a"), "DUMPS_JWT_ISSUER"},
		{"audience com espaço", append(without("DUMPS_JWT_AUDIENCE"), "DUMPS_JWT_AUDIENCE=a b"), "DUMPS_JWT_AUDIENCE"},
		{"groups claim com dólar", with("DUMPS_JWT_GROUPS_CLAIM=$x"), "DUMPS_JWT_GROUPS_CLAIM"},
		{"role com crase", with("DUMPS_ROLE_ADMIN=a@b.com`id`"), "DUMPS_ROLE_ADMIN"},
	}
	for _, c := range cases {
		out, code := e.run(e.env(c.env...), "install-dumpsd")
		if code != 1 || !strings.Contains(out, c.want) {
			t.Fatalf("%s: esperava exit 1 com %q, veio %d:\n%s", c.name, c.want, code, out)
		}
		if exists(filepath.Join(e.root, "bin", "dumpsd")) || exists(e.unit) {
			t.Fatalf("%s: instalou apesar da recusa", c.name)
		}
	}
	out, code := e.run(e.env(jwtRequired()...), "install-dumpsd")
	if code != 0 {
		t.Fatalf("controle: jwt válido deve instalar: %d %s", code, out)
	}
}

func TestCLIInstallOtherAuthModesUnchanged(t *testing.T) {
	e := newJWTEnv(t, "render serve apply prepare activate publish-https")
	out, code := e.run(e.env("DUMPS_AUTH=none"), "install-dumpsd")
	if code != 1 || !strings.Contains(out, "DUMPS_AUTH=none") || exists(e.unit) {
		t.Fatalf("none: %d %s", code, out)
	}
	out, code = e.run(e.env("DUMPS_AUTH=basic"), "install-dumpsd")
	if code != 1 || !strings.Contains(out, "access, tailscale ou jwt") {
		t.Fatalf("modo desconhecido: %d %s", code, out)
	}
	out, code = e.run(e.env("DUMPS_AUTH=access", "DUMPS_ACCESS_TEAM=team.cloudflareaccess.com"), "install-dumpsd")
	if code != 1 || !strings.Contains(out, "DUMPS_ACCESS_AUD") {
		t.Fatalf("access sem aud: %d %s", code, out)
	}
	out, code = e.run(e.env("DUMPS_AUTH=access", "DUMPS_ACCESS_TEAM=team.cloudflareaccess.com", "DUMPS_ACCESS_AUD=abc123", "DUMPS_JWT_ISSUER=https://x.example.com"), "install-dumpsd")
	if code != 0 || !strings.Contains(e.unitText(), "--auth access --team team.cloudflareaccess.com --aud abc123\n") || strings.Contains(e.unitText(), "jwt") {
		t.Fatalf("access: %d %s\n%s", code, out, e.unitText())
	}
	out, code = e.run(e.env("DUMPS_AUTH=tailscale", "DUMPS_TAILSCALE_ALLOW=ada@example.com bob@example.com"), "install-dumpsd")
	if code != 0 || !strings.Contains(e.unitText(), "--auth tailscale --allow ada@example.com --allow bob@example.com\n") {
		t.Fatalf("tailscale: %d %s\n%s", code, out, e.unitText())
	}
}

func TestCLIInstallJWTRequiresAuthJWTCapability(t *testing.T) {
	e := newJWTEnv(t, "render serve apply prepare activate publish-https")
	os.MkdirAll(filepath.Join(e.root, "bin"), 0o755)
	os.WriteFile(filepath.Join(e.root, "bin", "dumpsd"), []byte(binScript("old", "render serve apply prepare activate publish-https")), 0o755)
	out, code := e.run(e.env(jwtRequired()...), "install-dumpsd")
	if code != 4 || !strings.Contains(out, "auth-jwt") {
		t.Fatalf("devia recusar binário sem auth-jwt: %d %s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "bin", "dumpsd")); !strings.Contains(string(b), "echo old") {
		t.Fatal("o binário foi trocado apesar da recusa")
	}
	if exists(e.unit) || exists(filepath.Join(e.root, "bin", ".dumpsd.tmp")) {
		t.Fatal("serviço escrito ou temporário deixado após a recusa")
	}
	out, code = e.run(e.env("DUMPS_AUTH=tailscale"), "install-dumpsd")
	if code != 0 {
		t.Fatalf("controle: tailscale não exige auth-jwt: %d %s", code, out)
	}
}

func TestCLIRollbackRefusesJWTUnitWithOldBinary(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "root")
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	unit := filepath.Join(home, ".config", "systemd", "user")
	os.MkdirAll(unit, 0o755)
	os.WriteFile(filepath.Join(unit, "dumpsd.service"), []byte("[Service]\nExecStart=/x/bin/dumpsd serve --auth jwt --hd example.com\n"), 0o644)
	os.WriteFile(filepath.Join(root, "bin", "dumpsd"), []byte(binScript("new", "render serve apply prepare activate auth-jwt")), 0o755)
	os.WriteFile(filepath.Join(root, "bin", "dumpsd.old"), []byte(binScript("old", "render serve apply prepare activate")), 0o755)
	run := cliRunner(t, home)
	stubs := filepath.Join(home, "stubs")
	os.MkdirAll(stubs, 0o755)
	os.WriteFile(filepath.Join(stubs, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	env := []string{"PATH=" + stubs + ":" + os.Getenv("PATH"), "DUMPS_HOST=local", "DUMPS_ROOT=" + root, "DUMPS_URL=https://dumps.example.com", "DUMPS_SERVICE=systemd-user"}
	out, code := run(env, "rollback-dumpsd")
	if code != 4 || !strings.Contains(out, "auth-jwt") {
		t.Fatalf("rollback devia recusar: %d %s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "bin", "dumpsd")); !strings.Contains(string(b), "echo new") {
		t.Fatal("o binário foi trocado apesar da recusa")
	}
	os.WriteFile(filepath.Join(root, "bin", "dumpsd.old"), []byte(binScript("old", "render serve apply prepare activate auth-jwt")), 0o755)
	if out, code := run(env, "rollback-dumpsd"); code != 0 {
		t.Fatalf("controle: rollback com auth-jwt devia sair 0: %d %s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "bin", "dumpsd")); !strings.Contains(string(b), "echo old") {
		t.Fatal("controle: com auth-jwt no antigo o rollback devia trocar o binário")
	}
}

func unitFlags(t *testing.T, unit string) map[string][]string {
	t.Helper()
	i := strings.Index(unit, " serve ")
	if i < 0 {
		t.Fatalf("unit sem serve:\n%s", unit)
	}
	f := strings.Fields(unit[i+1:])
	got := map[string][]string{}
	for j := 1; j < len(f); j++ {
		if !strings.HasPrefix(f[j], "--") {
			continue
		}
		v := ""
		if j+1 < len(f) && !strings.HasPrefix(f[j+1], "--") {
			v = f[j+1]
		}
		got[f[j]] = append(got[f[j]], v)
	}
	return got
}

func TestCLIJWTArgsAcceptedByDumpsd(t *testing.T) {
	cases := map[string][]string{
		"mínimo":   jwtRequired(),
		"completo": append(jwtRequired(), "DUMPS_JWT_HEADER=X-Goog-IAP-JWT-Assertion", "DUMPS_JWT_ALG=ES256", "DUMPS_JWT_GROUPS_CLAIM=google.groups"),
		"papéis":   append(jwtRequired(), "DUMPS_ROLE_PUBLISHER=ada+dumps@example.com @Publishers", "DUMPS_ROLE_ADMIN=@admins bob@example.com", "DUMPS_JWT_ALLOW=carol+x@example.com @staff"),
	}
	for name, env := range cases {
		e := newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
		out, code := e.run(e.env(env...), "install-dumpsd")
		if code != 0 {
			t.Fatalf("%s: CLI recusou: %d %s", name, code, out)
		}
		f := unitFlags(t, e.unitText())
		one := func(k, def string) string {
			if v := f[k]; len(v) == 1 {
				return v[0]
			}
			return def
		}
		if _, err := newJWTAuth(one("--jwt-issuer", ""), one("--jwt-audience", ""), one("--jwt-jwks-url", ""), one("--jwt-header", "Authorization"),
			one("--jwt-alg", "RS256"), one("--jwt-groups-claim", "groups"), one("--hd", ""), f["--allow"], f["--role-publisher"], f["--role-admin"]); err != nil {
			t.Fatalf("%s: o dumpsd recusa o que o CLI gerou: %v\n%s", name, err, e.unitText())
		}
		if err := checkListen(one("--listen", ""), "", "jwt", false); err != nil {
			t.Fatalf("%s: listen recusado: %v", name, err)
		}
	}
	if _, err := newJWTAuth("i", "a", "https:///x", "Authorization", "RS256", "groups", "example.com", nil, nil, nil); err == nil {
		t.Fatal("controle: o dumpsd devia recusar JWKS sem host")
	}
	if checkListen("0.0.0.0:8090", "", "jwt", false) == nil {
		t.Fatal("controle: o dumpsd devia recusar listen fora do loopback")
	}
	for _, l := range []string{"127.0.0.1:9000", "localhost:9000"} {
		e := newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
		if out, code := e.run(e.env("DUMPS_AUTH=tailscale", "DUMPS_LISTEN="+l), "install-dumpsd"); code != 0 {
			t.Fatalf("listen %s devia passar: %d %s", l, code, out)
		}
		if checkListen(l, "", "tailscale", false) != nil {
			t.Fatalf("o dumpsd devia aceitar %s", l)
		}
	}
}

func TestCLIListenIPv6LoopbackStaysRefusedBySafeArg(t *testing.T) {
	e := newJWTEnv(t, "render serve apply prepare activate publish-https auth-jwt")
	out, code := e.run(e.env("DUMPS_AUTH=tailscale", "DUMPS_LISTEN=[::1]:9000"), "install-dumpsd")
	if code != 1 || !strings.Contains(out, "DUMPS_LISTEN com caracteres não aceitos") {
		t.Fatalf("%d %s", code, out)
	}
}

func TestCLIServeArgsListErrorsSurviveCommandSubstitution(t *testing.T) {
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	src := string(body)
	i := strings.Index(src, "\nsafe_arg() {")
	j := strings.Index(src, "\ninstall_service() {")
	if i < 0 || j < i {
		t.Fatal("funções não encontradas no cli")
	}
	home := t.TempDir()
	script := "set -euo pipefail\ndie() { echo \"erro: $2\" >&2; exit \"$1\"; }\nsame_origin_urls() { return 1; }\n" + src[i:j] +
		"\nADMIN_ORIGIN=https://a.example.com LISTEN=127.0.0.1:8090 BASE_URL=https://d.example.com PUBLISH_FLAG=off AUTH=jwt\nargs=\"$(serve_args /r)\"\necho \"$args\"\n"
	runHarness := func(extra ...string) (string, int) {
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}, append(jwtRequired()[1:], extra...)...)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
	out, code := runHarness("DUMPS_ROLE_ADMIN=ada@x.com bob")
	if code != 1 || !strings.Contains(out, "item inválido") {
		t.Fatalf("lista inválida devia falhar com 1 dentro de $(...): %d %s", code, out)
	}
	out, code = runHarness("DUMPS_ROLE_ADMIN=ada@x.com bob@x.com")
	if code != 0 || !strings.Contains(out, "--role-admin ada@x.com --role-admin bob@x.com") {
		t.Fatalf("controle: %d %s", code, out)
	}
}
