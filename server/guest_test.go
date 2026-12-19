package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func guestPage(t *testing.T, root, id, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "dumps", id, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGuestPageIsNeverStoredAsHTML(t *testing.T) {
	for name, body := range map[string]string{
		"documento":       `<!doctype html><html lang="pt"><head><title>x</title></head><body><p>oi</p></body></html>`,
		"rodapé falso":    `<dumps-footer authors='[{"name":"Dono"}]'></dumps-footer>`,
		"comentário":      `<!-- nunca fecha`,
		"fecha documento": `</body></html>`,
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newPublishOnly(t)
			w := publishOnce(t, s, basicFields("abc"), guestBundle(t, "\xef\xbb\xbf"+body), nil)
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			files, err := os.ReadDir(filepath.Join(root, "dumps", "abc"))
			if err != nil || len(files) != 1 || files[0].Name() != guestFile {
				t.Fatalf("%v %v", files, err)
			}
			page := guestPage(t, root, "abc", guestFile)
			own, isLast := strings.CutSuffix(page, body)
			if !isLast || !strings.HasPrefix(own, "<!doctype html>") || strings.Count(own, "<script") != 2 || !strings.Contains(own, `\"name\": \"Ana Souza\"`) || strings.Contains(own, "__DUMPS") || strings.Contains(own, "\xef\xbb\xbf") {
				t.Fatal(page)
			}
			m := readManifest(t, root, "abc")
			if m["entry"] != guestFile || m["bar"] != true || m["footer"] != true {
				t.Fatalf("%v", m)
			}
		})
	}
}

