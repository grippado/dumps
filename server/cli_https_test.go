package main

import (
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
	for _, verb := range []string{"list", "rm", "archive", "unarchive", "edit", "regen", "verify", "install-dumpsd", "rollback-dumpsd", "serve-local"} {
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
