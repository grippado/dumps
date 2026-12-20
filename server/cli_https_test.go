package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIHTTPSTransportGuards(t *testing.T) {
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	headers := filepath.Join(home, "headers")
	os.WriteFile(headers, []byte("X-Test: 1\n"), 0o644)
	site := filepath.Join(home, "site")
	os.MkdirAll(site, 0o755)
	os.WriteFile(filepath.Join(site, "index.html"), []byte("<html></html>"), 0o644)
	run := func(env []string, args ...string) (string, int) {
		cmd := exec.Command("bash", append([]string{cli}, args...)...)
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "DUMPS_CONFIG=" + filepath.Join(home, "none"), "DUMPS_TRANSPORT=https",
			"DUMPS_URL=https://dumps.example.com", "DUMPS_ADMIN_ORIGIN=https://admin.example.com", "DUMPS_HTTPS_HEADERS_FILE=" + headers}, env...)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
	for _, verb := range []string{"list", "rm", "archive", "unarchive", "edit", "thumb", "regen", "verify", "install-dumpsd", "rollback-dumpsd", "serve-local"} {
		out, code := run(nil, verb, "x")
		if code != 1 || !strings.Contains(out, "precisa de ssh") {
			t.Fatalf("%s: %d %s", verb, code, out)
		}
	}
	out, code := run(nil, "publish", site)
	if code != 1 || !strings.Contains(out, "0600") {
		t.Fatalf("modo do arquivo: %d %s", code, out)
	}
	os.Chmod(headers, 0o600)
	out, code = run([]string{"DUMPS_ADMIN_ORIGIN=http://admin.example.com"}, "publish", site)
	if code != 1 || !strings.Contains(out, "https://host") {
		t.Fatalf("http fora do loopback: %d %s", code, out)
	}
	for body, want := range map[string]string{
		"Host: evil.example\n":          "host",
		"origin: https://x\n":           "origin",
		"Authorization Bearer s3cr3t\n": "linha 1",
		"X-A: b\r\n":                    "linha 1",
	} {
		os.WriteFile(headers, []byte(body), 0o600)
		out, code = run(nil, "publish", site)
		if code != 1 || !strings.Contains(out, want) || strings.Contains(out, "s3cr3t") || strings.Contains(out, "evil.example") {
			t.Fatalf("cabeçalho %q: %d %s", body, code, out)
		}
	}
	os.WriteFile(headers, []byte("X-Test: 1\n"), 0o600)
	out, code = run([]string{"DUMPS_TRANSPORT=carrier"}, "config")
	if code != 1 || !strings.Contains(out, "DUMPS_TRANSPORT") {
		t.Fatalf("transporte inválido: %d %s", code, out)
	}
	out, code = run(nil, "config")
	if code != 0 || !strings.Contains(out, "https") {
		t.Fatalf("config: %d %s", code, out)
	}
	if strings.Contains(out, "X-Test") {
		t.Fatal("config imprimiu o conteúdo do arquivo de credencial")
	}
}

func cliRunner(t *testing.T, home string) func(env []string, args ...string) (string, int) {
	t.Helper()
	cli, err := filepath.Abs("../cli/dumps")
	if err != nil {
		t.Fatal(err)
	}
	return func(env []string, args ...string) (string, int) {
		cmd := exec.Command("bash", append([]string{cli}, args...)...)
		cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "DUMPS_CONFIG=" + filepath.Join(home, "none")}, env...)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
}

