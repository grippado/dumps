package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	maxBundleDepth   = 32
	maxBundleSegment = 255
	maxBundleName    = 1024
)

type bundleLimits struct {
	maxUnpacked int64
	maxFiles    int
}

type limitedReader struct {
	r io.Reader
	n int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, apiError{http.StatusRequestEntityTooLarge, "bundle descomprimido grande demais"}
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	return n, err
}

func badBundle(format string, args ...any) error {
	return apiError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

func bundleName(raw string) (string, error) {
	if raw == "" || !utf8.ValidString(raw) {
		return "", badBundle("entrada com nome vazio ou UTF-8 inválido")
	}
	for _, r := range raw {
		if r == '\\' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", badBundle("entrada com caractere proibido no nome: %q", raw)
		}
	}
	if strings.HasPrefix(raw, "/") {
		return "", badBundle("caminho absoluto no bundle: %q", raw)
	}
	if len(raw) > maxBundleName {
		return "", badBundle("nome de entrada grande demais")
	}
	rest := raw
	for strings.HasPrefix(rest, "./") {
		rest = strings.TrimLeft(strings.TrimPrefix(rest, "./"), "/")
	}
	rest = strings.TrimSuffix(rest, "/")
	if rest == "" || rest == "." {
		return "", nil
	}
	segs := strings.Split(rest, "/")
	if len(segs) > maxBundleDepth {
		return "", badBundle("caminho fundo demais: %q", raw)
	}
	for _, seg := range segs {
		switch {
		case seg == "" || seg == ".":
			return "", badBundle("caminho com segmento vazio: %q", raw)
		case seg == "..":
			return "", badBundle("caminho com '..': %q", raw)
		case len(seg) > maxBundleSegment:
			return "", badBundle("nome grande demais: %q", raw)
		case seg == ".DS_Store" || seg == ".git" || strings.HasPrefix(seg, "._"):
			return "", badBundle("arquivo de sistema no bundle: %q (gere o tar com COPYFILE_DISABLE=1 e sem .DS_Store nem .git)", raw)
		}
	}
	return strings.Join(segs, "/"), nil
}

func extractBundle(ctx context.Context, src, dest string, lim bundleLimits) (files int, err error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return 0, err
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		return 0, badBundle("o conteúdo não é um tar.gz")
	}
	defer zr.Close()
	tr := tar.NewReader(&limitedReader{r: zr, n: lim.maxUnpacked + int64(lim.maxFiles)*1536 + 1<<20})
	var total int64
	entries := 0
	for {
		if err := ctx.Err(); err != nil {
			return 0, apiError{http.StatusRequestTimeout, "tempo esgotado ao extrair o bundle"}
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			var ae apiError
			if errors.As(err, &ae) {
				return 0, ae
			}
			return 0, badBundle("tar inválido: %v", err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name, err := bundleName(h.Name)
		if err != nil {
			return 0, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
		case tar.TypeReg:
		default:
			return 0, badBundle("tipo de entrada não aceito (só arquivo e pasta): %q", h.Name)
		}
		if name == "" {
			continue
		}
		entries++
		if entries > lim.maxFiles {
			return 0, apiError{http.StatusRequestEntityTooLarge, fmt.Sprintf("arquivos demais no bundle (máximo %d)", lim.maxFiles)}
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if h.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return 0, extractErr(err, h.Name)
			}
			continue
		}
		if h.Size < 0 || h.Size > lim.maxUnpacked-total {
			return 0, apiError{http.StatusRequestEntityTooLarge, "bundle descomprimido grande demais"}
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return 0, extractErr(err, h.Name)
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return 0, extractErr(err, h.Name)
		}
		n, err := io.Copy(out, tr)
		total += n
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			var ae apiError
			if errors.As(err, &ae) {
				return 0, ae
			}
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, badBundle("bundle truncado em %q", h.Name)
			}
			return 0, err
		}
		files++
	}
	if err := normalizeModes(dest); err != nil {
		return 0, err
	}
	return files, nil
}

func extractErr(err error, name string) error {
	if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.EISDIR) {
		return badBundle("entrada conflita com outra do bundle: %q", name)
	}
	return err
}

func normalizeModes(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.Chmod(path, 0o755)
		case d.Type().IsRegular():
			return os.Chmod(path, 0o644)
		}
		return badBundle("entrada inesperada depois da extração: %s", d.Name())
	})
}

func checkBundleShape(dir, kind string, files int) error {
	st, err := os.Lstat(filepath.Join(dir, "index.html"))
	if err != nil || !st.Mode().IsRegular() {
		return badBundle("o bundle precisa ter index.html na raiz")
	}
	if kind == "file" && files != 1 {
		return badBundle("kind file aceita só o index.html no bundle")
	}
	return nil
}
