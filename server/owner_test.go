package main

import (
	"archive/tar"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type ownerEnv struct {
	root string
	pub  *server
	adm  *server
	rs   oidcSigner
}

var ownerStates = []string{"own", "oth", "leg", "bad", "two", "mis"}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newOwnerEnv(t *testing.T) ownerEnv {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"dumps/index.html":           "STATIC-HOME-SECRET",
		"dumps/manifest.webmanifest": "{}",
		"dumps/_/dumps-bar.js":       "bar",
		"dumps/_/dumps-icon.svg":     "icon",
		"dumps/_/other.txt":          "unknown",
		"dumps/_/thumbs/other.png":   "png",
		"dumps-meta/own.json":        `{"id":"own","title":"Own dump","owner":"ana@example.com","updated":"2026-12-01T10:00:00-0300","thumb":true}`,
		"dumps-meta/oth.json":        `{"id":"oth","title":"Oth dump","owner":"bob@example.com","updated":"2026-12-02T10:00:00-0300"}`,
		"dumps-meta/leg.json":        `{"id":"leg","title":"Legacy dump","updated":"2026-12-03T10:00:00-0300"}`,
		"dumps-meta/bad.json":        `{"id":"bad","owner":"ana@example.com"`,
		"dumps-meta/two.json":        `{"id":"two","title":"Two A","owner":"ana@example.com"}{"id":"two","title":"Two B","owner":"ana@example.com"}`,
		"dumps-meta/mis.json":        `{"id":"other","title":"Mismatch","owner":"ana@example.com"}`,
		"dumps-meta/.site.json":      `{}`,
		"dumps/index/index.html":     "index-dump",
		"dumps-meta/index.json":      `{"id":"index","title":"Index dump","owner":"ana@example.com"}`,
	}
	for _, id := range ownerStates {
		files["dumps/"+id+"/index.html"] = "body-" + id
		files["dumps/"+id+"/x.css"] = "css-" + id
		files["dumps/"+id+"/sub/page.html"] = "page-" + id
		files["dumps/_/thumbs/"+id+".jpg"] = "jpg-" + id
	}
	writeTree(t, root, files)
	rs := rsaSigner{newKeypair(t, "k1")}
	ja := jwtAuth{v: oidcVerifier(t, "RS256", rs), header: "Authorization"}
	ja.allow, _ = parseRoleSet([]string{"reader@example.com"})
	ja.publishers, _ = parseRoleSet([]string{"ana@example.com", "bob@example.com"})
	ja.admins, _ = parseRoleSet([]string{"adm@example.com"})
	mk := func(role string) *server {
		return &server{root: root, baseURL: testBase, origin: testOrigin, auth: ja, role: role, logf: t.Logf, ownerRead: true}
	}
	return ownerEnv{root: root, pub: mk(rolePublic), adm: mk(roleAdmin), rs: rs}
}

func (e ownerEnv) token(t *testing.T, email string, mut func(h, c map[string]any)) string {
	return "Bearer " + oidcToken(t, e.rs, "RS256", func(h, c map[string]any) {
		c["email"] = email
		if mut != nil {
			mut(h, c)
		}
	})
}

