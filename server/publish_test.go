package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeAuth struct{ user string }

func (f fakeAuth) authenticate(r *http.Request) (string, error) { return f.user, nil }

type tent struct {
	name string
	typ  byte
	body string
	link string
	mode int64
}

func makeTar(t *testing.T, ents ...tent) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range ents {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: mode, Linkname: e.link, ModTime: time.Unix(1700000000, 0)}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

func mpBody(t *testing.T, fields any, content, thumb []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part := func(name string) io.Writer {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, name))
		w, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if fields != nil {
		raw, ok := fields.(string)
		if !ok {
			b, _ := json.Marshal(fields)
			raw = string(b)
		}
		part("fields").Write([]byte(raw))
	}
	if content != nil {
		part("content").Write(content)
	}
	if thumb != nil {
		part("thumb").Write(thumb)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

var fixedNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600))

const barJS = "customElements.define('dumps-bar', class extends HTMLElement {});"

func newPubServer(t *testing.T) (*server, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "dumps", "_"), 0o755)
	os.MkdirAll(filepath.Join(root, "dumps-meta"), 0o755)
	os.WriteFile(filepath.Join(root, "dumps", "_", "dumps-bar.js"), []byte(barJS), 0o644)
	cfg := defaultPublishConfig()
	cfg.enabled = true
	n := fixedNow
	s := &server{root: root, baseURL: testBase, origin: testOrigin, auth: fakeAuth{"ana@example.com"}, logf: t.Logf, publish: cfg, now: func() time.Time { return n }}
	return s, root
}

type deadlineWriter struct{ *httptest.ResponseRecorder }

func (deadlineWriter) SetReadDeadline(time.Time) error  { return nil }
func (deadlineWriter) SetWriteDeadline(time.Time) error { return nil }

func post(s *server, path string, body io.Reader, ctype, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, body)
	r.Header.Set("Content-Type", ctype)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(deadlineWriter{w}, r)
	return w
}

func publishOnce(t *testing.T, s *server, fields any, content, thumb []byte) *httptest.ResponseRecorder {
	t.Helper()
	b, ct := mpBody(t, fields, content, thumb)
	return post(s, "/_dumps/api/publish", b, ct, testOrigin)
}

func basicFields(id string) map[string]any {
	return map[string]any{"id": id, "title": "Hello", "title_explicit": true, "kind": "dir", "source_name": "site"}
}

func basicBundle(t *testing.T) []byte {
	return makeTar(t,
		tent{name: "./", typ: tar.TypeDir, mode: 0o755},
		tent{name: "./index.html", body: "<html><head><title>x</title></head><body>oi</body></html>"},
		tent{name: "./sub/", typ: tar.TypeDir, mode: 0o755},
		tent{name: "./sub/page.html", body: "<html><head></head><body>sub</body></html>"},
		tent{name: "./sub/data.txt", body: "dados"},
	)
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel+"/"] = "dir"
			return nil
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("resposta: %s", w.Body.String())
	}
	return m
}

func readManifest(t *testing.T, root, id string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "dumps-meta", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func noStagingLeft(t *testing.T, root string) {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(root, "dumps-staging", "*"))
	hidden, _ := filepath.Glob(filepath.Join(root, "dumps-staging", ".*"))
	tmp, _ := filepath.Glob(filepath.Join(root, "dumps-meta", ".*.tmp"))
	if len(left)+len(hidden)+len(tmp) != 0 {
		t.Fatalf("sobrou staging: %v %v %v", left, hidden, tmp)
	}
}

