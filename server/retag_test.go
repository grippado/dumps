package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const authorHead = `<meta name="author" content="Fulana Fictícia"><meta name="description" content="descrição autoral"><meta name="theme-color" content="#000">`

func crawl(t *testing.T, s *server, target string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Header.Set("User-Agent", "facebookexternalhit/1.1")
	w := httptest.NewRecorder()
	s.serveStatic(w, r)
	return w
}

func legacyDump(t *testing.T, root, id string, guest bool, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, "dumps", id)
	sp := prepareSpec{Title: "Legado " + id, URL: testBase + "/" + id + "/", Version: "1", Authors: "[]", OGAuthor: "Fulana Fictícia"}
	for name, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if guest {
		if err := writeGuestPage(dir, sp); err != nil {
			t.Fatal(err)
		}
	} else if err := injectOG(dir, sp); err != nil {
		t.Fatal(err)
	}
	m := manifest{"v": 1, "id": id, "title": sp.Title, "kind": "file", "url": sp.URL, "bytes": 0, "thumb": false, "archived": true,
		"owner": "ana@example.com", "authors": []any{}, "created": "2026-12-01T10:00:00+0000", "updated": "2026-12-01T10:00:00+0000"}
	b, _ := json.Marshal(m)
	os.MkdirAll(filepath.Join(root, "dumps-meta"), 0o755)
	if err := os.WriteFile(filepath.Join(root, "dumps-meta", id+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func dumpHTML(t *testing.T, root, id, name string) string {
	t.Helper()
	return guestPage(t, root, id, name)
}

func TestApplyThumbAddsAndReplacesSharingTags(t *testing.T) {
	body := `<!doctype html><html><head><title>Página</title>` + authorHead + `</head><body><pre>&lt;meta property="og:image"&gt;</pre></body></html>`
	for name, guest := range map[string]bool{"owner": false, "guest": true} {
		t.Run(name, func(t *testing.T) {
			_, root := newMCP(t)
			legacyDump(t, root, "abc", guest, map[string]string{"index.html": body})
			file := "index.html"
			if guest {
				file = guestFile
			}
			before := dumpHTML(t, root, "abc", file)
			if strings.Contains(before, `property="og:image" content`) || !strings.Contains(before, `content="summary">`) {
				t.Fatalf("controle: %s", before)
			}
			beforeM := readManifest(t, root, "abc")
			if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
				t.Fatalf("%d %s", code, out)
			}
			m := readManifest(t, root, "abc")
			v1, _ := m["thumb_v"].(string)
			first := dumpHTML(t, root, "abc", file)
			image := testBase + "/_/thumbs/abc.jpg?v=" + v1
			for _, want := range []string{
				`<meta property="og:image" content="` + image + `"><meta property="og:image:width" content="640"><meta property="og:image:height" content="400"><meta property="og:image:alt" content="`,
				`<meta name="twitter:card" content="summary_large_image">`,
				authorHead,
				`<pre>&lt;meta property="og:image"&gt;</pre>`,
			} {
				if !strings.Contains(first, want) {
					t.Errorf("faltou %s em %s", want, first)
				}
			}
			if strings.Contains(first, `content="summary">`) || strings.Count(first, `property="og:image" content`) != 1 || strings.Count(first, "twitter:card") != 1 {
				t.Errorf("tags duplicadas: %s", first)
			}
			for _, k := range []string{"owner", "authors", "created", "updated", "archived", "title", "url"} {
				if !reflect.DeepEqual(beforeM[k], m[k]) {
					t.Errorf("%s mudou: %v %v", k, beforeM[k], m[k])
				}
			}
			tree := readTree(t, root)
			if code, _ := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 || !reflect.DeepEqual(tree, readTree(t, root)) {
				t.Error("repetir a mesma capa mudou a árvore")
			}
			if code, _ := applyThumb(t, root, "abc", testJPEG(t, 800, 500, 200)); code != 0 {
				t.Fatal("troca falhou")
			}
			second := dumpHTML(t, root, "abc", file)
			v2, _ := readManifest(t, root, "abc")["thumb_v"].(string)
			if v1 == v2 || strings.Contains(second, v1) || !strings.Contains(second, "abc.jpg?v="+v2) || strings.Count(second, `property="og:image" content`) != 1 {
				t.Errorf("troca: %s", second)
			}
			if guest && !strings.Contains(second, `og:image:width" content="800"`) {
				t.Error("largura do convidado desatualizada")
			}
			anon := &server{root: root, baseURL: testBase}
			if !guest {
				page := crawl(t, anon, "/abc/")
				if page.Code != 200 || !strings.Contains(page.Body.String(), "abc.jpg?v="+v2) {
					t.Fatalf("%d %s", page.Code, page.Body.String())
				}
			}
			img := crawl(t, anon, "/_/thumbs/abc.jpg?v="+v2)
			got, _ := io.ReadAll(img.Body)
			if img.Code != 200 || img.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(got, storedThumb(t, root, "abc")) {
				t.Fatalf("%d %s", img.Code, img.Header().Get("Content-Type"))
			}
		})
	}
}

func TestApplyThumbKeepsAuthorImage(t *testing.T) {
	body := `<!doctype html><html><head><meta property="og:image" content="https://example.com/autoral.png"><title>x</title></head><body></body></html>`
	for name, guest := range map[string]bool{"owner": false, "guest": true} {
		_, root := newMCP(t)
		legacyDump(t, root, "abc", guest, map[string]string{"index.html": body})
		file := "index.html"
		if guest {
			file = guestFile
		}
		before := dumpHTML(t, root, "abc", file)
		if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
			t.Fatalf("%d %s", code, out)
		}
		if after := dumpHTML(t, root, "abc", file); after != before {
			t.Errorf("%s: a tag autoral não mandou: %s", name, after)
		}
	}
}

