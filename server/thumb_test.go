package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testJPEG(t *testing.T, w, h int, tone uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), tone, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegB64(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }

func storedThumb(t *testing.T, root, id string) []byte {
	t.Helper()
	b, err := os.ReadFile(thumbPath(root, id))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func withSize(raw []byte, w, h uint16) []byte {
	out := bytes.Clone(raw)
	i := bytes.Index(out, []byte{0xff, 0xc0})
	binary.BigEndian.PutUint16(out[i+5:], h)
	binary.BigEndian.PutUint16(out[i+7:], w)
	return out
}

func TestMCPPublishesThumbnail(t *testing.T) {
	raw := testJPEG(t, 640, 400, 10)
	trailer := append(bytes.Clone(raw), []byte("<script>alert(1)</script>")...)
	meta := func(v string) string {
		return `<html><head><meta name="dumps-thumbnail" content="` + v + `"></head><body>oi</body></html>`
	}
	for name, args := range map[string]map[string]any{
		"argumento":           {"html": "<p>oi</p>", "thumbnail_jpeg_base64": jpegB64(raw)},
		"argumento data uri":  {"html": "<p>oi</p>", "thumbnail_jpeg_base64": thumbDataURI + jpegB64(raw)},
		"meta":                {"html": meta(thumbDataURI + jpegB64(raw))},
		"argumento vence":     {"html": meta("https://evil.example/x.jpg"), "thumbnail_jpeg_base64": jpegB64(raw)},
		"conteúdo depois EOI": {"html": "<p>oi</p>", "thumbnail_jpeg_base64": jpegB64(trailer)},
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newMCP(t)
			args["title"], args["id"] = `Capa "boa"`, "abc"
			mcpPublished(t, s, args)
			got := storedThumb(t, root, "abc")
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(got))
			if err != nil || cfg.Width != 640 || cfg.Height != 400 || bytes.Contains(got, []byte("<script>")) {
				t.Fatalf("%v %+v", err, cfg)
			}
			if m := readManifest(t, root, "abc"); m["thumb"] != true || m["archived"] != true || m["owner"] != "ana@example.com" {
				t.Fatalf("%v", m)
			}
			page := guestPage(t, root, "abc", guestFile)
			for _, want := range []string{
				`<meta property="og:image" content="` + testBase + `/_/thumbs/abc.jpg?v=20261209100000">`,
				`<meta property="og:image:width" content="640"><meta property="og:image:height" content="400">`,
				`<meta property="og:image:alt" content="Capa &quot;boa&quot;">`,
				`<meta name="twitter:card" content="summary_large_image">`,
			} {
				if !strings.Contains(page, want) {
					t.Errorf("faltou %s", want)
				}
			}
			if !strings.HasSuffix(page, args["html"].(string)) {
				t.Error("o HTML do autor mudou")
			}
			if err := s.setField("abc", func(m manifest) { m["archived"] = false }); err != nil {
				t.Fatal(err)
			}
			if home, _ := os.ReadFile(filepath.Join(root, "dumps", "index.html")); !strings.Contains(string(home), `<img src="/_/thumbs/abc.jpg?v=`) {
				t.Error("home sem a miniatura")
			}
		})
	}
}