func TestCLIPublishSameOriginRefusedBeforeInstall(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "root")
	os.MkdirAll(root, 0o755)
	run := cliRunner(t, home)
	for _, admin := range []string{"https://dumps.example.com", "https://DUMPS.example.com:443/", "https://dumps.example.com/"} {
		out, code := run([]string{"DUMPS_HOST=local", "DUMPS_ROOT=" + root, "DUMPS_URL=https://dumps.example.com", "DUMPS_ADMIN_ORIGIN=" + admin,
			"DUMPS_SERVICE=systemd-user", "DUMPS_AUTH=tailscale", "DUMPS_PUBLISH=on"}, "install-dumpsd")
		if code != 1 || !strings.Contains(out, "outra origem") {
			t.Fatalf("%s: %d %s", admin, code, out)
		}
		if exists(filepath.Join(root, "bin", "dumpsd")) {
			t.Fatal("o binário foi instalado antes da validação")
		}
	}
	dest := filepath.Join(home, "d.env")
	body := "DUMPS_HOST=somehost\nDUMPS_URL=https://dumps.example.com\nDUMPS_ADMIN_ORIGIN=https://dumps.example.com/\nDUMPS_PUBLISH=on\n"
	os.WriteFile(dest, []byte(body), 0o644)
	if out, code := run(nil, "dest", "add", "same", "--config", dest); code != 1 || !strings.Contains(out, "mesma origem") {
		t.Fatalf("destino com mesma origem: %d %s", code, out)
	}
	for name, body := range map[string]string{
		"transporte": "DUMPS_HOST=h\nDUMPS_URL=https://d.example.com\nDUMPS_TRANSPORT=carrier\n",
		"publish":    "DUMPS_HOST=h\nDUMPS_URL=https://d.example.com\nDUMPS_PUBLISH=maybe\n",
	} {
		os.WriteFile(dest, []byte(body), 0o644)
		if out, code := run(nil, "dest", "add", name, "--config", dest); code != 1 || !strings.Contains(out, "inválido") {
			t.Fatalf("%s: %d %s", name, code, out)
		}
	}
	os.WriteFile(dest, []byte("DUMPS_HOST=h\nDUMPS_URL=https://d.example.com\nDUMPS_ADMIN_ORIGIN=https://admin.example.com\nDUMPS_PUBLISH=on\n"), 0o644)
	if out, code := run(nil, "dest", "add", "ok", "--config", dest); code != 0 {
		t.Fatalf("controle: origens diferentes devem passar: %d %s", code, out)
	}
}

func TestCLIHeadersFileEdgeCases(t *testing.T) {
	home := t.TempDir()
	site := filepath.Join(home, "site")
	os.MkdirAll(site, 0o755)
	os.WriteFile(filepath.Join(site, "index.html"), []byte("<html></html>"), 0o644)
	headers := filepath.Join(home, "headers")
	run := cliRunner(t, home)
	env := []string{"DUMPS_TRANSPORT=https", "DUMPS_URL=https://dumps.example.com", "DUMPS_ADMIN_ORIGIN=https://admin.example.com", "DUMPS_HTTPS_HEADERS_FILE=" + headers}
	os.WriteFile(headers, nil, 0o600)
	if out, code := run(env, "publish", site); code != 1 || !strings.Contains(out, "vazio") {
		t.Fatalf("vazio: %d %s", code, out)
	}
	os.WriteFile(headers, []byte("\n\n"), 0o600)
	if out, code := run(env, "publish", site); code != 1 || !strings.Contains(out, "vazio") {
		t.Fatalf("só linhas em branco: %d %s", code, out)
	}
	os.WriteFile(headers, []byte("X-A: 1\n"), 0o600)
	os.Chmod(headers, 0)
	if out, code := run(env, "publish", site); code != 1 || !strings.Contains(out, "0600") {
		t.Fatalf("sem leitura: %d %s", code, out)
	}
	os.Chmod(headers, 0o600)
	out, code := run(env, "config")
	if code != 0 || !strings.Contains(out, "root                   -") {
		t.Fatalf("config: %d %s", code, out)
	}
}