func TestApplyThumbCoversEveryPageAndSurvivesUnprepare(t *testing.T) {
	_, root := newMCP(t)
	raw := map[string]string{
		"index.html":     `<!doctype html><html><head><title>Início</title></head><body>a</body></html>`,
		"sub/outra.html": `<!doctype html><html><head><title>Outra</title></head><body>b</body></html>`,
		"solto.html":     `<p>sem head</p>`,
	}
	legacyDump(t, root, "abc", false, raw)
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	for name := range raw {
		if page := dumpHTML(t, root, "abc", name); !strings.Contains(page, "/_/thumbs/abc.jpg?v=") {
			t.Errorf("%s sem capa: %s", name, page)
		}
	}
	dir := filepath.Join(root, "dumps", "abc")
	if err := unprepareDir(dir, testBase+"/abc/"); err != nil {
		t.Fatal(err)
	}
	for name, want := range raw {
		if got := dumpHTML(t, root, "abc", name); got != want {
			t.Errorf("%s: unprepare não desfez: %s", name, got)
		}
	}
}

func TestApplyThumbRestoresPagesWhenRenderFails(t *testing.T) {
	_, root := newMCP(t)
	legacyDump(t, root, "abc", false, map[string]string{"index.html": `<head></head>`, "b.html": `<head></head>`})
	os.WriteFile(sitePath(root), []byte("{"), 0o644)
	before := readTree(t, root)
	if code, _ := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 4 {
		t.Fatalf("%d", code)
	}
	after := readTree(t, root)
	delete(after, "dumps-meta/.render.lock")
	delete(after, "dumps/_/thumbs/")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("a falha deixou resto:\n%v\n%v", before, after)
	}
}

