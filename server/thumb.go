package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxMCPThumb    = 512 << 10
	minThumbWidth  = 320
	minThumbHeight = 200
	maxThumbWidth  = 1920
	maxThumbHeight = 1200
	maxThumbScans  = 32
	thumbQuality   = 85
	thumbMetaName  = "dumps-thumbnail"
	thumbDataURI   = "data:image/jpeg;base64,"
)

func cleanThumb(raw []byte) ([]byte, error) {
	bad := func(msg string) ([]byte, error) { return nil, apiError{http.StatusBadRequest, "thumbnail: " + msg} }
	if !bytes.HasPrefix(raw, []byte{0xff, 0xd8, 0xff}) {
		return bad("a imagem precisa ser JPEG")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return bad("JPEG inválido ou corrompido")
	}
	if cfg.Width < minThumbWidth || cfg.Height < minThumbHeight || cfg.Width > maxThumbWidth || cfg.Height > maxThumbHeight {
		return bad(fmt.Sprintf("use de %dx%d a %dx%d pixels; esta tem %dx%d", minThumbWidth, minThumbHeight, maxThumbWidth, maxThumbHeight, cfg.Width, cfg.Height))
	}
	if d := 10*cfg.Width - 16*cfg.Height; max(d, -d)*50 > 10*cfg.Width {
		return bad(fmt.Sprintf("a proporção precisa ser 16:10, como 640x400; esta tem %dx%d", cfg.Width, cfg.Height))
	}
	if bytes.Count(raw, []byte{0xff, 0xda}) > maxThumbScans {
		return bad("JPEG progressivo com passagens demais")
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return bad("JPEG inválido ou corrompido")
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: thumbQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func decodeThumb(text string) ([]byte, error) {
	text = strings.TrimPrefix(strings.TrimSpace(text), thumbDataURI)
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(raw) == 0 {
		return nil, apiError{http.StatusBadRequest, "thumbnail: envie o JPEG em base64 padrão"}
	}
	if len(raw) > maxMCPThumb {
		return nil, apiError{http.StatusRequestEntityTooLarge, fmt.Sprintf("thumbnail: imagem grande demais (máximo %d bytes)", maxMCPThumb)}
	}
	return cleanThumb(raw)
}

func declaredThumb(html []byte) (string, bool, error) {
	if !bytes.Contains(bytes.ToLower(html), []byte(thumbMetaName)) {
		return "", false, nil
	}
	view := mask(html)
	end := len(view)
	if loc := headEndRe.FindIndex(view); loc != nil {
		end = loc[0]
	}
	for _, d := range metas(html, view, end) {
		if strings.ToLower(d["name"]) != thumbMetaName {
			continue
		}
		v := strings.TrimSpace(d["content"])
		if !strings.HasPrefix(v, thumbDataURI) {
			return "", false, apiError{http.StatusBadRequest, "thumbnail: a meta " + thumbMetaName + " aceita só " + thumbDataURI + "...; o servidor não busca endereços"}
		}
		return v, true, nil
	}
	return "", false, nil
}

func thumbPath(root, id string) string {
	return filepath.Join(root, "dumps", "_", "thumbs", id+".jpg")
}

func thumbStored(root, id string, m manifest) bool {
	if on, _ := m["thumb"].(bool); !on {
		return false
	}
	st, err := os.Lstat(thumbPath(root, id))
	return err == nil && st.Mode().IsRegular()
}

func thumbSize(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func (s *server) setThumb(id string, img []byte) error {
	unlock, err := lockRoot(s.root)
	if err != nil {
		return err
	}
	defer unlock()
	if !exists(filepath.Join(s.root, "dumps-meta", id+".json")) {
		return apiError{http.StatusNotFound, "dump não existe: " + id}
	}
	m, err := readManifestStrict(s.root, id)
	if err != nil {
		return err
	}
	path := thumbPath(s.root, id)
	old, err := os.ReadFile(path)
	had := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeAtomic(path, img); err != nil {
		return err
	}
	restoreImage := func() error {
		if had {
			return writeAtomic(path, old)
		}
		return os.Remove(path)
	}
	sum := sha256.Sum256(img)
	ver := hex.EncodeToString(sum[:6])
	base := strings.TrimRight(s.baseURL, "/")
	title, _ := m["title"].(string)
	w, h := thumbSize(path)
	dir := filepath.Join(s.root, "dumps", id)
	pages, err := retagDump(dir, shareImage{
		pageURL:  base + "/" + id + "/",
		imageURL: base + "/_/thumbs/" + id + ".jpg?v=" + ver,
		path:     "/_/thumbs/" + id + ".jpg",
		title:    title,
		width:    w,
		height:   h,
	})
	if err == nil {
		var total int64
		if len(pages) > 0 {
			total, err = totalBytes(dir)
		}
		if err == nil {
			err = s.setFieldLocked(id, func(m manifest) {
				m["thumb"] = true
				m["thumb_v"] = ver
				delete(m, "thumb_auto")
				if len(pages) > 0 {
					m["bytes"] = total
				}
			})
		}
	}
	if err == nil {
		return nil
	}
	if uerr := errors.Join(restorePages(pages), restoreImage()); uerr != nil {
		return fmt.Errorf("%w; e o estado anterior não voltou: %v", err, uerr)
	}
	return err
}