func TestMCPWithoutThumbnailGetsAGeneratedCover(t *testing.T) {
	s, root := newMCP(t)
	for _, empty := range []string{"", " \n"} {
		id := mcpPublished(t, s, map[string]any{"title": "vazio", "html": "<p>oi</p>", "thumbnail_jpeg_base64": empty})
		if m := readManifest(t, root, id); m["thumb"] != true || m["thumb_auto"] != true {
			t.Errorf("%q: %v", empty, m)
		}
	}
	for name, html := range map[string]string{
		"simples":        "<p>oi</p>",
		"nome no texto":  "<p>dumps-thumbnail</p>",
		"meta comentada": `<head><!-- <meta name="dumps-thumbnail" content="x"> --></head>`,
		"meta no corpo":  `<head></head><body><meta name="dumps-thumbnail" content="x"></body>`,
		"meta no script": `<head><script>'<meta name="dumps-thumbnail" content="x">'</script></head>`,
	} {
		id := mcpPublished(t, s, map[string]any{"title": name, "html": html})
		want, err := coverJPEG(id)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(want))
		if err != nil || cfg.Width != 640 || cfg.Height != 400 || len(want) > 40<<10 {
			t.Fatalf("%v %+v %d", err, cfg, len(want))
		}
		if m := readManifest(t, root, id); m["thumb_auto"] != true || !bytes.Equal(want, storedThumb(t, root, id)) {
			t.Errorf("%s: %v", name, m)
		}
		if page := guestPage(t, root, id, guestFile); !strings.Contains(page, `<meta property="og:image" content="`+testBase+`/_/thumbs/`+id+`.jpg?v=`) ||
			!strings.Contains(page, `<meta name="twitter:card" content="summary_large_image">`) || !strings.HasSuffix(page, html) {
			t.Errorf("%s: %s", name, page)
		}
	}
	own := `<head><meta property="og:image" content="https://example.com/x.jpg"></head>`
	id := mcpPublished(t, s, map[string]any{"title": "autoral", "html": own})
	if m := readManifest(t, root, id); m["thumb"] != false || exists(thumbPath(root, id)) || strings.Contains(guestPage(t, root, id, guestFile), "/_/thumbs/") {
		t.Errorf("capa gerada passou por cima da autoral: %v", m)
	}
	mcpPublished(t, s, map[string]any{"title": "autoral", "html": "<p>sem</p>", "id": "virou"})
	mcpPublished(t, s, map[string]any{"title": "autoral", "html": own, "id": "virou"})
	if m := readManifest(t, root, "virou"); m["thumb"] != false || m["thumb_auto"] != nil || strings.Contains(guestPage(t, root, "virou", guestFile), "/_/thumbs/") {
		t.Errorf("capa gerada sobreviveu à autoral: %v", m)
	}
}

func TestInvalidThumbnailChangesNothing(t *testing.T) {
	good := testJPEG(t, 640, 400, 10)
	var scans bytes.Buffer
	scans.Write(good[:len(good)-2])
	for range maxThumbScans + 1 {
		scans.Write([]byte{0xff, 0xda})
	}
	cases := map[string][2]string{
		"não é base64":       {"não é base64!", "base64 padrão"},
		"png":                {jpegB64([]byte("\x89PNG\r\n\x1a\n0000")), "precisa ser JPEG"},
		"só a assinatura":    {jpegB64([]byte{0xff, 0xd8, 0xff, 0xe0}), "corrompido"},
		"truncada":           {jpegB64(good[:len(good)/2]), "corrompido"},
		"dimensão declarada": {jpegB64(withSize(good, 65535, 65535)), "65535x65535"},
		"larga demais":       {jpegB64(testJPEG(t, 2000, 1250, 1)), "2000x1250"},
		"pequena demais":     {jpegB64(testJPEG(t, 160, 100, 1)), "160x100"},
		"quadrada":           {jpegB64(testJPEG(t, 640, 640, 1)), "16:10"},
		"16:9":               {jpegB64(testJPEG(t, 640, 360, 1)), "16:10"},
		"passagens demais":   {jpegB64(scans.Bytes()), "passagens demais"},
		"bytes demais":       {jpegB64(append(bytes.Clone(good), make([]byte, maxMCPThumb)...)), "grande demais"},
		"endereço externo":   {"https://evil.example/x.jpg", ""},
		"data uri de outro":  {"data:image/png;base64," + jpegB64(good), ""},
	}
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "antes", "html": "<p>antes</p>", "id": "abc", "thumbnail_jpeg_base64": jpegB64(good)})
	before := readTree(t, root)
	for name, tc := range cases {
		v := tc[0]
		if tc[1] != "" {
			v = thumbDataURI + v
		}
		for via, args := range map[string]map[string]any{
			"argumento": {"title": "x", "html": "<p>x</p>", "id": "abc", "thumbnail_jpeg_base64": tc[0]},
			"meta":      {"title": "x", "html": `<head><meta name="dumps-thumbnail" content="` + v + `"></head>`, "id": "abc"},
		} {
			want := tc[1]
			if via == "meta" && !strings.HasPrefix(v, thumbDataURI) {
				want = "não busca endereços"
			}
			out := mcpRead(t, mcpDo(s, toolCall(args), nil))
			if !out.Result.IsError || !strings.HasPrefix(out.Result.Content[0].Text, "thumbnail: ") || !strings.Contains(out.Result.Content[0].Text, want) {
				t.Errorf("%s por %s: %+v", name, via, out.Result)
			}
			if !reflect.DeepEqual(before, readTree(t, root)) {
				t.Fatalf("%s por %s alterou a árvore", name, via)
			}
		}
	}
	if out := mcpRead(t, mcpDo(s, toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "thumbnail_jpeg_base64": 1}), nil)); !out.Result.IsError {
		t.Error("número aceito")
	}
}