func TestHTTPSPublishOfOwnerGetsCoverThatARealOneReplaces(t *testing.T) {
	s, root := newPubServer(t)
	w := publishOnce(t, s, basicFields("fixed1"), basicBundle(t), nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	auto := storedThumb(t, root, "fixed1")
	if m := readManifest(t, root, "fixed1"); m["thumb"] != true || m["thumb_auto"] != true {
		t.Fatalf("%v", m)
	}
	for _, name := range []string{"index.html", "sub/page.html"} {
		if page := dumpHTML(t, root, "fixed1", name); !strings.Contains(page, "/_/thumbs/fixed1.jpg?v=") {
			t.Errorf("%s: %s", name, page)
		}
	}
	real := testJPEG(t, 640, 400, 10)
	if w := publishOnce(t, s, basicFields("fixed1"), basicBundle(t), real); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if m := readManifest(t, root, "fixed1"); m["thumb_auto"] != nil || bytes.Equal(auto, storedThumb(t, root, "fixed1")) {
		t.Fatalf("a capa real não substituiu a gerada: %v", m)
	}
}

func TestApplyThumbWithPartialAuthorTags(t *testing.T) {
	_, root := newMCP(t)
	raw := map[string]string{"index.html": `<!doctype html><html><head><meta property="og:url" content="https://example.com/a"><meta property="og:type" content="article"><title>x</title></head><body></body></html>`}
	legacyDump(t, root, "abc", false, raw)
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	page := dumpHTML(t, root, "abc", "index.html")
	if !strings.Contains(page, "/_/thumbs/abc.jpg?v=") || !strings.Contains(page, `content="summary_large_image"`) || strings.Count(page, "twitter:card") != 1 {
		t.Fatalf("%s", page)
	}
	if err := unprepareDir(filepath.Join(root, "dumps", "abc"), testBase+"/abc/"); err != nil {
		t.Fatal(err)
	}
	if got := dumpHTML(t, root, "abc", "index.html"); got != raw["index.html"] {
		t.Errorf("unprepare deixou resto: %s", got)
	}
}

func TestApplyThumbKeepsAuthorCardNextToGeneratedTags(t *testing.T) {
	card := `<meta name="twitter:card" content="summary"><meta name="twitter:title" content="Do autor"><meta name="twitter:description" content="Também do autor">`
	_, root := newMCP(t)
	legacyDump(t, root, "abc", false, map[string]string{"index.html": `<head>` + card + `</head>`})
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	page := dumpHTML(t, root, "abc", "index.html")
	if !strings.Contains(page, card) || strings.Contains(page, "summary_large_image") || !strings.Contains(page, "/_/thumbs/abc.jpg?v=") {
		t.Fatalf("%s", page)
	}
}

func TestApplyThumbRestoresEarlierPagesWhenALaterOneFails(t *testing.T) {
	_, root := newMCP(t)
	legacyDump(t, root, "abc", false, map[string]string{"index.html": `<head></head>`, "sub/b.html": `<head></head>`})
	before := dumpHTML(t, root, "abc", "index.html")
	sub := filepath.Join(root, "dumps", "abc", "sub")
	os.Chmod(sub, 0o555)
	defer os.Chmod(sub, 0o755)
	if code, _ := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 4 {
		t.Fatalf("%d", code)
	}
	if dumpHTML(t, root, "abc", "index.html") != before || exists(thumbPath(root, "abc")) || readManifest(t, root, "abc")["thumb"] != false {
		t.Fatal("a falha na segunda página deixou resto")
	}
}

func TestShareTagsForEveryPartialAuthorHead(t *testing.T) {
	tags := []string{
		`<meta property="og:url" content="https://example.com/a">`,
		`<meta property="og:site_name" content="Do Autor">`,
		`<meta property="og:type" content="article">`,
		`<meta property="og:locale" content="en_US">`,
	}
	for set := range 1 << len(tags) {
		head := ""
		for i, tag := range tags {
			if set&(1<<i) != 0 {
				head += tag
			}
		}
		body := `<!doctype html><html><head>` + head + `<title>x</title></head><body></body></html>`
		for _, via := range []string{"apply", "publish"} {
			var root, id string
			if via == "apply" {
				_, root = newMCP(t)
				id = "abc"
				legacyDump(t, root, id, false, map[string]string{"index.html": body})
				if code, out := applyThumb(t, root, id, testJPEG(t, 640, 400, 10)); code != 0 {
					t.Fatalf("%d %s", code, out)
				}
			} else {
				var s *server
				s, root = newPubServer(t)
				id = "fixed1"
				if w := publishOnce(t, s, basicFields(id), guestBundle(t, body), nil); w.Code != 200 {
					t.Fatalf("%d %s", w.Code, w.Body.String())
				}
			}
			page := dumpHTML(t, root, id, "index.html")
			if strings.Count(page, `property="og:image" content`) != 1 || strings.Count(page, "twitter:card") != 1 || !strings.Contains(page, `content="summary_large_image"`) {
				t.Errorf("%04b %s: %s", set, via, page)
				continue
			}
			if err := unprepareDir(filepath.Join(root, "dumps", id), testBase+"/"+id+"/"); err != nil {
				t.Fatal(err)
			}
			if got := dumpHTML(t, root, id, "index.html"); got != body {
				t.Errorf("%04b %s: unprepare: %s", set, via, got)
			}
		}
	}
}

func TestRepublishNeverRedrawsARealCoverMarkedAsGeneric(t *testing.T) {
	s, root := newPubServer(t)
	if w := publishOnce(t, s, basicFields("fixed1"), basicBundle(t), nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	real := testJPEG(t, 640, 400, 10)
	os.WriteFile(thumbPath(root, "fixed1"), real, 0o644)
	m := readManifest(t, root, "fixed1")
	m["thumb_v"] = "abc123abc123"
	b, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(root, "dumps-meta", "fixed1.json"), b, 0o644)
	if w := publishOnce(t, s, basicFields("fixed1"), basicBundle(t), nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if got := readManifest(t, root, "fixed1"); got["thumb_auto"] != nil || !bytes.Equal(real, storedThumb(t, root, "fixed1")) {
		t.Fatalf("a capa real virou genérica: %v", got)
	}
}

func TestApplyThumbUpgradesGeneratedCardWhenOnlyTwitterTextIsAuthored(t *testing.T) {
	_, root := newMCP(t)
	legacyDump(t, root, "abc", false, map[string]string{"index.html": `<head>
<meta name="twitter:title" content="Do autor">
<meta name="twitter:description" content="Também do autor"></head>`})
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	if page := dumpHTML(t, root, "abc", "index.html"); !strings.Contains(page, `content="summary_large_image"`) || strings.Count(page, "twitter:card") != 1 {
		t.Fatalf("%s", page)
	}
}

func TestApplyThumbKeepsAuthorCardWhenOnlyOGTitleIsAuthoredLater(t *testing.T) {
	card := `<meta name="twitter:card" content="summary"><meta name="twitter:title" content="Do autor"><meta name="twitter:description" content="Também do autor">`
	_, root := newMCP(t)
	legacyDump(t, root, "abc", false, map[string]string{"index.html": `<head>` + card + ` <meta property="og:title" content="Outro"></head>`})
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	if page := dumpHTML(t, root, "abc", "index.html"); !strings.Contains(page, card) || strings.Contains(page, "summary_large_image") {
		t.Fatalf("%s", page)
	}
}

func TestUnprepareKeepsAuthorTags(t *testing.T) {
	page := testBase + "/abc/"
	image := `<meta property="og:image" content="` + testBase + `/_/thumbs/abc.jpg?v=1">`
	author := `<meta name="twitter:card" content="summary"><meta name="twitter:title" content="Do autor">`
	other := `<meta property="og:image" content="` + testBase + `/_/thumbs/outro.jpg?v=1">`
	for name, tc := range map[string][2]string{
		"twitter colado depois da imagem": {`<head>` + image + author + `</head>`, `<head>` + author + `</head>`},
		"miniatura de outro dump":         {`<head>` + other + `</head>`, `<head>` + other + `</head>`},
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "index.html"), []byte(tc[0]), 0o644)
		if err := unprepareDir(dir, page); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(got) != tc[1] {
			t.Errorf("%s: %s", name, got)
		}
	}
}