func TestGuestChromeCannotBreakOutOfTheScript(t *testing.T) {
	s, root := newPublishOnly(t)
	f := basicFields("abc")
	f["title"] = `</script><script>alert(1)</script>"'`
	if w := publishOnce(t, s, f, guestBundle(t, "oi"), nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if page := guestPage(t, root, "abc", guestFile); strings.Count(page, "<script") != 2 || strings.Count(page, "</script>") != 2 {
		t.Fatal(page)
	}
}

func TestOwnerRepublishReplacesGuestPage(t *testing.T) {
	s, root := newPublishOnly(t)
	if w := publishAs(t, *s, "ana@example.com", "abc", "da ana"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	full := *s
	full.publishOnly = false
	if w := publishAs(t, full, "dono@example.com", "abc", "do dono"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if exists(filepath.Join(root, "dumps", "abc", guestFile)) || !strings.Contains(guestPage(t, root, "abc", "index.html"), "do dono") {
		t.Fatal("sobrou página de convidado")
	}
}

func caddyGet(t *testing.T, base, rawPath string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Opaque = strings.TrimPrefix(base, "http:") + rawPath
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestGuestCaddyfile(t *testing.T) {
	raw, err := os.ReadFile("../deploy/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(raw), "handle @guest {")
	block, _, _ = strings.Cut(block, "file_server")
	if strings.Count(string(raw), "text/html") != 1 || !strings.Contains(block, "text/html") || !strings.Contains(block, `Content-Security-Policy "sandbox `) ||
		strings.Contains(block, "allow-same-origin") || strings.Contains(block, "allow-top-navigation") || !strings.Contains(block, "allow-scripts") {
		t.Fatalf("bloco do convidado: %s", block)
	}
	caddy, err := exec.LookPath("caddy")
	if err != nil {
		t.Skip("caddy ausente")
	}
	s, root := newPublishOnly(t)
	if w := publishAs(t, *s, "ana@example.com", "visita", "<script>1</script>"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	owner := *s
	owner.publishOnly = false
	if w := publishAs(t, owner, "dono@example.com", "dono", "meu"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	ports := [2]string{}
	for i := range ports {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, ports[i], _ = net.SplitHostPort(l.Addr().String())
		l.Close()
	}
	conf := strings.NewReplacer("/home/you", root, ":8081 {", ":"+ports[0]+" {", ":8080 {", ":"+ports[1]+" {").Replace(string(raw))
	file := filepath.Join(t.TempDir(), "Caddyfile")
	os.WriteFile(file, []byte(conf), 0o600)
	cmd := exec.Command(caddy, "run", "--config", file, "--adapter", "caddyfile")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	base := "http://127.0.0.1:" + ports[0]
	for i := 0; ; i++ {
		if c, err := net.Dial("tcp", "127.0.0.1:"+ports[0]); err == nil {
			c.Close()
			break
		}
		if i == 100 {
			t.Fatal("caddy não subiu")
		}
		time.Sleep(50 * time.Millisecond)
	}
	served := 0
	for _, p := range []string{"/visita/", "/visita", "//visita/", "/visita//", "/./visita/", "/dono/../visita/", "/%76isita/", "/visita%2f", "/VISITA/", "/visita/?x=1", "/visita/index.html", "/visita/index",
		"/visita/dumps-guest.txt", "/visita/dumps-guest", "/visita/dumps-guest.html", "/visita/dumps-guest.txt/", "/visita/DUMPS-GUEST.TXT", "/visita/%64umps-guest.txt", "/visita;x/", "/*/", "/v%3fsita/"} {
		for _, hdr := range []map[string]string{nil, {"Range": "bytes=0-40"}, {"Accept-Encoding": "gzip"}, {"If-None-Match": "*"}} {
			res := caddyGet(t, base, p, hdr)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			ct, csp := res.Header.Get("Content-Type"), res.Header.Get("Content-Security-Policy")
			sandboxed := strings.HasPrefix(csp, "sandbox ") && !strings.Contains(csp, "allow-same-origin") && res.Header.Get("Cache-Control") == "no-store"
			if sandboxed {
				served++
			}
			if !sandboxed && (res.StatusCode < 300 || strings.Contains(string(body), "Ana Souza")) {
				t.Errorf("%s %v: %d %q sem sandbox", p, hdr, res.StatusCode, ct)
			}
			if strings.HasSuffix(strings.ToLower(strings.ReplaceAll(p, "%64", "d")), "dumps-guest.txt") && res.StatusCode != 404 {
				t.Errorf("%s %v: %d, esperado 404", p, hdr, res.StatusCode)
			}
		}
	}
	if served == 0 {
		t.Fatal("controle: a página do convidado não foi servida")
	}
	res := caddyGet(t, base, "/visita/", nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(string(body), "Ana Souza") {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	res = caddyGet(t, base, "/dono/", nil)
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") != "" || !strings.Contains(string(body), "<dumps-footer") {
		t.Fatalf("post do dono mudou: %d %v", res.StatusCode, res.Header)
	}
}

func TestGuestAuthorComesFromTheServer(t *testing.T) {
	s, root := newPublishOnly(t)
	f := basicFields("abc")
	f["authors"] = []map[string]any{{"name": "Dono", "url": "https://dono.example"}}
	f["bar"], f["footer"] = false, false
	if w := publishOnce(t, s, f, guestBundle(t, "<p>oi</p>"), nil); w.Code != 200 || strings.Contains(w.Body.String(), "ana@") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	page := guestPage(t, root, "abc", guestFile)
	if strings.Contains(page, "Dono") || !strings.Contains(page, `\"name\": \"Ana Souza\"`) || !strings.Contains(page, "Publicado por Ana Souza em ") {
		t.Fatal(page)
	}
	if err := s.setField("abc", func(m manifest) { m["archived"] = false }); err != nil {
		t.Fatal(err)
	}
	if !onHome(t, root, "abc") {
		t.Fatal("controle: o dump devia estar na home")
	}
	for path, body := range readTree(t, filepath.Join(root, "dumps")) {
		if strings.Contains(strings.ToLower(body), "ana@example.com") {
			t.Fatalf("identidade exposta em %s", path)
		}
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
		t.Fatalf("owner: %v", m["owner"])
	}
}

func TestGuestRefusals(t *testing.T) {
	page := tent{name: "index.html", body: "<p>oi</p>"}
	for name, tc := range map[string]struct {
		user   string
		bundle []byte
		code   int
	}{
		"sem nome no mapa": {"eva@example.com", makeTar(t, page), 403},
		"outra página":     {"ana@example.com", makeTar(t, page, tent{name: "b.html", body: "x"}), 400},
		"script avulso":    {"ana@example.com", makeTar(t, page, tent{name: "a.js", body: "x"}), 400},
		"svg em pasta":     {"ana@example.com", makeTar(t, page, tent{name: "i/a.svg", body: "<svg/>"}), 400},
		"utf-16":           {"ana@example.com", guestBundle(t, "\xff\xfe<\x00p\x00>\x00"), 400},
		"latin-1":          {"ana@example.com", guestBundle(t, "a\xe7\xe3o"), 400},
		"grande demais":    {"ana@example.com", guestBundle(t, string(bytes.Repeat([]byte("a"), maxGuestHTML+1))), 413},
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newPublishOnly(t)
			if w := publishAs(t, *s, "ana@example.com", "abc", "antes"); w.Code != 200 {
				t.Fatal(w.Code)
			}
			before := readTree(t, root)
			s.auth = fakeAuth{tc.user}
			if w := publishOnce(t, s, basicFields("abc"), tc.bundle, nil); w.Code != tc.code || strings.Contains(w.Body.String(), "@") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if !reflect.DeepEqual(before, readTree(t, root)) {
				t.Fatal("a recusa alterou a árvore")
			}
		})
	}
}

func TestOwnerPublishIsNotWrapped(t *testing.T) {
	s, root := newPubServer(t)
	f := basicFields("abc")
	f["authors"] = []map[string]any{{"name": "Dono"}}
	w := publishOnce(t, s, f, basicBundle(t), nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if page := guestPage(t, root, "abc", "index.html"); !strings.Contains(page, "<dumps-footer") || !strings.Contains(page, "Dono") {
		t.Fatal(page)
	}
}

func TestGuestAuthorsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "names.json")
	load := func(body string) (map[string]string, error) {
		os.WriteFile(path, []byte(body), 0o600)
		return loadGuestAuthors(path)
	}
	if m, err := load(`{" Ana@Example.com ":"Ana Souza","service:x.access":"Robô"}`); err != nil || m["ana@example.com"] != "Ana Souza" || m["service:x.access"] != "Robô" {
		t.Fatalf("%v %v", m, err)
	}
	for _, body := range []string{``, `{}`, `[]`, `null`, `{"a@x.example":""}`, `{"a@x.example":1}`, `{"":"A"}`, `{"a@x.example":"a@x.example"}`, `{"a@x.example":"A\nB"}`, `{"a@x.example":"A","A@x.example":"B"}`, `{"a@x.example":"A"} x`} {
		if _, err := load(body); err == nil || strings.Contains(err.Error(), "x.example") {
			t.Errorf("%q: %v", body, err)
		}
	}
	args := []string{"serve", "--base-url", "https://d.example.com", "--origin", "https://p.example.com", "--root", t.TempDir(), "--listen", busyAddr(t), "--auth", "access", "--team", "t.example", "--aud", "a", "--publish"}
	for name, extra := range map[string][]string{"sem nomes": {"--publish-only"}, "sem publish-only": {"--guest-authors", path}, "arquivo inexistente": {"--publish-only", "--guest-authors", path + ".x"}} {
		code := 0
		out := captureStderr(t, func() { code = run(append(append([]string{}, args...), extra...)) })
		if code != 1 || !strings.Contains(out, "--guest-authors") {
			t.Errorf("%s: %d %q", name, code, out)
		}
	}
}