func TestRepublishWithoutThumbnailKeepsIt(t *testing.T) {
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "um", "html": "<p>um</p>", "id": "abc", "thumbnail_jpeg_base64": jpegB64(testJPEG(t, 800, 500, 10))})
	first := storedThumb(t, root, "abc")
	s.now = func() time.Time { return fixedNow.Add(time.Hour) }
	check := func(via, stamp string) {
		t.Helper()
		if m := readManifest(t, root, "abc"); m["thumb"] != true || !bytes.Equal(first, storedThumb(t, root, "abc")) {
			t.Fatalf("%s apagou a miniatura: %v", via, m["thumb"])
		}
		if page := guestPage(t, root, "abc", guestFile); !strings.Contains(page, "/_/thumbs/abc.jpg?v="+stamp) || !strings.Contains(page, `og:image:width" content="800"`) {
			t.Fatalf("%s perdeu o og:image", via)
		}
	}
	mcpPublished(t, s, map[string]any{"title": "dois", "html": "<p>dois</p>", "id": "abc"})
	check("mcp", "20261209110000")
	if w := publishAs(t, *s, "ana@example.com", "abc", "pela api"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	check("api", "20261209110000")
	mcpPublished(t, s, map[string]any{"title": "três", "html": "<p>três</p>", "id": "abc", "thumbnail_jpeg_base64": jpegB64(testJPEG(t, 640, 400, 200))})
	if bytes.Equal(first, storedThumb(t, root, "abc")) {
		t.Fatal("a imagem nova não substituiu a anterior")
	}
	os.Remove(thumbPath(root, "abc"))
	mcpPublished(t, s, map[string]any{"title": "quatro", "html": "<p>quatro</p>", "id": "abc"})
	if m := readManifest(t, root, "abc"); m["thumb_auto"] != true || !exists(thumbPath(root, "abc")) {
		t.Fatal("o manifest promete uma miniatura que não existe")
	}
}

func TestMCPThumbnailOwnership(t *testing.T) {
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "da ana", "html": "<p>ana</p>", "id": "abc", "thumbnail_jpeg_base64": jpegB64(testJPEG(t, 640, 400, 10))})
	before := readTree(t, root)
	s.mcpAuth = fakeAuth{"bia@example.com"}
	out := mcpRead(t, mcpDo(s, toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "id": "abc", "thumbnail_jpeg_base64": jpegB64(testJPEG(t, 640, 400, 200))}), nil))
	if !out.Result.IsError || out.Result.Content[0].Text != "não encontrado" {
		t.Fatalf("%+v", out.Result)
	}
	if !reflect.DeepEqual(before, readTree(t, root)) {
		t.Fatal("outro publicador alterou a árvore")
	}
	for _, p := range []string{apiPrefix + "thumb", apiPrefix + "apply"} {
		if w := post(s, p, strings.NewReader(`{"id":"abc"}`), "application/json", testOrigin); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestMCPLargestPageWithThumbnailFits(t *testing.T) {
	s, root := newMCP(t)
	raw := testJPEG(t, 640, 400, 10)
	raw = append(raw, make([]byte, maxMCPThumb-len(raw))...)
	html := "<p>" + strings.Repeat("\"\n", (maxMCPHTML-3)/2)
	id := mcpPublished(t, s, map[string]any{"title": "x", "html": html, "thumbnail_jpeg_base64": jpegB64(raw)})
	if readManifest(t, root, id)["thumb"] != true {
		t.Fatal("sem miniatura")
	}
}

func applyThumb(t *testing.T, root, id string, img []byte) (int, string) {
	t.Helper()
	in := filepath.Join(t.TempDir(), "in")
	os.WriteFile(in, img, 0o600)
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()
	var code int
	out := captureStderr(t, func() { code = run([]string{"apply", "--base-url", testBase, "--root", root, "thumb", id}) })
	return code, out
}

func TestApplyThumbOnlyTouchesImageAndManifest(t *testing.T) {
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "Antiga", "html": "<p>oi</p>", "id": "abc"})
	if err := s.setField("abc", func(m manifest) { m["archived"] = false }); err != nil {
		t.Fatal(err)
	}
	before, beforeM := readTree(t, root), readManifest(t, root, "abc")
	home := func() string {
		b, _ := os.ReadFile(filepath.Join(root, "dumps", "index.html"))
		return string(b)
	}
	if beforeM["thumb_auto"] != true {
		t.Fatal("controle: sem capa gerada")
	}
	if code, out := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 10)); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	m := readManifest(t, root, "abc")
	v1, _ := m["thumb_v"].(string)
	if m["thumb"] != true || len(v1) != 12 || !strings.Contains(home(), "/_/thumbs/abc.jpg?v="+v1) {
		t.Fatalf("%v %s", m, home())
	}
	delete(m, "thumb_v")
	delete(beforeM, "thumb_auto")
	delete(m, "bytes")
	delete(beforeM, "bytes")
	if !reflect.DeepEqual(beforeM, m) {
		t.Fatalf("o manifest mudou além da miniatura:\n%v\n%v", beforeM, m)
	}
	after := readTree(t, root)
	for p, v := range before {
		if after[p] != v && p != "dumps-meta/abc.json" && p != "dumps/index.html" && p != "admin/index.html" && p != "dumps/_/thumbs/abc.jpg" && p != "dumps/abc/"+guestFile {
			t.Errorf("%s mudou", p)
		}
	}
	if code, _ := applyThumb(t, root, "abc", testJPEG(t, 640, 400, 200)); code != 0 || strings.Contains(home(), v1) {
		t.Fatal("trocar a imagem precisa trocar a versão do link")
	}
	stable := readTree(t, root)
	if code, _ := applyThumb(t, root, "abc", []byte("nada")); code != 1 {
		t.Errorf("imagem inválida: %d", code)
	}
	if code, _ := applyThumb(t, root, "nao-existe", testJPEG(t, 640, 400, 1)); code != exitNotFound {
		t.Errorf("dump inexistente: %d", code)
	}
	if !reflect.DeepEqual(stable, readTree(t, root)) {
		t.Error("uma recusa alterou a árvore")
	}
	mcpPublished(t, s, map[string]any{"title": "Antiga", "html": "<p>nova</p>", "id": "abc"})
	if m := readManifest(t, root, "abc"); m["thumb"] != true || m["archived"] != false {
		t.Errorf("a republicação perdeu o backfill: %v", m)
	}
}

