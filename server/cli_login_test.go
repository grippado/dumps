package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIAccessSession(t *testing.T) {
	for _, bin := range []string{"curl", "jq"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s ausente", bin)
		}
	}
	s, root := newPublishOnly(t)
	got := ""
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cf-Access-Token")
		s.ServeHTTP(w, r)
	}))
	s.origin = "http://" + ts.Listener.Addr().String()
	ts.Start()
	defer ts.Close()
	home := t.TempDir()
	bin, tmp := filepath.Join(home, "bin"), filepath.Join(home, "tmp")
	os.MkdirAll(bin, 0o755)
	os.MkdirAll(tmp, 0o755)
	page := filepath.Join(home, "p.html")
	os.WriteFile(page, []byte("<title>T</title>"), 0o644)
	run := cliRunner(t, home)
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "TMPDIR=" + tmp, "DUMPS_TRANSPORT=https", "DUMPS_URL=" + testBase, "DUMPS_ADMIN_ORIGIN=" + s.origin, "DUMPS_HTTPS_LOGIN=cloudflared", "DUMPS_CHROME=/usr/bin/false"}
	fake := func(script string) {
		os.WriteFile(filepath.Join(bin, "cloudflared"), []byte("#!/bin/sh\n"+script+"\n"), 0o755)
	}
	const token = "aaa.bbb-1.ccc_2"
	fake(`[ "$*" = "access token --app=` + s.origin + `" ] && echo ` + token)
	out, code := run(env, "publish", page, "--id", "abc")
	if code != 0 || got != token || !strings.Contains(out, testBase+"/abc/") || strings.Contains(out, token) {
		t.Fatalf("%d %q %s", code, got, out)
	}
	if !exists(filepath.Join(root, "dumps", "abc", guestFile)) {
		t.Fatal("não publicou")
	}
	if out, _ := run(env, "config"); !strings.Contains(out, "cloudflared") || strings.Contains(out, token) {
		t.Fatal(out)
	}
	for name, script := range map[string]string{"sem sessão": "echo nope >&2; exit 1", "vazio": "exit 0", "lixo": "echo Unable to find token", "duas linhas": "printf 'a.b.c\\nX-Evil: 1\\n'"} {
		got = "nada"
		fake(script)
		out, code := run(env, "publish", page)
		if code != 1 || got != "nada" || !strings.Contains(out, "cloudflared access login --quiet "+s.origin) {
			t.Errorf("%s: %d %q %s", name, code, got, out)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "*", "access.headers")); len(left) != 0 {
		t.Fatalf("cabeçalho ficou no disco: %v", left)
	}
	if out, code := run(append(env, "DUMPS_HTTPS_HEADERS_FILE=/x"), "publish", page); code != 1 || !strings.Contains(out, "não os dois") {
		t.Errorf("%d %s", code, out)
	}
	if out, code := run(append(env, "DUMPS_HTTPS_LOGIN=outro"), "config"); code != 1 || !strings.Contains(out, "DUMPS_HTTPS_LOGIN") {
		t.Errorf("%d %s", code, out)
	}
	dest := filepath.Join(home, "d.env")
	os.WriteFile(dest, []byte("DUMPS_HOST=h\nDUMPS_URL=https://d.example.com\nDUMPS_HTTPS_LOGIN=x\n"), 0o644)
	if out, code := run(nil, "dest", "add", "overssh", "--config", dest); code != 1 || !strings.Contains(out, "DUMPS_HTTPS_LOGIN") {
		t.Errorf("destino ssh: %d %s", code, out)
	}
	base := "DUMPS_URL=https://d.example.com\nDUMPS_TRANSPORT=https\nDUMPS_ADMIN_ORIGIN=https://p.example.com\n"
	for extra, want := range map[string]int{"DUMPS_HTTPS_LOGIN=cloudflared\n": 0, "DUMPS_HTTPS_LOGIN=x\n": 1, "DUMPS_HTTPS_LOGIN=cloudflared\nDUMPS_HTTPS_HEADERS_FILE=/x\n": 1, "": 1} {
		os.WriteFile(dest, []byte(base+extra), 0o644)
		if out, code := run(nil, "dest", "add", "guest", "--config", dest); code != want {
			t.Errorf("%q: %d %s", extra, code, out)
		}
	}
}
