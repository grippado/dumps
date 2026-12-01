package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIDestinations(t *testing.T) {
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(".config/dumps/config", "DUMPS_HOST=base-host\nDUMPS_URL=https://base.example.com\nDUMPS_BLOCKED_PATHS=$HOME/base-secret\n")
	team := write("team.env", "DUMPS_HOST=team-host\nDUMPS_URL=https://team.example.com\nDUMPS_BLOCKED_PATHS=$HOME/team-secret\n")
	run := func(env []string, args ...string) (string, bool) {
		cmd := exec.Command("bash", append([]string{cli}, args...)...)
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}, env...)
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	must := func(ok bool, out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !ok || !strings.Contains(out, w) {
				t.Fatalf("esperava %q (ok=%v):\n%s", w, ok, out)
			}
		}
	}
	fails := func(env []string, want string, args ...string) {
		t.Helper()
		out, ok := run(env, args...)
		if ok || !strings.Contains(out, want) {
			t.Fatalf("%v deveria falhar com %q:\n%s", args, want, out)
		}
	}

	out, ok := run(nil, "dest", "list")
	if !ok || out != "" {
		t.Fatalf("lista vazia: %v %q", ok, out)
	}
	out, ok = run(nil, "dest", "add", "team", "--config", team)
	must(ok, out, "destino registrado: team")
	out, ok = run(nil, "dest", "add", "docs.example.com", "--url", "https://docs.example.com/", "--host", "local", "--root", "/srv/dumps")
	must(ok, out, "destino registrado")
	out, ok = run(nil, "dest", "list")
	must(ok, out, "team\thttps://team.example.com\tteam-host", "docs.example.com\thttps://docs.example.com\tlocal")

	leak := []string{"DUMPS_HOST=env-host", "DUMPS_URL=https://env.example.com", "DUMPS_ROOT=/env-root", "DUMPS_GA_ID=G-ENV", "DUMPS_BLOCKED_PATHS=/env-secret"}
	for _, args := range [][]string{{"--to", "team", "config"}, {"config", "--to", "team"}} {
		out, ok = run(leak, args...)
		must(ok, out, "https://team.example.com", "team-host", "/env-secret", home+"/base-secret", home+"/team-secret")
		for _, bad := range []string{"env-host", "env.example.com", "/env-root", "G-ENV", "base.example.com"} {
			if strings.Contains(out, bad) {
				t.Fatalf("%v vazou %q:\n%s", args, bad, out)
			}
		}
	}
	out, ok = run(nil, "config")
	must(ok, out, "https://base.example.com")

	page := write("base-secret/page.html", "<title>x</title>")
	fails(nil, "publicação bloqueada", "publish", page, "--to", "team")

	fails(nil, "destino desconhecido", "config", "--to", "missing")
	fails(nil, "destino inválido", "config", "--to", "../config")
	fails(nil, "destino inválido", "config", "--to", "")
	fails(nil, "use --to", "config", "--to")
	fails(nil, "use --to", "publish", page, "--to=team")
	fails(nil, "use --to", "publish", page, "-to", "team")
	fails(nil, "use --to", "--to", "team", "config", "--to", "team")
	fails(nil, "já existe", "dest", "add", "team", "--url", "https://other.example.com", "--host", "h")
	fails(nil, "nome inválido", "dest", "add", "native", "--url", "https://other.example.com", "--host", "h")
	fails(nil, "uso:", "dest", "add", "bad", "--url", "ftp://x")

	fails(nil, "nome inválido", "dest", "add", "artifact", "--url", "https://other.example.com", "--host", "h")
	fails(nil, "uso:", "dest", "add", "nohost", "--url", "https://other.example.com")
	fails(nil, "uso:", "dest", "add", "sub", "--url", "https://other.example.com/path", "--host", "h")
	fails(nil, "exige --root absoluto", "dest", "add", "noroot", "--url", "https://other.example.com", "--host", "local")
	fails(nil, "exige --root absoluto", "dest", "add", "relroot", "--url", "https://other.example.com", "--host", "local", "--root", "data")
	implicit := write("implicit.env", "DUMPS_HOST=local\nDUMPS_URL=https://other.example.com\n")
	fails(nil, "DUMPS_ROOT absoluto", "dest", "add", "implicit", "--config", implicit)
	fails(nil, "falta o valor antes de --to", "publish", "--title", "--to", "team")
	fails(nil, "falta o valor antes de --to", "publish", "--title", "--to=team")
	fails(nil, "falta o valor antes de --to", "publish", "--title", "-to", "team")
	for _, host := range []string{" ", `"local"`, "two words"} {
		fails(nil, "uso:", "dest", "add", "badhost", "--url", "https://other.example.com", "--host", host)
	}
	for _, cmd := range []string{"rm", "archive"} {
		fails(nil, "destino desconhecido", cmd, "abc", "--to", "missing")
	}
	write(".config/dumps/config", "DUMPS_HOST=base-host\nDUMPS_URL=https://base.example.com\nDUMPS_AUTHORS=Base Author\n")
	out, ok = run(nil, "config", "--to", "docs.example.com")
	must(ok, out, "Base Author")

	if err := os.Remove(team); err != nil {
		t.Fatal(err)
	}
	fails(nil, "destino desconhecido ou sem arquivo", "config", "--to", "team")
	out, ok = run(nil, "dest", "rm", "team")
	must(ok, out, "destino removido")
}