func TestCLIRollbackRefusesPublishUnitWithOldBinary(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "root")
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	unit := filepath.Join(home, ".config", "systemd", "user")
	os.MkdirAll(unit, 0o755)
	os.WriteFile(filepath.Join(unit, "dumpsd.service"), []byte("[Service]\nExecStart=/x/bin/dumpsd serve --publish\n"), 0o644)
	script := func(ver, caps string) string {
		return "#!/bin/sh\ncase \"$1\" in version) echo " + ver + " ;; capabilities) echo \"" + caps + "\" ;; esac\n"
	}
	os.WriteFile(filepath.Join(root, "bin", "dumpsd"), []byte(script("new", "render serve apply prepare activate publish-https")), 0o755)
	os.WriteFile(filepath.Join(root, "bin", "dumpsd.old"), []byte(script("old", "render serve apply prepare activate")), 0o755)
	run := cliRunner(t, home)
	env := []string{"DUMPS_HOST=local", "DUMPS_ROOT=" + root, "DUMPS_URL=https://dumps.example.com", "DUMPS_SERVICE=systemd-user"}
	out, code := run(env, "rollback-dumpsd")
	if code != 4 || !strings.Contains(out, "publish-https") {
		t.Fatalf("rollback devia recusar: %d %s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "bin", "dumpsd")); !strings.Contains(string(b), "echo new") {
		t.Fatal("o binário foi trocado apesar da recusa")
	}
	os.WriteFile(filepath.Join(root, "bin", "dumpsd.old"), []byte(script("old", "render serve apply prepare activate publish-https")), 0o755)
	run(env, "rollback-dumpsd")
	if b, _ := os.ReadFile(filepath.Join(root, "bin", "dumpsd")); !strings.Contains(string(b), "echo old") {
		t.Fatal("controle: com publish-https no antigo o rollback devia trocar o binário")
	}
}

func TestCLIPublishNotFoundMessage(t *testing.T) {
	for _, bin := range []string{"curl", "jq"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s ausente", bin)
		}
	}
	s, root := newPublishOnly(t)
	if w := publishAs(t, *s, "bia@example.com", "abc", "da bia"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	os.MkdirAll(filepath.Join(root, "dumps", "orfao"), 0o755)
	start := func(enabled bool) string {
		inst := *s
		inst.publish.enabled = enabled
		ts := httptest.NewUnstartedServer(&inst)
		inst.origin = "http://" + ts.Listener.Addr().String()
		ts.Start()
		t.Cleanup(ts.Close)
		return inst.origin
	}
	on, off := start(true), start(false)
	home := t.TempDir()
	page := filepath.Join(home, "p.html")
	os.WriteFile(page, []byte("<html><head><title>T</title></head></html>"), 0o644)
	headers := filepath.Join(home, "headers")
	os.WriteFile(headers, []byte("X-Test: 1\n"), 0o600)
	run := cliRunner(t, home)
	publish := func(origin string, args ...string) (string, int) {
		return run([]string{"DUMPS_TRANSPORT=https", "DUMPS_URL=" + testBase, "DUMPS_ADMIN_ORIGIN=" + origin,
			"DUMPS_HTTPS_HEADERS_FILE=" + headers, "DUMPS_CHROME=/usr/bin/false"}, append([]string{"publish", page}, args...)...)
	}
	if out, code := publish(on, "--id", "livre"); code != 0 || !strings.Contains(out, testBase+"/livre/") {
		t.Fatalf("controle: %d %s", code, out)
	}
	neutral := func(origin, id string) string {
		out, code := publish(origin, "--id", id)
		if code != 4 || !strings.Contains(out, "'"+id+"' não está disponível") || !strings.Contains(out, "publique sem --id") || !strings.Contains(out, "serve --publish") {
			t.Fatalf("%s: %d %s", id, code, out)
		}
		return strings.ReplaceAll(out, "'"+id+"'", "ID")
	}
	foreign := neutral(on, "abc")
	for name, got := range map[string]string{"pasta órfã": neutral(on, "orfao"), "publish desligado, id ocupado": neutral(off, "abc"), "publish desligado, id livre": neutral(off, "outro")} {
		if got != foreign {
			t.Fatalf("%s distinguível do id alheio:\n%s\n%s", name, got, foreign)
		}
	}
	out, code := publish(off)
	if code != 4 || !strings.Contains(out, "não aceita publicação por HTTPS neste endereço: ligue serve --publish") || strings.Contains(out, "disponível") {
		t.Fatalf("sem id: %d %s", code, out)
	}
}
