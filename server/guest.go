package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	guestFile       = "dumps-guest.txt"
	maxGuestHTML    = 16 << 20
	maxGuestAuthors = 64 << 10
)

//go:embed guest.js
var guestJS string

func loadGuestAuthors(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxGuestAuthors+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxGuestAuthors {
		return nil, errors.New("arquivo grande demais")
	}
	var entries map[string]string
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New(`use um objeto JSON {"identidade": "Nome"}`)
	}
	if len(entries) == 0 {
		return nil, errors.New("nenhuma identidade no arquivo")
	}
	out := map[string]string{}
	for id, name := range entries {
		key := normalizeOwner(id)
		clean, ok := plainText(name, maxAuthorName)
		if !validPublisher(key) || !ok || strings.Contains(clean, "@") {
			return nil, errors.New("identidade vazia, nome inválido ou nome com @")
		}
		if _, dup := out[key]; dup {
			return nil, errors.New("identidade repetida")
		}
		out[key] = clean
	}
	return out, nil
}

func checkGuestBundle(dir string) error {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir && path != filepath.Join(dir, "index.html") {
			return badBundle("publicação de convidado aceita só um index.html; embuta CSS e imagens no próprio HTML")
		}
		return nil
	})
	if err != nil {
		return err
	}
	st, err := os.Stat(filepath.Join(dir, "index.html"))
	if err != nil {
		return err
	}
	if st.Size() > maxGuestHTML {
		return apiError{http.StatusRequestEntityTooLarge, fmt.Sprintf("HTML de convidado grande demais (máximo %d bytes)", maxGuestHTML)}
	}
	data, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return badBundle("publicação de convidado exige HTML em UTF-8")
	}
	return nil
}

func writeGuestPage(dir string, sp prepareSpec) error {
	src := filepath.Join(dir, "index.html")
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	chrome, err := json.Marshal(map[string]string{"title": sp.Title, "url": sp.URL, "authors": sp.Authors})
	if err != nil {
		return err
	}
	host := hostOf(sp.URL)
	desc := "Publicado por " + sp.OGAuthor + " em " + host
	var out bytes.Buffer
	meta := func(kind, key, val string) {
		out.WriteString(`<meta ` + kind + `="` + key + `" content="` + pyEsc(val) + `">`)
	}
	out.WriteString(`<!doctype html><meta charset="utf-8"><script data-dumps-runtime>` + strings.Replace(strings.TrimSpace(guestJS), "__DUMPS_CHROME__", string(chrome), 1) + `</script>`)
	out.WriteString(`<script src="/_/dumps-bar.js?v=` + sp.Version + `" defer></script>`)
	meta("property", "og:type", "website")
	meta("property", "og:site_name", host)
	meta("property", "og:title", sp.Title)
	meta("property", "og:description", desc)
	meta("property", "og:url", sp.URL)
	card := "summary"
	if sp.OGImage != "" {
		card = "summary_large_image"
		meta("property", "og:image", sp.OGImage)
		if sp.OGWidth > 0 && sp.OGHeight > 0 {
			meta("property", "og:image:width", strconv.Itoa(sp.OGWidth))
			meta("property", "og:image:height", strconv.Itoa(sp.OGHeight))
		}
		meta("property", "og:image:alt", sp.Title)
	}
	meta("name", "twitter:card", card)
	out.Write(bytes.TrimPrefix(data, bomUTF8))
	dst := filepath.Join(dir, guestFile)
	if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}
