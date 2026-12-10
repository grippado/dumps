package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func injectAll(t *testing.T, dir string, sp prepareSpec) {
	t.Helper()
	if err := prepare(dir, "", sp); err != nil {
		t.Fatal(err)
	}
}

func TestUnprepareRoundTripGoldens(t *testing.T) {
	cases, _ := filepath.Glob("testdata/inject/*/params.json")
	if len(cases) == 0 {
		t.Fatal("sem casos")
	}
	for _, pf := range cases {
		dir := filepath.Dir(pf)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			raw, _ := os.ReadFile(pf)
			var gp goldenParams
			if err := json.Unmarshal(raw, &gp); err != nil {
				t.Fatal(err)
			}
			sp := prepareSpec{Title: gp.Title, URL: gp.URL, Version: gp.Version, Authors: gp.Authors,
				Bar: gp.Bar == "true", Footer: gp.Footer == "true", OGImage: gp.Image, OGAuthor: gp.Names}
			work := t.TempDir()
			copyTree(t, filepath.Join(dir, "in"), work)
			injectAll(t, work, sp)
			injected := false
			filepath.WalkDir(work, func(p string, d fs.DirEntry, err error) error {
				if !d.IsDir() {
					g, _ := os.ReadFile(p)
					injected = injected || bytes.Contains(g, []byte("og:url"))
				}
				return nil
			})
			if !injected {
				t.Fatal("o caso não injetou nada; o round trip não prova nada")
			}
			if err := unprepareDir(work, gp.URL); err != nil {
				t.Fatal(err)
			}
			filepath.WalkDir(filepath.Join(dir, "in"), func(p string, d fs.DirEntry, err error) error {
				if d.IsDir() {
					return nil
				}
				rel, _ := filepath.Rel(filepath.Join(dir, "in"), p)
				want, _ := os.ReadFile(p)
				got, err := os.ReadFile(filepath.Join(work, rel))
				if err != nil {
					t.Errorf("%s: %v", rel, err)
				} else if !bytes.Equal(want, got) {
					t.Errorf("%s não voltou ao original\nquer: %q\ntem:  %q", rel, want, got)
				}
				return nil
			})
		})
	}
}

func TestUnprepareRoundTripShapes(t *testing.T) {
	url := "https://dumps.example.com/x/"
	sp := prepareSpec{Title: "T & <x>", URL: url, Version: "abc", Authors: `[{"name":"A"}]`, Bar: true, Footer: true, OGImage: "https://dumps.example.com/_/thumbs/x.jpg?v=1", OGAuthor: "A"}
	docs := map[string]string{
		"completo":        "<!doctype html><html><head><title>x</title></head><body><p>oi</p></body></html>",
		"sem head":        "<html><body>y</body></html>",
		"fragmento":       "<p>só um parágrafo</p>",
		"bom":             "\xef\xbb\xbf<p>bom</p>",
		"script body":     "<html><head></head><body><script>var s = '<body>';</script>fim</body></html>",
		"og próprio":      `<html><head><meta property="og:title" content="meu"><meta name="description" content="d"></head><body>z</body></html>`,
		"og em comment":   "<html><head><!-- <head> --><title>c</title></head><body>w</body></html>",
		"og:url do autor": `<html><head><meta property="og:url" content="https://autor.example/canonico"><title>u</title></head><body>q</body></html>`,
		"minificado com meta do autor depois do run": `<html><head><meta property="og:image" content="https://autor.example/i.png"><meta name="twitter:title" content="Titulo do autor"><meta name="twitter:description" content="Descricao do autor"><meta property="og:image:alt" content="alt do autor"><title>m</title></head><body>m</body></html>`,
		"twitter:description do autor colado":        `<html><head><meta name="twitter:description" content="so do autor"><meta name="description" content="d"></head><body>t</body></html>`,
	}
	for name, doc := range docs {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "index.html")
			os.WriteFile(p, []byte(doc), 0o644)
			injectAll(t, dir, sp)
			mid, _ := os.ReadFile(p)
			if bytes.Equal(mid, []byte(doc)) {
				t.Fatal("prepare não alterou o documento")
			}
			if err := unprepareDir(dir, url); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(p)
			if string(got) != doc {
				t.Fatalf("não voltou ao original\nquer: %q\ntem:  %q", doc, got)
			}
		})
	}
}

func TestUnprepareRefusesBadURLAndSymlinkDir(t *testing.T) {
	dir := t.TempDir()
	for _, u := range []string{"", "ftp://x.example.com/a/", "https://x.example.com/a", "https://x.example.com/a/?q=1", "x/a/"} {
		if unprepareCmd([]string{"--dir", dir, "--url", u}) != 1 {
			t.Fatalf("url %q deveria ser recusada", u)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if unprepareCmd([]string{"--dir", link, "--url", "https://x.example.com/a/"}) != 1 {
		t.Fatal("--dir symlink deveria ser recusado")
	}
	if unprepareCmd([]string{"--dir", dir, "--url", "https://x.example.com/a/"}) != 0 {
		t.Fatal("pasta e url válidas deveriam passar")
	}
}

func TestUnprepareKeepsForeignChrome(t *testing.T) {
	url := "https://dumps.example.com/x/"
	other := "https://other.example.com/y/"
	sp := prepareSpec{Title: "T", URL: other, Version: "abc", Authors: "[]", Bar: true, Footer: true, OGImage: "", OGAuthor: ""}
	dir := t.TempDir()
	p := filepath.Join(dir, "index.html")
	os.WriteFile(p, []byte("<html><head></head><body>z</body></html>"), 0o644)
	injectAll(t, dir, sp)
	before, _ := os.ReadFile(p)
	if err := unprepareDir(dir, url); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Fatalf("mexeu em chrome de outra URL:\n%s", after)
	}
	if !strings.Contains(string(after), "<dumps-bar") {
		t.Fatal("o fixture não tinha barra")
	}
}

func TestUnprepareSkipsUTF16(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "index.html")
	raw := []byte("\xff\xfe<\x00p\x00>\x00")
	os.WriteFile(p, raw, 0o644)
	if err := unprepareDir(dir, "https://dumps.example.com/x/"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, raw) {
		t.Fatalf("alterou UTF-16: %q", got)
	}
}

func TestUnprepareCmdUsage(t *testing.T) {
	if unprepareCmd(nil) != 1 || unprepareCmd([]string{"--dir", t.TempDir()}) != 1 {
		t.Fatal("faltando flags deveria sair 1")
	}
	if unprepareCmd([]string{"--dir", filepath.Join(t.TempDir(), "nao"), "--url", "https://x.example.com/a/"}) != 1 {
		t.Fatal("pasta inexistente deveria sair 1")
	}
}