func TestPublishParityWithPrepareAndActivate(t *testing.T) {
	s, rootA := newPubServer(t)
	f := basicFields("fixed1")
	f["authors"] = []map[string]string{{"name": "Ada Lovelace", "url": "https://example.com/ada"}, {"name": "Bob"}}
	cover := testJPEG(t, 640, 400, 10)
	w := publishOnce(t, s, f, basicBundle(t), cover)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}

	rootB := t.TempDir()
	os.MkdirAll(filepath.Join(rootB, "dumps", "_"), 0o755)
	os.MkdirAll(filepath.Join(rootB, "dumps-meta"), 0o755)
	os.WriteFile(filepath.Join(rootB, "dumps", "_", "dumps-bar.js"), []byte(barJS), 0o644)
	st := filepath.Join(rootB, "dumps-staging", "fixed1")
	os.MkdirAll(filepath.Join(st, "sub"), 0o755)
	os.WriteFile(filepath.Join(st, "index.html"), []byte("<html><head><title>x</title></head><body>oi</body></html>"), 0o644)
	os.WriteFile(filepath.Join(st, "sub", "page.html"), []byte("<html><head></head><body>sub</body></html>"), 0o644)
	os.WriteFile(filepath.Join(st, "sub", "data.txt"), []byte("dados"), 0o644)
	sum := sha256.Sum256([]byte(barJS))
	version := hex.EncodeToString(sum[:])[:10]
	manifestPath := filepath.Join(rootB, "dumps-meta", ".fixed1.json.tmp")
	os.WriteFile(manifestPath, []byte(`{"v":1,"id":"fixed1","title":"Hello","kind":"dir","entry":"index.html","source_name":"site","bytes":0,
"created":"2026-12-09T10:00:00-0300","updated":"2026-12-09T10:00:00-0300","url":"https://dumps.example.com/fixed1/","machine":"https",
"bar":true,"footer":true,"authors":[{"name":"Ada Lovelace","url":"https://example.com/ada"},{"name":"Bob"}],"thumb":true,"archived":false,"title_locked":true,"source":"cli"}`), 0o644)
	spec := prepareSpec{Title: "Hello", URL: "https://dumps.example.com/fixed1/", Version: version,
		Authors: `[{"name": "Ada Lovelace", "url": "https://example.com/ada"}, {"name": "Bob"}]`, Bar: true, Footer: true, OGImage: testBase + "/_/thumbs/fixed1.jpg?v=20261209100000", OGAuthor: "Ada Lovelace, Bob"}
	os.WriteFile(st+".thumb.tmp", cover, 0o644)
	if err := prepare(st, manifestPath, spec); err != nil {
		t.Fatal(err)
	}
	if err := activate(rootB, testBase, false, "fixed1"); err != nil {
		t.Fatal(err)
	}

	a, b := readTree(t, rootA), readTree(t, rootB)
	delete(a, "dumps-meta/fixed1.json")
	delete(b, "dumps-meta/fixed1.json")
	for k := range a {
		if strings.HasPrefix(k, "dumps-staging") || strings.HasSuffix(k, ".lock") {
			delete(a, k)
		}
	}
	for k := range b {
		if strings.HasPrefix(k, "dumps-staging") || strings.HasSuffix(k, ".lock") {
			delete(b, k)
		}
	}
	if len(a) != len(b) {
		t.Fatalf("árvores diferentes: %d x %d", len(a), len(b))
	}
	for k, v := range b {
		if a[k] != v {
			t.Fatalf("difere em %s:\n%s\n---\n%s", k, a[k], v)
		}
	}
	ma, mb := readManifest(t, rootA, "fixed1"), readManifest(t, rootB, "fixed1")
	if ma["publisher"] != "ana@example.com" {
		t.Fatalf("publisher: %v", ma["publisher"])
	}
	delete(ma, "publisher")
	ja, _ := json.Marshal(ma)
	jb, _ := json.Marshal(mb)
	if string(ja) != string(jb) {
		t.Fatalf("manifest difere:\n%s\n%s", ja, jb)
	}
	if !strings.Contains(a["dumps/fixed1/index.html"], "?v="+version) {
		t.Fatal("versão da barra não veio do arquivo instalado")
	}
}

func TestPublishIgnoresClientDerivedFields(t *testing.T) {
	s, root := newPubServer(t)
	for _, k := range []string{"version", "url", "bytes", "updated", "created", "publisher", "machine", "og_image", "archived", "title_locked"} {
		f := basicFields("abc")
		f[k] = "x"
		w := publishOnce(t, s, f, basicBundle(t), nil)
		if w.Code != 400 {
			t.Fatalf("%s aceito: %d", k, w.Code)
		}
	}
	if exists(filepath.Join(root, "dumps", "abc")) || exists(filepath.Join(root, "dumps-meta", "abc.json")) {
		t.Fatal("algo foi publicado")
	}
	noStagingLeft(t, root)
}

func TestPublishNegatives(t *testing.T) {
	good := tent{name: "index.html", body: "<html><body>x</body></html>"}
	cases := []struct {
		name string
		ents []tent
		want int
	}{
		{"traversal", []tent{good, {name: "../escape.txt", body: "x"}}, 400},
		{"traversal fundo", []tent{good, {name: "a/../../escape.txt", body: "x"}}, 400},
		{"absoluto", []tent{good, {name: "/etc/escape.txt", body: "x"}}, 400},
		{"symlink", []tent{good, {name: "l", typ: tar.TypeSymlink, link: "/etc/passwd"}}, 400},
		{"hardlink", []tent{good, {name: "h", typ: tar.TypeLink, link: "index.html"}}, 400},
		{"device", []tent{good, {name: "d", typ: tar.TypeChar}}, 400},
		{"fifo", []tent{good, {name: "f", typ: tar.TypeFifo}}, 400},
		{"appledouble", []tent{good, {name: "._index.html", body: "x"}}, 400},
		{"ds_store", []tent{good, {name: "sub/.DS_Store", body: "x"}}, 400},
		{"git", []tent{good, {name: ".git/config", body: "x"}}, 400},
		{"sem index", []tent{{name: "outro.html", body: "x"}}, 400},
		{"index em subpasta", []tent{{name: "sub/index.html", body: "x"}}, 400},
		{"duplicado", []tent{good, {name: "index.html", body: "y"}}, 400},
		{"arquivo vira pasta", []tent{good, {name: "a", body: "x"}, {name: "a/b", body: "y"}}, 400},
		{"vazio", nil, 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, root := newPubServer(t)
			w := publishOnce(t, s, basicFields("abc"), makeTar(t, c.ents...), nil)
			if w.Code != c.want {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if exists(filepath.Join(root, "dumps", "abc")) || exists(filepath.Join(root, "dumps-meta", "abc.json")) {
				t.Fatal("algo foi publicado")
			}
			if exists(filepath.Join(filepath.Dir(root), "escape.txt")) || exists(filepath.Join(root, "escape.txt")) || exists(filepath.Join(root, "dumps-staging", "escape.txt")) {
				t.Fatal("arquivo escapou")
			}
			noStagingLeft(t, root)
		})
	}
}