func (e ownerEnv) call(s *server, method, path, token string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if token != "" {
		r.Header.Set("Authorization", token)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

type ownerUser struct {
	name  string
	token string
	auth  int
	admin bool
}

func (e ownerEnv) users(t *testing.T) []ownerUser {
	return []ownerUser{
		{"ana", e.token(t, "ana@example.com", nil), 0, false},
		{"Ana caixa alta", e.token(t, "ANA@Example.com", nil), 0, false},
		{"bob", e.token(t, "bob@example.com", nil), 0, false},
		{"leitor", e.token(t, "reader@example.com", nil), 0, false},
		{"admin", e.token(t, "adm@example.com", nil), 0, true},
		{"hd errado", e.token(t, "ana@example.com", func(h, c map[string]any) { c["hd"] = "evil.example" }), http.StatusForbidden, false},
		{"expirado", e.token(t, "ana@example.com", func(h, c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }), http.StatusForbidden, false},
		{"sem token", "", http.StatusForbidden, false},
	}
}

func (e ownerEnv) owns(user, state string) bool {
	u := strings.ToLower(user)
	return (state == "own" && u == "ana") || (state == "oth" && u == "bob")
}

func ownerOwner(userName string) string {
	switch userName {
	case "ana", "Ana caixa alta":
		return "ana"
	}
	return userName
}

func TestOwnerReadMatrix(t *testing.T) {
	e := newOwnerEnv(t)
	routes := []struct {
		name, path string
		allowed    int
		loc        string
	}{
		{"dir", "/%s/", 200, ""},
		{"asset", "/%s/x.css", 200, ""},
		{"sem barra", "/%s", 308, "/%s/"},
		{"index.html", "/%s/index.html", 308, "/%s/"},
		{"id.html", "/%s.html", 308, "/%s"},
		{"subpágina", "/%s/sub/page", 200, ""},
		{"subpágina .html", "/%s/sub/page.html", 308, "/%s/sub/page"},
		{"thumb", "/_/thumbs/%s.jpg", 200, ""},
	}
	for _, u := range e.users(t) {
		for _, state := range ownerStates {
			for _, rt := range routes {
				for _, method := range []string{"GET", "HEAD"} {
					path := strings.ReplaceAll(rt.path, "%s", state)
					w := e.call(e.pub, method, path, u.token, nil)
					want := 404
					if u.auth != 0 {
						want = u.auth
					} else if u.admin || e.owns(ownerOwner(u.name), state) {
						want = rt.allowed
					}
					if w.Code != want {
						t.Errorf("%s %s %s %s: %d, quer %d", u.name, state, method, path, w.Code, want)
					}
					if want == 308 && w.Header().Get("Location") != strings.ReplaceAll(rt.loc, "%s", state) {
						t.Errorf("%s %s: Location %q", u.name, path, w.Header().Get("Location"))
					}
					if want == 200 && method == "GET" && !strings.Contains(w.Body.String(), state) {
						t.Errorf("%s %s: corpo %q", u.name, path, w.Body.String())
					}
					if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
						t.Errorf("%s %s %s: Cache-Control %q", u.name, method, path, cc)
					}
				}
			}
		}
	}
}

func TestOwnerSharedRoutes(t *testing.T) {
	e := newOwnerEnv(t)
	for _, u := range e.users(t) {
		for _, c := range []struct {
			path string
			ok   bool
		}{
			{"/_/dumps-bar.js", true},
			{"/_/dumps-icon.svg", true},
			{"/_/favicon.svg", false},
			{"/manifest.webmanifest", true},
			{"/_/other.txt", false},
			{"/_/thumbs/other.png", false},
			{"/_/thumbs/", false},
			{"/_/", false},
			{"/_", false},
			{"/_dumps/", false},
			{"/_dumps/api/archive", false},
			{"/dumps-meta/own.json", false},
			{"/.site.json", false},
			{"/own/.secret", false},
		} {
			w := e.call(e.pub, "GET", c.path, u.token, nil)
			want := 404
			if u.auth != 0 {
				want = u.auth
			} else if c.ok {
				want = 200
			}
			if w.Code != want {
				t.Errorf("%s %s: %d, quer %d", u.name, c.path, w.Code, want)
			}
		}
	}
}

func TestOwnerDeniedIdenticalToMissing(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	for _, state := range []string{"oth", "leg", "bad", "two", "mis"} {
		for _, tpl := range []string{"/%s/", "/%s/x.css", "/%s", "/%s/index.html", "/%s.html", "/_/thumbs/%s.jpg", "/%s/sub/page"} {
			for _, method := range []string{"GET", "HEAD"} {
				hdr := map[string]string{"Range": "bytes=0-1", "If-Modified-Since": time.Now().UTC().Format(http.TimeFormat)}
				got := e.call(e.pub, method, strings.ReplaceAll(tpl, "%s", state), ana, hdr)
				want := e.call(e.pub, method, strings.ReplaceAll(tpl, "%s", "naoexiste"), ana, hdr)
				if got.Code != 404 || want.Code != 404 {
					t.Fatalf("%s %s: %d e %d", method, tpl, got.Code, want.Code)
				}
				if got.Body.String() != want.Body.String() {
					t.Errorf("%s %s: corpo difere: %q e %q", method, tpl, got.Body.String(), want.Body.String())
				}
				if len(got.Header()) != len(want.Header()) {
					t.Errorf("%s %s: cabeçalhos diferem: %v e %v", method, tpl, got.Header(), want.Header())
				}
				for k, v := range want.Header() {
					if got.Header().Get(k) != v[0] {
						t.Errorf("%s %s: cabeçalho %s difere", method, tpl, k)
					}
				}
				for _, k := range []string{"Last-Modified", "Etag", "Content-Range"} {
					if got.Header().Get(k) != "" {
						t.Errorf("%s %s: vazou %s", method, tpl, k)
					}
				}
			}
		}
	}
}

func TestOwnerRangeAndIfModifiedSince(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	w := e.call(e.pub, "GET", "/own/x.css", ana, map[string]string{"Range": "bytes=0-2"})
	if w.Code != 206 || w.Body.String() != "css" {
		t.Fatalf("range do dono: %d %q", w.Code, w.Body.String())
	}
	lm := w.Header().Get("Last-Modified")
	if lm == "" {
		t.Fatal("dono sem Last-Modified")
	}
	if w := e.call(e.pub, "GET", "/own/x.css", ana, map[string]string{"If-Modified-Since": lm}); w.Code != 304 {
		t.Fatalf("IMS do dono: %d", w.Code)
	}
	bob := e.token(t, "bob@example.com", nil)
	if w := e.call(e.pub, "GET", "/own/x.css", bob, map[string]string{"Range": "bytes=0-2"}); w.Code != 404 {
		t.Fatalf("range de outro: %d", w.Code)
	}
	if w := e.call(e.pub, "GET", "/own/x.css", bob, map[string]string{"If-Modified-Since": lm}); w.Code != 404 {
		t.Fatalf("IMS de outro: %d", w.Code)
	}
}

func TestOwnerTraversalAndHidden(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	for _, path := range []string{
		"/oth/%2e%2e/own/x.css/..%2f..%2foth/x.css",
		"/own/%2e%2e/oth/x.css",
		"//oth/x.css",
		"/own//..//oth/",
		"/own/..\\oth/x.css",
		"/own/%5Coth",
		"/own/x.css%00",
		"/own/%00",
		"/own/.secret",
		"/.hidden/own/x.css",
		"/own/sub/../../oth/x.css",
	} {
		w := e.call(e.pub, "GET", path, ana, nil)
		if w.Code != 404 {
			t.Errorf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
	if w := e.call(e.pub, "GET", "/own/sub/%2e%2e/x.css", ana, nil); w.Code != 200 {
		t.Errorf("normalização legítima: %d", w.Code)
	}
}

func TestOwnerIndexIDDoesNotLeakStaticHome(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	bob := e.token(t, "bob@example.com", nil)
	if w := e.call(e.pub, "GET", "/index/", ana, nil); w.Code != 200 || w.Body.String() != "index-dump" {
		t.Fatalf("controle: dono não lê o dump index: %d %q", w.Code, w.Body.String())
	}
	for _, path := range []string{"/index", "/index/", "/index.html"} {
		w := e.call(e.pub, "GET", path, bob, nil)
		if strings.Contains(w.Body.String(), "STATIC-HOME-SECRET") || strings.Contains(w.Body.String(), "index-dump") {
			t.Errorf("%s negado serviu conteúdo: %q", path, w.Body.String())
		}
	}
	if w := e.call(e.pub, "GET", "/index/", bob, nil); w.Code != 404 {
		t.Errorf("/index/ de outro: %d", w.Code)
	}
	os.RemoveAll(filepath.Join(e.root, "dumps", "index"))
	for _, path := range []string{"/index", "/index/"} {
		w := e.call(e.pub, "GET", path, ana, nil)
		if w.Code != 404 || strings.Contains(w.Body.String(), "STATIC-HOME-SECRET") {
			t.Errorf("%s sem dir: %d %q", path, w.Code, w.Body.String())
		}
	}
	if w := e.call(e.pub, "GET", "/", bob, nil); strings.Contains(w.Body.String(), "STATIC-HOME-SECRET") {
		t.Error("home estática servida")
	}
}

func TestOwnerSymlinks(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	adm := e.token(t, "adm@example.com", nil)
	expect := func(tok, path string, code int, what string) {
		t.Helper()
		if w := e.call(e.pub, "GET", path, tok, nil); w.Code != code {
			t.Errorf("%s %s: %d, quer %d (%q)", what, path, w.Code, code, w.Body.String())
		}
	}
	own := filepath.Join(e.root, "dumps", "own")
	for _, tok := range []string{ana, adm} {
		expect(tok, "/own/x.css", 200, "controle")
		expect(tok, "/own/sub/page", 200, "controle")
		expect(tok, "/_/thumbs/own.jpg", 200, "controle")
		expect(tok, "/own/", 200, "controle")
	}
	for name, target := range map[string]string{
		"link.css":      filepath.Join(e.root, "dumps", "oth", "x.css"),
		"linkdir":       filepath.Join(e.root, "dumps", "oth"),
		"linkpage.html": filepath.Join(e.root, "dumps", "oth", "sub", "page.html"),
	} {
		if err := os.Symlink(target, filepath.Join(own, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tok := range []string{ana, adm} {
		for _, path := range []string{"/own/link.css", "/own/linkdir/x.css", "/own/linkdir/", "/own/linkdir", "/own/linkpage"} {
			expect(tok, path, 404, "symlink")
		}
		expect(tok, "/own/linkpage.html", 308, "redirect do .html")
		expect(tok, "/own/x.css", 200, "controle depois")
	}
	if err := os.Symlink(filepath.Join(e.root, "dumps", "oth"), filepath.Join(e.root, "dumps", "viaid")); err != nil {
		t.Fatal(err)
	}
	writeTree(t, e.root, map[string]string{"dumps-meta/viaid.json": `{"id":"viaid","owner":"ana@example.com"}`})
	expect(ana, "/viaid/x.css", 404, "dir do id é symlink")
	expect(adm, "/viaid/x.css", 404, "dir do id é symlink")
	os.Symlink(filepath.Join(e.root, "dumps", "oth", "x.css"), filepath.Join(e.root, "dumps", "_", "thumbs", "ln.jpg"))
	writeTree(t, e.root, map[string]string{"dumps-meta/ln.json": `{"id":"ln","owner":"ana@example.com"}`})
	expect(ana, "/_/thumbs/ln.jpg", 404, "thumb symlink")
	expect(adm, "/_/thumbs/ln.jpg", 404, "thumb symlink")
	writeTree(t, e.root, map[string]string{"dumps-meta/real.json": `{"id":"own","title":"Own dump","owner":"ana@example.com"}`})
	os.Remove(filepath.Join(e.root, "dumps-meta", "own.json"))
	expect(ana, "/own/", 404, "sem manifest")
	if err := os.Symlink(filepath.Join(e.root, "dumps-meta", "real.json"), filepath.Join(e.root, "dumps-meta", "own.json")); err != nil {
		t.Fatal(err)
	}
	expect(ana, "/own/", 404, "manifest symlink com id e dono corretos")
	expect(ana, "/own/x.css", 404, "manifest symlink com id e dono corretos")
	os.Remove(filepath.Join(e.root, "dumps-meta", "own.json"))
	os.Rename(filepath.Join(e.root, "dumps-meta", "real.json"), filepath.Join(e.root, "dumps-meta", "own.json"))
	expect(ana, "/own/", 200, "manifest regular de volta")
}

func TestOwnerHomeAndListingFiltered(t *testing.T) {
	e := newOwnerEnv(t)
	body := func(s *server, path, tok string) string {
		w := e.call(s, "GET", path, tok, nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	ana := e.token(t, "ana@example.com", nil)
	bob := e.token(t, "bob@example.com", nil)
	reader := e.token(t, "reader@example.com", nil)
	adm := e.token(t, "adm@example.com", nil)
	for _, c := range []struct {
		s    *server
		path string
	}{{e.pub, "/"}, {e.adm, "/_dumps/"}} {
		a, b, r, ad := body(c.s, c.path, ana), body(c.s, c.path, bob), body(c.s, c.path, reader), body(c.s, c.path, adm)
		if !strings.Contains(a, "Own dump") || strings.Contains(a, "Oth dump") || strings.Contains(a, "Legacy dump") || strings.Contains(a, "Mismatch") {
			t.Errorf("%s ana: %s", c.path, a)
		}
		if !strings.Contains(a, "Index dump") {
			t.Errorf("%s ana sem o dump index", c.path)
		}
		if strings.Contains(a, "Two A") || strings.Contains(a, "Two B") {
			t.Errorf("%s ana viu manifest com dois objetos", c.path)
		}
		if !strings.Contains(b, "Oth dump") || strings.Contains(b, "Own dump") {
			t.Errorf("%s bob: %s", c.path, b)
		}
		for _, hidden := range []string{"Own dump", "Oth dump", "Legacy dump", "Mismatch", "Two A"} {
			if strings.Contains(r, hidden) {
				t.Errorf("%s leitor viu %q", c.path, hidden)
			}
		}
		for _, all := range []string{"Own dump", "Oth dump", "Legacy dump"} {
			if !strings.Contains(ad, all) {
				t.Errorf("%s admin sem %q", c.path, all)
			}
		}
		if strings.Contains(a, "STATIC-HOME-SECRET") || strings.Contains(ad, "STATIC-HOME-SECRET") {
			t.Errorf("%s serviu arquivo estático", c.path)
		}
	}
	if !strings.Contains(body(e.pub, "/", reader), "Nada publicado por aqui ainda.") {
		t.Error("home vazia sem o aviso")
	}
	for _, path := range []string{"/", "/_dumps/"} {
		s := e.pub
		if path != "/" {
			s = e.adm
		}
		if w := e.call(s, "GET", path, "", nil); w.Code != 403 {
			t.Errorf("%s sem token: %d", path, w.Code)
		}
		if w := e.call(s, "HEAD", path, adm, nil); w.Code != 200 || w.Body.Len() != 0 {
			t.Errorf("%s HEAD: %d", path, w.Code)
		}
		for _, tok := range []string{"", ana, adm} {
			if cc := e.call(s, "GET", path, tok, nil).Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("%s Cache-Control %q", path, cc)
			}
		}
	}
}

func TestOwnerAdminHomeAndListingMatchGolden(t *testing.T) {
	root := t.TempDir()
	meta := filepath.Join(root, "dumps-meta")
	os.MkdirAll(meta, 0o755)
	os.MkdirAll(filepath.Join(root, "dumps", "_"), 0o755)
	files, _ := filepath.Glob("testdata/many/meta/*.json")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		os.WriteFile(filepath.Join(meta, filepath.Base(f)), b, 0o644)
	}
	site, _ := os.ReadFile("testdata/site.json")
	os.WriteFile(sitePath(root), site, 0o644)
	rs := rsaSigner{newKeypair(t, "k1")}
	ja := jwtAuth{v: oidcVerifier(t, "RS256", rs), header: "Authorization"}
	ja.admins, _ = parseRoleSet([]string{"adm@example.com"})
	mk := func(role string) *server {
		return &server{root: root, baseURL: testBase, origin: testOrigin, auth: ja, role: role, logf: t.Logf, ownerRead: true}
	}
	e := ownerEnv{root: root, rs: rs}
	tok := e.token(t, "adm@example.com", nil)
	home := e.call(mk(rolePublic), "GET", "/", tok, nil)
	listing := e.call(mk(roleAdmin), "GET", "/_dumps/", tok, nil)
	check(t, "testdata/many/home.html", home.Body.Bytes())
	check(t, "testdata/many/listing.html", listing.Body.Bytes())
	if err := render(root, testBase, false); err != nil {
		t.Fatal(err)
	}
	disk, _ := os.ReadFile(filepath.Join(root, "dumps", "index.html"))
	if !bytes.Equal(disk, home.Body.Bytes()) {
		t.Error("home por requisição difere da gravada pelo render")
	}
}

func TestOwnerAdminOriginAndHealthz(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	if w := e.call(e.adm, "GET", "/own/", ana, nil); w.Code != 404 {
		t.Errorf("origem admin serviu dump: %d", w.Code)
	}
	if w := e.call(e.pub, "GET", "/healthz", "", nil); w.Code != 200 || w.Body.String() != "ok\n" {
		t.Errorf("healthz: %d", w.Code)
	}
	if w := e.call(e.pub, "POST", "/own/", ana, nil); w.Code != 405 {
		t.Errorf("POST: %d", w.Code)
	}
}

func ownerPublish(t *testing.T, s *server, id string) *httptest.ResponseRecorder {
	t.Helper()
	f := basicFields(id)
	return publishOnce(t, s, f, basicBundle(t), nil)
}

type userAuth struct{ who principal }

func (u userAuth) authenticate(r *http.Request) (string, error) { return u.who.user, nil }
func (u userAuth) principal(r *http.Request) (principal, error) { return u.who, nil }

func TestOwnerPublishRecordsAndInherits(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	m := readManifest(t, root, "abc")
	if m["owner"] != "ana@example.com" || m["publisher"] != "ana@example.com" {
		t.Fatalf("manifest: %v", m)
	}
	s.auth = userAuth{principal{user: "adm@example.com", publisher: true, admin: true}}
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatalf("admin republica: %d %s", w.Code, w.Body.String())
	}
	m = readManifest(t, root, "abc")
	if m["owner"] != "ana@example.com" || m["publisher"] != "adm@example.com" {
		t.Fatalf("herança: %v", m)
	}
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatalf("dono republica: %d", w.Code)
	}
	if m = readManifest(t, root, "abc"); m["publisher"] != "ana@example.com" || m["owner"] != "ana@example.com" {
		t.Fatalf("dono: %v", m)
	}
}

func TestOwnerPublishOverwriteNeedsOwnerOrAdmin(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	before := readTree(t, root)
	s.auth = userAuth{principal{user: "bob@example.com", publisher: true}}
	w := ownerPublish(t, s, "abc")
	if w.Code != 404 {
		t.Fatalf("não-dono: %d %s", w.Code, w.Body.String())
	}
	if after := readTree(t, root); len(after) != len(before) || after["dumps-meta/abc.json"] != before["dumps-meta/abc.json"] || after["dumps/abc/index.html"] != before["dumps/abc/index.html"] {
		t.Fatal("publish negado alterou a árvore")
	}
	noStagingLeft(t, root)
	writeTree(t, root, map[string]string{"dumps-meta/leg.json": `{"id":"leg","title":"x"}`, "dumps/leg/index.html": "old"})
	if w := ownerPublish(t, s, "leg"); w.Code != 404 {
		t.Fatalf("legado por publisher: %d", w.Code)
	}
	writeTree(t, root, map[string]string{"dumps-meta/bad.json": `{quebrado`, "dumps/bad/index.html": "old"})
	if w := ownerPublish(t, s, "bad"); w.Code != 404 {
		t.Fatalf("manifest inválido por publisher: %d", w.Code)
	}
	writeTree(t, root, map[string]string{"dumps/orf/index.html": "old"})
	if w := ownerPublish(t, s, "orf"); w.Code != 404 {
		t.Fatalf("órfão por publisher: %d", w.Code)
	}
	os.Remove(filepath.Join(root, "dumps-meta", "bad.json"))
	s.auth = userAuth{principal{user: "adm@example.com", publisher: true, admin: true}}
	if w := ownerPublish(t, s, "leg"); w.Code != 200 {
		t.Fatalf("admin sobre legado: %d %s", w.Code, w.Body.String())
	}
	if m := readManifest(t, root, "leg"); m["owner"] != nil {
		t.Fatalf("legado ganhou dono: %v", m)
	}
}

func TestOwnerPublishIgnoresForgedOwner(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	for _, k := range []string{"owner", "access", "groups"} {
		f := basicFields("abc")
		f[k] = "bob@example.com"
		if w := publishOnce(t, s, f, basicBundle(t), nil); w.Code != 400 {
			t.Fatalf("%s aceito: %d", k, w.Code)
		}
	}
	forged := makeTar(t,
		tent{name: "./", typ: tar.TypeDir, mode: 0o755},
		tent{name: "./index.html", body: "<html><head></head><body>x</body></html>"},
		tent{name: "./owner", body: "bob@example.com"},
		tent{name: "./abc.json", body: `{"id":"abc","owner":"bob@example.com"}`},
	)
	if w := publishOnce(t, s, basicFields("abc"), forged, nil); w.Code != 200 {
		t.Fatalf("publish: %d", w.Code)
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
		t.Fatalf("owner: %v", m["owner"])
	}
}

func TestOwnerFlagOffWritesNoOwner(t *testing.T) {
	s, root := newPubServer(t)
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if _, ok := readManifest(t, root, "abc")["owner"]; ok {
		t.Fatal("owner gravado com a flag desligada")
	}
}

func TestOwnerSurvivesAdminActions(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	if err := s.setField("abc", func(m manifest) { m["archived"] = true }); err != nil {
		t.Fatal(err)
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
		t.Fatalf("owner perdido: %v", m)
	}
}

func TestOwnerServeFlags(t *testing.T) {
	jwt := []string{"--auth", "jwt", "--jwt-issuer", "https://idp.example", "--jwt-audience", "a", "--jwt-jwks-url", "https://idp.example/jwks", "--hd", "example.com"}
	base := []string{"serve", "--base-url", "https://dumps.example.com", "--origin", "https://admin.example.com", "--root", t.TempDir()}
	join := func(parts ...[]string) []string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	cases := []struct {
		name string
		args []string
	}{
		{"static com jwt sem a flag", join(base, jwt, []string{"--static", "--admin-listen", "127.0.0.1:1"})},
		{"serve-dumps sem static", join(base, jwt, []string{"--serve-dumps"})},
		{"serve-dumps com none", join(base, []string{"--auth", "none", "--static", "--admin-listen", "127.0.0.1:1", "--serve-dumps"})},
		{"serve-dumps com tailscale", join(base, []string{"--auth", "tailscale", "--static", "--admin-listen", "127.0.0.1:1", "--serve-dumps"})},
		{"serve-dumps com access", join(base, []string{"--auth", "access", "--team", "t.example", "--aud", "a", "--static", "--admin-listen", "127.0.0.1:1", "--serve-dumps"})},
		{"static com access", join(base, []string{"--auth", "access", "--team", "t.example", "--aud", "a", "--static", "--admin-listen", "127.0.0.1:1"})},
		{"static com tailscale", join(base, []string{"--auth", "tailscale", "--static", "--admin-listen", "127.0.0.1:1"})},
	}
	for _, c := range cases {
		var code int
		errOut := captureStderr(t, func() { code = run(c.args) })
		if code != 1 {
			t.Errorf("%s: saída %d", c.name, code)
		}
		if errOut == "" {
			t.Errorf("%s: sem mensagem", c.name)
		}
	}
	busy, busyAdmin := busyAddr(t), busyAddr(t)
	var code int
	errOut := captureStderr(t, func() {
		code = run(join(base, jwt, []string{"--static", "--serve-dumps", "--listen", busy, "--admin-listen", busyAdmin}))
	})
	if code != 4 || strings.Contains(errOut, "--static") || strings.Contains(errOut, "--serve-dumps") {
		t.Errorf("caso feliz recusado na validação: %d %q", code, errOut)
	}
	if out := captureStdout(t, func() { run([]string{"capabilities"}) }); !strings.Contains(" "+strings.TrimSpace(out)+" ", " dump-owner-read ") {
		t.Fatalf("capabilities: %q", out)
	}
}

func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	f()
	os.Stderr = old
	w.Close()
	var b bytes.Buffer
	b.ReadFrom(r)
	return b.String()
}

func TestOwnerFailClosedManifests(t *testing.T) {
	e := newOwnerEnv(t)
	big := `{"id":"big","owner":"ana@example.com","pad":"` + strings.Repeat("x", maxManifestBytes) + `"}`
	files := map[string]string{
		"dumps-meta/owntype.json":  `{"id":"owntype","owner":5}`,
		"dumps-meta/ownempty.json": `{"id":"ownempty","owner":"  "}`,
		"dumps-meta/idtype.json":   `{"id":5,"owner":"ana@example.com"}`,
		"dumps-meta/big.json":      big,
		"dumps-meta/Bad_ID.json":   `{"id":"Bad_ID","owner":"ana@example.com","title":"Bad id dump"}`,
		"dumps-meta/dirm.json/x":   "x",
	}
	ids := []string{"owntype", "ownempty", "idtype", "big", "Bad_ID", "dirm"}
	for _, id := range ids {
		files["dumps/"+id+"/index.html"] = "body-" + id
	}
	writeTree(t, e.root, files)
	ana := e.token(t, "ana@example.com", nil)
	adm := e.token(t, "adm@example.com", nil)
	if w := e.call(e.pub, "GET", "/own/", ana, nil); w.Code != 200 {
		t.Fatalf("controle: %d", w.Code)
	}
	for _, id := range ids {
		if w := e.call(e.pub, "GET", "/"+id+"/", ana, nil); w.Code != 404 {
			t.Errorf("dono em %s: %d", id, w.Code)
		}
	}
	for _, id := range []string{"owntype", "ownempty", "idtype", "big", "dirm"} {
		if w := e.call(e.pub, "GET", "/"+id+"/", adm, nil); w.Code != 200 {
			t.Errorf("admin em %s: %d", id, w.Code)
		}
	}
	if w := e.call(e.pub, "GET", "/Bad_ID/", adm, nil); w.Code != 404 {
		t.Errorf("admin em id fora do idRe: %d", w.Code)
	}
	writeTree(t, e.root, map[string]string{"dumps/_/thumbs/Bad_ID.jpg": "jpg", "dumps/_/thumbs/own.jpg": "jpg-own"})
	if w := e.call(e.pub, "GET", "/_/thumbs/Bad_ID.jpg", adm, nil); w.Code != 404 {
		t.Errorf("admin em thumb de id fora do idRe: %d", w.Code)
	}
	if w := e.call(e.pub, "GET", "/_/thumbs/own.jpg", adm, nil); w.Code != 200 {
		t.Errorf("controle da thumb: %d", w.Code)
	}
	if w := e.call(e.pub, "GET", "/", ana, nil); strings.Contains(w.Body.String(), "Bad id dump") || !strings.Contains(w.Body.String(), "Own dump") {
		t.Errorf("home: %q", w.Body.String())
	}
}

func TestOwnerListingEdges(t *testing.T) {
	e := newOwnerEnv(t)
	ana := e.token(t, "ana@example.com", nil)
	if w := e.call(e.adm, "GET", "/_dumps", ana, nil); w.Code != 302 || w.Header().Get("Location") != "/_dumps/" {
		t.Errorf("/_dumps: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := e.call(e.adm, "GET", "/_dumps", "", nil); w.Code != 403 {
		t.Errorf("/_dumps sem token: %d", w.Code)
	}
	for _, m := range []string{"PUT", "DELETE", "PATCH"} {
		if w := e.call(e.adm, m, "/_dumps/", ana, nil); w.Code != 405 {
			t.Errorf("%s na listagem: %d", m, w.Code)
		}
	}
}

func TestOwnerRepublishWithDifferentEmailCase(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	s.auth = userAuth{principal{user: "ANA@Example.com", publisher: true}}
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatalf("dono com outra caixa: %d %s", w.Code, w.Body.String())
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
		t.Fatalf("owner: %v", m["owner"])
	}
}

func TestOwnerPublishExistenceOracle(t *testing.T) {
	s, _ := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	s.auth = userAuth{principal{user: "bob@example.com", publisher: true}}
	taken := ownerPublish(t, s, "abc")
	free := ownerPublish(t, s, "livre")
	if taken.Code != 404 || free.Code != 200 {
		t.Fatalf("existente %d, livre %d", taken.Code, free.Code)
	}
	if got := strings.TrimSpace(taken.Body.String()); got != `{"error":"não encontrado"}` {
		t.Fatalf("corpo do negado: %q", got)
	}
}

func TestActivateKeepsOwnerOfExistingManifest(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	st := filepath.Join(root, "dumps-staging", "abc")
	os.MkdirAll(st, 0o755)
	os.WriteFile(filepath.Join(st, "index.html"), []byte("novo"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", ".abc.json.tmp"), []byte(`{"v":1,"id":"abc","title":"ssh","bytes":4,"updated":"2026-12-10T10:00:00-0300","url":"`+testBase+`/abc/"}`), 0o644)
	if err := activate(root, testBase, false, "abc"); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, root, "abc")
	if m["owner"] != "ana@example.com" || m["title"] != "ssh" {
		t.Fatalf("manifest: %v", m)
	}
	st2 := filepath.Join(root, "dumps-staging", "novo")
	os.MkdirAll(st2, 0o755)
	os.WriteFile(filepath.Join(st2, "index.html"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", ".novo.json.tmp"), []byte(`{"v":1,"id":"novo","title":"x","bytes":1,"updated":"2026-12-10T10:00:00-0300","url":"`+testBase+`/novo/"}`), 0o644)
	if err := activate(root, testBase, false, "novo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := readManifest(t, root, "novo")["owner"]; ok {
		t.Fatal("activate inventou owner")
	}
}

func TestOwnerPublishFlagOffKeepsExistingOwner(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	ownerPublish(t, s, "abc")
	s.ownerRead = false
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
		t.Fatalf("owner perdido com a flag desligada: %v", m)
	}
}

func stageSSH(t *testing.T, root, id, extra string) {
	t.Helper()
	st := filepath.Join(root, "dumps-staging", id)
	os.MkdirAll(st, 0o755)
	os.WriteFile(filepath.Join(st, "index.html"), []byte("novo-"+id), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", "."+id+".json.tmp"), []byte(`{"v":1,"id":"`+id+`","title":"ssh","bytes":4,"updated":"2026-12-10T10:00:00-0300","url":"`+testBase+`/`+id+`/"`+extra+`}`), 0o644)
}

func TestActivateDoesNotInheritFromUntrustedManifest(t *testing.T) {
	_, root := newPubServer(t)
	for _, c := range []struct{ name, cur string }{
		{"id divergente", `{"id":"outro","owner":"ana@example.com"}`},
		{"dois objetos", `{"id":"abc","owner":"ana@example.com"}{"id":"abc"}`},
		{"grande", `{"id":"abc","owner":"ana@example.com","pad":"` + strings.Repeat("x", maxManifestBytes) + `"}`},
	} {
		os.RemoveAll(filepath.Join(root, "dumps", "abc"))
		writeTree(t, root, map[string]string{"dumps-meta/abc.json": c.cur, "dumps/abc/index.html": "velho"})
		stageSSH(t, root, "abc", "")
		if err := activate(root, testBase, false, "abc"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, ok := readManifest(t, root, "abc")["owner"]; ok {
			t.Errorf("%s: herdou owner", c.name)
		}
	}
	os.Remove(filepath.Join(root, "dumps-meta", "abc.json"))
	writeTree(t, root, map[string]string{"dumps-meta/real.json": `{"id":"abc","owner":"ana@example.com"}`})
	os.Symlink(filepath.Join(root, "dumps-meta", "real.json"), filepath.Join(root, "dumps-meta", "abc.json"))
	stageSSH(t, root, "abc", "")
	if err := activate(root, testBase, false, "abc"); err != nil {
		t.Fatal(err)
	}
	if _, ok := readManifest(t, root, "abc")["owner"]; ok {
		t.Error("symlink: herdou owner")
	}
}

func TestActivateStagedOwnerWins(t *testing.T) {
	_, root := newPubServer(t)
	writeTree(t, root, map[string]string{"dumps-meta/abc.json": `{"id":"abc","owner":"ana@example.com"}`, "dumps/abc/index.html": "velho"})
	stageSSH(t, root, "abc", `,"owner":"bob@example.com"`)
	if err := activate(root, testBase, false, "abc"); err != nil {
		t.Fatal(err)
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "bob@example.com" {
		t.Fatalf("owner: %v", m["owner"])
	}
}

func TestActivateRollbackKeepsOwnedManifest(t *testing.T) {
	_, root := newPubServer(t)
	cur := `{"id":"abc","owner":"ana@example.com","title":"antigo"}`
	writeTree(t, root, map[string]string{"dumps-meta/abc.json": cur, "dumps/abc/index.html": "velho", "dumps-meta/zzz.json": "{quebrado"})
	stageSSH(t, root, "abc", "")
	if err := activate(root, testBase, false, "abc"); err == nil {
		t.Fatal("activate deveria falhar")
	}
	got, _ := os.ReadFile(filepath.Join(root, "dumps-meta", "abc.json"))
	if string(got) != cur {
		t.Fatalf("manifest antigo não voltou: %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", "index.html")); string(b) != "velho" {
		t.Fatalf("conteúdo antigo não voltou: %q", b)
	}
}