func TestApplyThumbRollsBackWhenRenderFails(t *testing.T) {
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "a", "html": "<p>a</p>", "id": "nova"})
	mcpPublished(t, s, map[string]any{"title": "b", "html": "<p>b</p>", "id": "velha", "thumbnail_jpeg_base64": jpegB64(testJPEG(t, 640, 400, 10))})
	os.WriteFile(sitePath(root), []byte("{"), 0o644)
	before := readTree(t, root)
	for _, id := range []string{"nova", "velha"} {
		if code, _ := applyThumb(t, root, id, testJPEG(t, 640, 400, 200)); code != 4 {
			t.Errorf("%s: %d", id, code)
		}
	}
	if !reflect.DeepEqual(before, readTree(t, root)) {
		t.Fatal("a falha deixou resto")
	}
}

func TestCLIThumb(t *testing.T) {
	l := newPullLab(t)
	for _, id := range []string{"um", "dois"} {
		l.mustRun("publish", l.source(id+".html", "<title>"+id+"</title>corpo de "+id), "--id", id, "--to", "local")
	}
	if l.manifest(l.local, "um")["thumb"] != false {
		t.Fatal("controle: já tinha miniatura")
	}
	img := filepath.Join(l.home, "capa.jpg")
	os.WriteFile(img, testJPEG(t, 640, 400, 10), 0o644)

	expect(t, l.mustRun("thumb", "um", "--image", img, "--to", "local"), "miniatura aplicada: um")
	if l.manifest(l.local, "um")["thumb"] != true {
		t.Fatal("sem miniatura")
	}
	out := l.mustRun("publish", l.source("um.html", "<title>um</title>novo"), "--id", "um", "--to", "local")
	expect(t, out, "a anterior foi mantida")
	if l.manifest(l.local, "um")["thumb"] != true || !strings.Contains(l.page(l.local, "um"), l.localURL+"/_/thumbs/um.jpg?v=") {
		t.Fatal("a republicação por ssh perdeu a miniatura")
	}

	tools := filepath.Join(l.home, "tools")
	os.MkdirAll(tools, 0o755)
	seen := filepath.Join(l.home, "seen")
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "segredo local") }))
	defer canary.Close()
	os.WriteFile(filepath.Join(tools, "chrome"), []byte(`#!/bin/sh
for a; do
  case "$a" in
    --proxy-server=*) proxy="${a#*=}" ;;
    --proxy-bypass-list=*) echo "$a" >> '`+seen+`' ;;
    --screenshot=*) cp '`+img+`' "${a#--screenshot=}" ;;
    http*|file*) url="$a" ;;
  esac
done
echo "url $url" >> '`+seen+`'
curl -q -s --noproxy '' -x "$proxy" "$url" >> '`+seen+`'
for u in '`+canary.URL+`/' http://dump.invalid/nao-existe http://dump.invalid/../../dumps-meta/dois.json; do
  curl -q -s --path-as-is --noproxy '' -o /dev/null -w "$u %{http_code}\n" -x "$proxy" "$u" >> '`+seen+`'
done
`), 0o755)
	os.WriteFile(filepath.Join(tools, "sips"), []byte("#!/bin/sh\nfor a; do last=\"$a\"; done\ncp '"+img+"' \"$last\"\n"), 0o755)
	l.env = append(l.env, "PATH="+tools+":"+os.Getenv("PATH"), "DUMPS_CHROME="+filepath.Join(tools, "chrome"))

	os.Rename(filepath.Join(l.local, "dumps", "dois", "index.html"), filepath.Join(l.local, "dumps", "dois", guestFile))
	out = l.mustRun("thumb", "--missing", "--to", "local")
	expect(t, out, "miniatura aplicada: dois")
	if b, _ := os.ReadFile(seen); !strings.Contains(string(b), "corpo de dois") || strings.Contains(string(b), "corpo de um") || l.manifest(l.local, "dois")["thumb"] != true {
		t.Fatalf("%s", b)
	}
	b, _ := os.ReadFile(seen)
	expect(t, string(b), "--proxy-bypass-list=<-loopback>", "url http://dump.invalid/\n", canary.URL+"/ 403", "/nao-existe 404", "dois.json 404")
	expect(t, l.mustRun("thumb", "--missing", "--to", "local"), "nenhum dump sem miniatura")
	meta := filepath.Join(l.local, "dumps-meta", "um.json")
	mark := func(change func(map[string]any)) {
		m := l.manifest(l.local, "um")
		change(m)
		b, _ := json.Marshal(m)
		os.WriteFile(meta, b, 0o644)
	}
	mark(func(m map[string]any) { m["thumb_auto"], m["thumb_v"] = true, "abc123abc123" })
	expect(t, l.mustRun("thumb", "--missing", "--to", "local"), "nenhum dump sem miniatura")
	tools2 := filepath.Join(l.home, "nochrome")
	mark(func(m map[string]any) { m["thumb_auto"], m["thumb_v"] = true, "abc123abc123" })
	l.env = append(l.env, "DUMPS_CHROME="+tools2)
	os.WriteFile(tools2, []byte("#!/bin/sh\nexit 1\n"), 0o755)
	expect(t, l.mustRun("publish", l.source("um.html", "<title>um</title>mais um"), "--id", "um", "--to", "local"), "a anterior foi mantida")
	if m := l.manifest(l.local, "um"); m["thumb_auto"] != nil {
		t.Fatalf("a capa real voltou a ser genérica: %v", m)
	}
	l.env = append(l.env, "DUMPS_CHROME="+filepath.Join(tools, "chrome"))
	mark(func(m map[string]any) { m["thumb_auto"] = true; delete(m, "thumb_v") })
	expect(t, l.mustRun("thumb", "--missing", "--to", "local"), "miniatura aplicada: um")
	for _, args := range [][]string{{"thumb"}, {"thumb", "um", "dois", "--image", img}, {"thumb", "--missing", "um"}, {"thumb", "../x"}, {"thumb", "um", "--image", "/nao/existe.jpg"}} {
		if out, code := l.run(append(args, "--to", "local")...); code != 1 {
			t.Errorf("%v: %d %s", args, code, out)
		}
	}
	os.WriteFile(img, testJPEG(t, 640, 640, 1), 0o644)
	if out, code := l.run("thumb", "um", "--image", img, "--to", "local"); code != 1 || !strings.Contains(out, "16:10") {
		t.Errorf("proporção errada: %d %s", code, out)
	}
	if out, code := l.run("thumb", "nada", "--to", "local"); code != 1 || !strings.Contains(out, "não existe") {
		t.Errorf("id inexistente sem imagem: %d %s", code, out)
	}
	if out, code := l.run("thumb", "nada", "--image", img, "--to", "local"); code != 1 {
		t.Errorf("id inexistente: %d %s", code, out)
	}
}