func TestPublishLimits(t *testing.T) {
	t.Run("descomprimido", func(t *testing.T) {
		s, root := newPubServer(t)
		s.publish.maxUnpacked = 1 << 20
		big := strings.Repeat("a", 4<<20)
		w := publishOnce(t, s, basicFields("abc"), makeTar(t, tent{name: "index.html", body: big}), nil)
		if w.Code != 413 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		noStagingLeft(t, root)
	})
	t.Run("arquivos demais", func(t *testing.T) {
		s, root := newPubServer(t)
		s.publish.maxFiles = 10
		ents := []tent{{name: "index.html", body: "x"}}
		for i := 0; i < 20; i++ {
			ents = append(ents, tent{name: fmt.Sprintf("f%d.txt", i), body: "x"})
		}
		w := publishOnce(t, s, basicFields("abc"), makeTar(t, ents...), nil)
		if w.Code != 413 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		noStagingLeft(t, root)
	})
	t.Run("pastas demais", func(t *testing.T) {
		s, root := newPubServer(t)
		s.publish.maxFiles = 10
		ents := []tent{{name: "index.html", body: "x"}}
		for i := 0; i < 20; i++ {
			ents = append(ents, tent{name: fmt.Sprintf("d%d/", i), typ: tar.TypeDir})
		}
		w := publishOnce(t, s, basicFields("abc"), makeTar(t, ents...), nil)
		if w.Code != 413 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		noStagingLeft(t, root)
	})
	t.Run("corpo comprimido", func(t *testing.T) {
		s, root := newPubServer(t)
		s.publish.maxBody = 2 << 10
		var noise bytes.Buffer
		for i := 0; i < 4000; i++ {
			fmt.Fprintf(&noise, "%x", sha256.Sum256([]byte{byte(i), byte(i >> 8)}))
		}
		w := publishOnce(t, s, basicFields("abc"), makeTar(t, tent{name: "index.html", body: noise.String()}), nil)
		if w.Code != 413 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		noStagingLeft(t, root)
	})
	t.Run("nao gzip", func(t *testing.T) {
		s, _ := newPubServer(t)
		if w := publishOnce(t, s, basicFields("abc"), []byte("não sou tar"), nil); w.Code != 400 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("kind file com varios", func(t *testing.T) {
		s, _ := newPubServer(t)
		f := basicFields("abc")
		f["kind"] = "file"
		if w := publishOnce(t, s, f, basicBundle(t), nil); w.Code != 400 {
			t.Fatalf("%d", w.Code)
		}
		w := publishOnce(t, s, f, makeTar(t, tent{name: "index.html", body: "<html><body>x</body></html>"}), nil)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
}

func TestPublishGuards(t *testing.T) {
	bundle := basicBundle(t)
	t.Run("flag desligada", func(t *testing.T) {
		s, root := newPubServer(t)
		s.publish.enabled = false
		w := publishOnce(t, s, basicFields("abc"), bundle, nil)
		if w.Code != 404 {
			t.Fatalf("%d", w.Code)
		}
		if exists(filepath.Join(root, "dumps", "abc")) {
			t.Fatal("publicou com a flag desligada")
		}
	})
	t.Run("origin errado", func(t *testing.T) {
		s, _ := newPubServer(t)
		b, ct := mpBody(t, basicFields("abc"), bundle, nil)
		if w := post(s, "/_dumps/api/publish", b, ct, "https://dumps.example.com"); w.Code != 403 {
			t.Fatalf("%d", w.Code)
		}
		b, ct = mpBody(t, basicFields("abc"), bundle, nil)
		if w := post(s, "/_dumps/api/publish", b, ct, ""); w.Code != 403 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("get", func(t *testing.T) {
		s, _ := newPubServer(t)
		r := httptest.NewRequest(http.MethodGet, "/_dumps/api/publish", nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 405 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("content type", func(t *testing.T) {
		s, _ := newPubServer(t)
		if w := post(s, "/_dumps/api/publish", strings.NewReader("{}"), "application/json", testOrigin); w.Code != 415 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("sem login", func(t *testing.T) {
		s, _ := newPubServer(t)
		s.auth = accessAuth{testVerifier(t, newKeypair(t, "k"))}
		if w := publishOnce(t, s, basicFields("abc"), bundle, nil); w.Code != 403 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("sem identidade", func(t *testing.T) {
		s, root := newPubServer(t)
		s.auth = fakeAuth{""}
		if w := publishOnce(t, s, basicFields("abc"), bundle, nil); w.Code != 403 {
			t.Fatalf("%d", w.Code)
		}
		if exists(filepath.Join(root, "dumps", "abc")) {
			t.Fatal("publicou sem publicador")
		}
	})
	t.Run("listener publico", func(t *testing.T) {
		s, root := newPubServer(t)
		s.role = rolePublic
		if w := publishOnce(t, s, basicFields("abc"), bundle, nil); w.Code == 200 || exists(filepath.Join(root, "dumps", "abc")) {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("listener admin", func(t *testing.T) {
		s, _ := newPubServer(t)
		s.role = roleAdmin
		if w := publishOnce(t, s, basicFields("abc"), bundle, nil); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
	t.Run("sem barra", func(t *testing.T) {
		s, root := newPubServer(t)
		os.Remove(filepath.Join(root, "dumps", "_", "dumps-bar.js"))
		w := publishOnce(t, s, basicFields("abc"), bundle, nil)
		if w.Code != 409 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if exists(filepath.Join(root, "dumps", "abc")) || exists(filepath.Join(root, "dumps", "_", "dumps-bar.js")) {
			t.Fatal("criou conteúdo ou barra")
		}
		noStagingLeft(t, root)
	})
	t.Run("thumb nao jpeg", func(t *testing.T) {
		s, _ := newPubServer(t)
		if w := publishOnce(t, s, basicFields("abc"), bundle, []byte("PNG...")); w.Code != 400 {
			t.Fatalf("%d", w.Code)
		}
	})
	t.Run("partes", func(t *testing.T) {
		s, _ := newPubServer(t)
		if w := publishOnce(t, s, nil, bundle, nil); w.Code != 400 {
			t.Fatalf("sem fields: %d", w.Code)
		}
		if w := publishOnce(t, s, basicFields("abc"), nil, nil); w.Code != 400 {
			t.Fatalf("sem content: %d", w.Code)
		}
		if w := publishOnce(t, s, `{"title":"x"}{"x":1}`, bundle, nil); w.Code != 400 {
			t.Fatalf("fields com lixo: %d", w.Code)
		}
	})
	t.Run("validacao", func(t *testing.T) {
		s, _ := newPubServer(t)
		mut := func(k string, v any) map[string]any { f := basicFields("abc"); f[k] = v; return f }
		for name, f := range map[string]map[string]any{
			"id":        mut("id", "../x"),
			"titulo":    mut("title", "a\u0000b"),
			"kind":      mut("kind", "zip"),
			"source":    mut("source", "web"),
			"nome":      mut("source_name", "a/b"),
			"autor":     mut("authors", []map[string]string{{"name": ""}}),
			"autor url": mut("authors", []map[string]string{{"name": "A", "url": "javascript:alert(1)"}}),
		} {
			if w := publishOnce(t, s, f, bundle, nil); w.Code != 400 {
				t.Fatalf("%s: %d", name, w.Code)
			}
		}
	})
}

func TestPublishRepublishKeepsState(t *testing.T) {
	s, root := newPubServer(t)
	f := basicFields("abc")
	f["source"] = "agent"
	if w := publishOnce(t, s, f, basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	first := readManifest(t, root, "abc")
	if err := s.setField("abc", func(m manifest) { m["archived"] = true; m["title"] = "Renomeado"; m["title_locked"] = true }); err != nil {
		t.Fatal(err)
	}
	later := fixedNow.Add(2 * time.Hour)
	s.now = func() time.Time { return later }
	f2 := basicFields("abc")
	f2["title"] = "Do HTML"
	f2["title_explicit"] = false
	if w := publishOnce(t, s, f2, makeTar(t, tent{name: "index.html", body: "<html><body>v2</body></html>"}), nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	m := readManifest(t, root, "abc")
	if m["created"] != first["created"] || m["updated"] == first["updated"] {
		t.Fatalf("created/updated: %v %v", m["created"], m["updated"])
	}
	if m["archived"] != true || m["title"] != "Renomeado" || m["title_locked"] != true || m["source"] != "agent" {
		t.Fatalf("estado perdido: %v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", "index.html")); !strings.Contains(string(b), "v2") {
		t.Fatal("conteúdo não trocou")
	}
	f3 := basicFields("abc")
	f3["title"] = "Explícito"
	if w := publishOnce(t, s, f3, basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if m := readManifest(t, root, "abc"); m["title"] != "Explícito" || m["archived"] != true {
		t.Fatalf("título explícito: %v", m)
	}
	f4 := basicFields("abc")
	f4["hidden"] = true
	f5 := basicFields("novo")
	f5["hidden"] = true
	if w := publishOnce(t, s, f5, basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if readManifest(t, root, "novo")["archived"] != true {
		t.Fatal("hidden não arquivou")
	}
	noStagingLeft(t, root)
}

func TestPublishGeneratesID(t *testing.T) {
	s, root := newPubServer(t)
	f := basicFields("")
	delete(f, "id")
	thumb := append([]byte{0xff, 0xd8, 0xff, 0xe0}, []byte("jpegdata")...)
	w := publishOnce(t, s, f, basicBundle(t), thumb)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	resp := decode(t, w)
	id, _ := resp["id"].(string)
	if !regexp.MustCompile(`^[a-z2-7]{10}$`).MatchString(id) {
		t.Fatalf("id: %q", id)
	}
	if resp["url"] != testBase+"/"+id+"/" {
		t.Fatalf("url: %v", resp["url"])
	}
	m := readManifest(t, root, id)
	if m["thumb"] != true || m["publisher"] != "ana@example.com" || m["machine"] != "https" {
		t.Fatalf("manifest: %v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dumps", "_", "thumbs", id+".jpg")); !bytes.Equal(b, thumb) {
		t.Fatal("miniatura não instalada")
	}
	html, _ := os.ReadFile(filepath.Join(root, "dumps", id, "index.html"))
	if !strings.Contains(string(html), testBase+"/_/thumbs/"+id+".jpg?v=20261209100000") {
		t.Fatalf("og:image: %s", html)
	}
}

func TestPublishNeverReplacesBar(t *testing.T) {
	s, root := newPubServer(t)
	os.MkdirAll(filepath.Join(root, "dumps-staging"), 0o755)
	os.WriteFile(filepath.Join(root, "dumps-staging", "abc.bar.tmp"), []byte("evil"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-staging", ".pub-abc.bar.tmp"), []byte("evil"), 0o644)
	w := publishOnce(t, s, basicFields("abc"), makeTar(t,
		tent{name: "index.html", body: "x"}, tent{name: "_/dumps-bar.js", body: "evil"}), nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dumps", "_", "dumps-bar.js")); string(b) != barJS {
		t.Fatalf("barra trocada: %s", b)
	}
}

func TestPublishPublisherFromAccessToken(t *testing.T) {
	kp := newKeypair(t, "k1")
	post1 := func(s *server, tok string) *httptest.ResponseRecorder {
		b, ct := mpBody(t, basicFields("abc"), basicBundle(t), nil)
		r := httptest.NewRequest(http.MethodPost, "/_dumps/api/publish", b)
		r.Header.Set("Content-Type", ct)
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Cf-Access-Jwt-Assertion", tok)
		w := httptest.NewRecorder()
		s.ServeHTTP(deadlineWriter{w}, r)
		return w
	}
	s, root := newPubServer(t)
	s.auth = accessAuth{testVerifier(t, kp)}
	svc := kp.token(t, func(h, c map[string]any) { delete(c, "email"); c["common_name"] = "abc123.access" })
	if w := post1(s, svc); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if readManifest(t, root, "abc")["publisher"] != "service:abc123.access" {
		t.Fatal("common_name não virou publisher")
	}
	if w := post1(s, kp.token(t, nil)); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if readManifest(t, root, "abc")["publisher"] != "g@example.com" {
		t.Fatal("email deve vencer")
	}
	none := kp.token(t, func(h, c map[string]any) { delete(c, "email") })
	if w := post1(s, none); w.Code != 403 {
		t.Fatalf("sem email nem common_name: %d", w.Code)
	}
}

func TestPublisherNeverReachesPublicPages(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "dumps-meta"), 0o755)
	const marker = "PUBLISHER-MARKER-9f3a"
	os.WriteFile(filepath.Join(root, "dumps-meta", "a.json"), []byte(`{"id":"a","title":"Titulo visivel","updated":"2026-11-19T20:00:00-0300","url":"https://dumps.example.com/a/","publisher":"`+marker+`","machine":"m1"}`), 0o644)
	if err := render(root, testBase, false); err != nil {
		t.Fatal(err)
	}
	home, _ := os.ReadFile(filepath.Join(root, "dumps", "index.html"))
	listing, _ := os.ReadFile(filepath.Join(root, "admin", "index.html"))
	if !strings.Contains(string(home), "Titulo visivel") || !strings.Contains(string(listing), "Titulo visivel") || !strings.Contains(string(listing), "m1") {
		t.Fatal("controle: o render não mostrou os campos conhecidos")
	}
	if strings.Contains(string(home), marker) || strings.Contains(string(listing), marker) {
		t.Fatal("publisher vazou para home ou listagem")
	}
}

func TestPublishConcurrentSameID(t *testing.T) {
	s, root := newPubServer(t)
	s.publish.slots = make(chan struct{}, 16)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf("<html><body>versao-%d</body></html>", i)
			w := publishOnce(t, s, basicFields("same"), makeTar(t, tent{name: "index.html", body: body}, tent{name: fmt.Sprintf("only-%d.txt", i), body: "x"}), nil)
			codes[i] = w.Code
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("upload %d: %d", i, c)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, "dumps", "same"))
	if len(entries) != 2 {
		t.Fatalf("mistura de uploads: %v", entries)
	}
	var n int
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "only-") {
			n++
			idx := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "only-"), ".txt")
			html, _ := os.ReadFile(filepath.Join(root, "dumps", "same", "index.html"))
			if !strings.Contains(string(html), "versao-"+idx) {
				t.Fatalf("index e arquivo de uploads diferentes: %s %s", e.Name(), html)
			}
		}
	}
	if n != 1 {
		t.Fatal("esperava exatamente um arquivo do upload vencedor")
	}
	noStagingLeft(t, root)
}

func TestPublishNormalizesModes(t *testing.T) {
	s, root := newPubServer(t)
	w := publishOnce(t, s, basicFields("abc"), makeTar(t,
		tent{name: "index.html", body: "x", mode: 0o777},
		tent{name: "d/", typ: tar.TypeDir, mode: 0o700},
		tent{name: "d/run.sh", body: "x", mode: 0o4755},
	), nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for p, want := range map[string]fs.FileMode{"index.html": 0o644, "d": 0o755, "d/run.sh": 0o644} {
		st, err := os.Stat(filepath.Join(root, "dumps", "abc", p))
		if err != nil || st.Mode().Perm() != want || st.Mode()&(fs.ModeSetuid|fs.ModeSetgid) != 0 {
			t.Fatalf("%s: %v %v", p, st.Mode(), err)
		}
	}
}

func TestPublishSystemTarBundles(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("sem tar")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "index.html"), []byte("<html><body>oi</body></html>"), 0o644)
	nonASCII := "caf\u0065\u0301-ação.html"
	os.WriteFile(filepath.Join(src, "sub", nonASCII), []byte("<html><body>acentuado</body></html>"), 0o644)
	if _, err := exec.LookPath("xattr"); err == nil {
		exec.Command("xattr", "-w", "com.example.k", "v", filepath.Join(src, "index.html")).Run()
	}
	mk := func(name string, env ...string) []byte {
		out := filepath.Join(dir, name)
		cmd := exec.Command("tar", "-czf", out, "-C", src, ".")
		cmd.Env = append(os.Environ(), env...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("tar: %v %s", err, b)
		}
		b, _ := os.ReadFile(out)
		return b
	}
	t.Run("sem arquivos AppleDouble", func(t *testing.T) {
		s, root := newPubServer(t)
		w := publishOnce(t, s, basicFields("abc"), mk("clean.tgz", "COPYFILE_DISABLE=1"), nil)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if b, err := os.ReadFile(filepath.Join(root, "dumps", "abc", "sub", nonASCII)); err != nil || !strings.Contains(string(b), "acentuado") {
			t.Fatalf("nome não ASCII: %v", err)
		}
	})
	t.Run("com AppleDouble", func(t *testing.T) {
		b := mk("dirty.tgz")
		hasAD := false
		zr, _ := gzip.NewReader(bytes.NewReader(b))
		tr := tar.NewReader(zr)
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			if strings.Contains(h.Name, "._") {
				hasAD = true
			}
		}
		s, root := newPubServer(t)
		w := publishOnce(t, s, basicFields("abc"), b, nil)
		if hasAD {
			if runtime.GOOS != "darwin" {
				t.Log("tar gerou ._ fora do macOS")
			}
			if w.Code != 400 || !strings.Contains(w.Body.String(), "COPYFILE_DISABLE") {
				t.Fatalf("esperava recusa com dica: %d %s", w.Code, w.Body.String())
			}
			noStagingLeft(t, root)
			return
		}
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})
}

func rawUpload(t *testing.T, addr, ctype string, raw []byte, chunks int, gap time.Duration) int {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	type result struct {
		code int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			done <- result{0, err}
			return
		}
		resp.Body.Close()
		done <- result{resp.StatusCode, nil}
	}()
	head := fmt.Sprintf("POST /_dumps/api/publish HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n", addr, testOrigin, ctype, len(raw))
	go func() {
		conn.Write([]byte(head))
		step := len(raw)/chunks + 1
		for i := 0; i < len(raw); i += step {
			if _, err := conn.Write(raw[i:min(i+step, len(raw))]); err != nil {
				return
			}
			time.Sleep(gap)
		}
	}()
	r := <-done
	if r.err != nil {
		t.Fatalf("sem resposta do servidor: %v", r.err)
	}
	return r.code
}

func TestPublishSlowUploadHonoursIdleNotReadTimeout(t *testing.T) {
	s, root := newPubServer(t)
	s.publish.idle = time.Second
	ts := httptest.NewUnstartedServer(s)
	ts.Config.ReadTimeout = 300 * time.Millisecond
	ts.Config.ReadHeaderTimeout = time.Second
	ts.Start()
	defer ts.Close()
	addr := strings.TrimPrefix(ts.URL, "http://")
	body, ct := mpBody(t, basicFields("slow"), basicBundle(t), nil)
	raw := body.Bytes()
	start := time.Now()
	if code := rawUpload(t, addr, ct, raw, 4, 200*time.Millisecond); code != 200 {
		t.Fatalf("upload lento mas vivo: %d", code)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Fatal("o upload não passou do ReadTimeout do servidor, o teste não prova nada")
	}
	if !exists(filepath.Join(root, "dumps", "slow", "index.html")) {
		t.Fatal("não publicou")
	}
	os.RemoveAll(filepath.Join(root, "dumps", "slow"))
	if code := rawUpload(t, addr, ct, raw, 2, 1600*time.Millisecond); code != http.StatusRequestTimeout {
		t.Fatalf("upload parado: esperava 408, veio %d", code)
	}
	if exists(filepath.Join(root, "dumps", "slow", "index.html")) {
		t.Fatal("publicou upload parado")
	}
}

func TestPublishRefusesSameOrigin(t *testing.T) {
	for _, c := range []struct{ origin, base string }{
		{"https://dumps.example.com", "https://dumps.example.com"},
		{"https://Dumps.Example.com:443", "https://dumps.example.com/"},
		{"http://127.0.0.1:80", "http://127.0.0.1"},
	} {
		root := t.TempDir()
		os.MkdirAll(filepath.Join(root, "dumps-meta"), 0o755)
		code := run([]string{"serve", "--publish", "--auth", "none", "--base-url", c.base, "--origin", c.origin, "--root", root})
		if code != 1 {
			t.Fatalf("%v: código %d", c, code)
		}
	}
	if err := checkPublishOrigin("https://admin.example.com", "https://dumps.example.com"); err != nil {
		t.Fatalf("origens diferentes deviam passar: %v", err)
	}
	if err := checkPublishOrigin("http://127.0.0.1:18991", "http://127.0.0.1:18990"); err != nil {
		t.Fatalf("portas diferentes deviam passar: %v", err)
	}
	if err := checkPublishOrigin("https://a.example", "https://a.example/"); err == nil {
		t.Fatal("mesma origem devia falhar")
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://a.example", "https://b.example", false},
		{"http://127.0.0.1:18990", "http://127.0.0.1:18991", false},
		{"http://a.example", "https://a.example", false},
		{"https://a.example:443", "https://A.example", true},
	} {
		got, err := sameOrigin(c.a, c.b)
		if err != nil || got != c.want {
			t.Fatalf("%v: %v %v", c, got, err)
		}
	}
}

func TestPublishBusyWhenSlotsFull(t *testing.T) {
	s, _ := newPubServer(t)
	s.publish.slots = make(chan struct{}, 1)
	s.publish.slots <- struct{}{}
	w := publishOnce(t, s, basicFields("abc"), basicBundle(t), nil)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("%d", w.Code)
	}
	<-s.publish.slots
	if w := publishOnce(t, s, basicFields("abc"), basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
}

func TestPublishTotalTimeoutCapsASlowDrip(t *testing.T) {
	s, root := newPubServer(t)
	s.publish.timeout = 400 * time.Millisecond
	s.publish.idle = 5 * time.Second
	ts := httptest.NewServer(s)
	defer ts.Close()
	body, ct := mpBody(t, basicFields("drip"), basicBundle(t), nil)
	code := rawUpload(t, strings.TrimPrefix(ts.URL, "http://"), ct, body.Bytes(), 6, 200*time.Millisecond)
	if code != http.StatusRequestTimeout {
		t.Fatalf("esperava 408, veio %d", code)
	}
	if exists(filepath.Join(root, "dumps", "drip")) {
		t.Fatal("publicou depois do teto de tempo")
	}
}

func TestPublishNeedsDeadlineSupport(t *testing.T) {
	s, root := newPubServer(t)
	b, ct := mpBody(t, basicFields("abc"), basicBundle(t), nil)
	r := httptest.NewRequest(http.MethodPost, "/_dumps/api/publish", b)
	r.Header.Set("Content-Type", ct)
	r.Header.Set("Origin", testOrigin)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 500 || exists(filepath.Join(root, "dumps", "abc")) {
		t.Fatalf("%d", w.Code)
	}
}

func TestPublishKeepsGAOfInstalledBar(t *testing.T) {
	run := func(t *testing.T, bar string) (string, string, string) {
		s, root := newPubServer(t)
		barPath := filepath.Join(root, "dumps", "_", "dumps-bar.js")
		os.WriteFile(barPath, []byte(bar), 0o644)
		if w := publishOnce(t, s, basicFields("abc"), basicBundle(t), nil); w.Code != 200 {
			t.Fatalf("%d", w.Code)
		}
		after, _ := os.ReadFile(barPath)
		home, _ := os.ReadFile(filepath.Join(root, "dumps", "index.html"))
		page, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", "index.html"))
		if string(after) != bar {
			t.Fatal("a barra instalada mudou")
		}
		return barVersion(barPath), string(home), string(page)
	}
	t.Run("com GA", func(t *testing.T) {
		v, home, page := run(t, barJS+"window.__dumpsGa=1;")
		if !strings.Contains(home, `/_/dumps-bar.js?v=`+v+`"`) {
			t.Fatalf("a home perdeu o script com GA da barra instalada (v=%s)", v)
		}
		if !strings.Contains(page, `/_/dumps-bar.js?v=`+v+`"`) {
			t.Fatal("a página não usa a versão da barra instalada")
		}
	})
	t.Run("sem GA", func(t *testing.T) {
		v, home, page := run(t, barJS)
		if strings.Contains(home, "/_/dumps-bar.js") {
			t.Fatal("controle: a home não devia carregar a barra sem GA")
		}
		if !strings.Contains(page, `/_/dumps-bar.js?v=`+v+`"`) {
			t.Fatal("a página não usa a versão da barra instalada")
		}
	})
}

func TestPublishDoesNotTouchSSHStaging(t *testing.T) {
	s, root := newPubServer(t)
	st := filepath.Join(root, "dumps-staging")
	os.MkdirAll(filepath.Join(st, "abc"), 0o755)
	os.WriteFile(filepath.Join(st, "abc", "index.html"), []byte("ssh"), 0o644)
	os.WriteFile(filepath.Join(st, "abc.thumb.tmp"), []byte("ssh"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", ".abc.json.tmp"), []byte("ssh"), 0o644)
	if w := publishOnce(t, s, basicFields("abc"), basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	for _, p := range []string{filepath.Join(st, "abc", "index.html"), filepath.Join(st, "abc.thumb.tmp"), filepath.Join(root, "dumps-meta", ".abc.json.tmp")} {
		if b, err := os.ReadFile(p); err != nil || string(b) != "ssh" {
			t.Fatalf("o publish https mexeu em %s", p)
		}
	}
}

func TestSSHActivateDoesNotTouchHTTPSStaging(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "dumps-meta"), 0o755)
	st := filepath.Join(root, "dumps-staging")
	os.MkdirAll(filepath.Join(st, ".pub-abc"), 0o755)
	os.WriteFile(filepath.Join(st, ".pub-abc", "index.html"), []byte("https"), 0o644)
	os.WriteFile(filepath.Join(st, ".pub-abc.thumb.tmp"), []byte("https"), 0o644)
	os.WriteFile(filepath.Join(st, ".pub-abc.bar.tmp"), []byte("https"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", "..pub-abc.json.tmp"), []byte("https"), 0o644)
	stageDump(t, root, "abc", "v1")
	if err := activate(root, testBase, false, "abc"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(st, ".pub-abc", "index.html"), filepath.Join(st, ".pub-abc.thumb.tmp"), filepath.Join(st, ".pub-abc.bar.tmp"), filepath.Join(root, "dumps-meta", "..pub-abc.json.tmp")} {
		if b, err := os.ReadFile(p); err != nil || string(b) != "https" {
			t.Fatalf("o activate ssh mexeu em %s", p)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", "index.html")); string(b) != "v1" {
		t.Fatal("controle: o activate ssh não ativou")
	}
}

func TestHTTPSPublishCleansItsOwnLeftovers(t *testing.T) {
	s, root := newPubServer(t)
	st := filepath.Join(root, "dumps-staging")
	os.MkdirAll(filepath.Join(st, ".pub-abc"), 0o755)
	os.WriteFile(filepath.Join(st, ".pub-abc", "stale.txt"), []byte("stale"), 0o644)
	os.WriteFile(filepath.Join(st, ".pub-abc.thumb.tmp"), []byte("stale"), 0o644)
	os.WriteFile(filepath.Join(st, ".pub-abc.bar.tmp"), []byte("stale"), 0o644)
	os.WriteFile(filepath.Join(root, "dumps-meta", "..pub-abc.json.tmp"), []byte("stale"), 0o644)
	if w := publishOnce(t, s, basicFields("abc"), basicBundle(t), nil); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if exists(filepath.Join(root, "dumps", "abc", "stale.txt")) {
		t.Fatal("sobra entrou no dump")
	}
	noStagingLeft(t, root)
}
