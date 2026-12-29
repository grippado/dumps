package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxFieldsBytes   = 16 << 10
	maxThumbBytes    = 2 << 20
	maxAuthors       = 20
	maxAuthorName    = 100
	maxAuthorURL     = 500
	maxSourceName    = 255
	maxPublisher     = 256
	manifestTimeFmt  = "2006-01-02T15:04:05-0700"
	idAlphabet       = "abcdefghijklmnopqrstuvwxyz234567"
	idLength         = 10
	idAttempts       = 5
	uploadDirPrefix  = ".upload-"
	staleUploadAfter = time.Hour
)

type publishConfig struct {
	enabled     bool
	maxBody     int64
	maxUnpacked int64
	maxFiles    int
	timeout     time.Duration
	idle        time.Duration
	machine     string
	slots       chan struct{}
}

func defaultPublishConfig() publishConfig {
	return publishConfig{
		maxBody:     64 << 20,
		maxUnpacked: 256 << 20,
		maxFiles:    5000,
		timeout:     5 * time.Minute,
		idle:        30 * time.Second,
		machine:     "https",
		slots:       make(chan struct{}, 4),
	}
}

type publishAuthor struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type publishFields struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	TitleExplicit bool            `json:"title_explicit"`
	Kind          string          `json:"kind"`
	SourceName    string          `json:"source_name"`
	Authors       []publishAuthor `json:"authors"`
	Bar           *bool           `json:"bar"`
	Footer        *bool           `json:"footer"`
	Hidden        bool            `json:"hidden"`
	Source        string          `json:"source"`
}

type idleReader struct {
	r        io.Reader
	rc       *http.ResponseController
	idle     time.Duration
	deadline time.Time
}

func (i *idleReader) Read(p []byte) (int, error) {
	d := time.Now().Add(i.idle)
	if d.After(i.deadline) {
		d = i.deadline
	}
	if err := i.rc.SetReadDeadline(d); err != nil {
		return 0, apiError{http.StatusInternalServerError, "o servidor não aplica prazos de leitura"}
	}
	return i.r.Read(p)
}

func (s *server) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func originOf(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("URL inválida: %q", raw)
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port), nil
}

func sameOrigin(a, b string) (bool, error) {
	oa, err := originOf(a)
	if err != nil {
		return false, err
	}
	ob, err := originOf(b)
	if err != nil {
		return false, err
	}
	return oa == ob, nil
}

func checkPublishOrigin(origin, baseURL string) error {
	same, err := sameOrigin(origin, baseURL)
	if err != nil {
		return fmt.Errorf("--publish: %v", err)
	}
	if same {
		return errors.New("--publish exige --origin em outra origem que --base-url: o JavaScript de um dump compartilharia a sessão do admin e poderia publicar")
	}
	return nil
}

func validPublisher(p string) bool {
	if p == "" || len(p) > maxPublisher || !utf8.ValidString(p) {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return false
		}
	}
	return true
}

func plainText(raw string, max int) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || !utf8.ValidString(v) || utf8.RuneCountInString(v) > max {
		return "", false
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", false
		}
	}
	return v, true
}

func jsonString(v string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

func authorsDoc(list []publishAuthor) (doc string, names string, items []any) {
	if len(list) == 0 {
		return "[]", "", []any{}
	}
	var parts, ns []string
	items = []any{}
	for _, a := range list {
		p := `{"name": ` + jsonString(a.Name)
		item := map[string]any{"name": a.Name}
		if a.URL != "" {
			p += `, "url": ` + jsonString(a.URL)
			item["url"] = a.URL
		}
		parts = append(parts, p+"}")
		ns = append(ns, a.Name)
		items = append(items, item)
	}
	return "[" + strings.Join(parts, ", ") + "]", strings.Join(ns, ", "), items
}

func validateFields(f *publishFields) error {
	bad := func(msg string) error { return apiError{http.StatusBadRequest, msg} }
	if f.ID != "" && !idRe.MatchString(f.ID) {
		return bad("id inválido")
	}
	title, err := cleanTitle(f.Title)
	if err != nil {
		return bad(err.Error())
	}
	f.Title = title
	if f.Kind != "dir" && f.Kind != "file" {
		return bad("kind precisa ser dir ou file")
	}
	name := strings.TrimSpace(f.SourceName)
	if name == "" || strings.ContainsAny(name, "/\\") {
		return bad("source_name inválido")
	}
	if _, ok := plainText(name, maxSourceName); !ok {
		return bad("source_name inválido")
	}
	f.SourceName = name
	if f.Source != "" && f.Source != "cli" && f.Source != "agent" {
		return bad("source aceita cli ou agent")
	}
	if len(f.Authors) > maxAuthors {
		return bad("autores demais")
	}
	for i, a := range f.Authors {
		n, ok := plainText(a.Name, maxAuthorName)
		if !ok {
			return bad("autor com nome inválido")
		}
		f.Authors[i].Name = n
		u := strings.TrimSpace(a.URL)
		if u != "" {
			pu, err := url.Parse(u)
			if _, ok := plainText(u, maxAuthorURL); !ok || strings.ContainsAny(u, " \t") || err != nil || pu.Host == "" || (pu.Scheme != "http" && pu.Scheme != "https") {
				return bad("autor com URL inválida")
			}
		}
		f.Authors[i].URL = u
	}
	return nil
}

func readError(err error) error {
	var mbe *http.MaxBytesError
	var ne net.Error
	var ae apiError
	switch {
	case errors.As(err, &ae):
		return ae
	case errors.As(err, &mbe):
		return apiError{http.StatusRequestEntityTooLarge, "corpo grande demais"}
	case errors.As(err, &ne) && ne.Timeout():
		return apiError{http.StatusRequestTimeout, "upload lento demais ou interrompido"}
	}
	return apiError{http.StatusBadRequest, "corpo inválido"}
}

func copyCapped(dst string, src io.Reader, max int64) error {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(src, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return readError(err)
	}
	if n > max {
		return apiError{http.StatusRequestEntityTooLarge, "parte grande demais"}
	}
	return nil
}

func (s *server) fail(w http.ResponseWriter, user, what string, err error) {
	var ae apiError
	if errors.As(err, &ae) {
		reply(w, ae.status, ae.msg)
		return
	}
	s.logf("falha %s por %s: %v", what, user, err)
	reply(w, http.StatusInternalServerError, "falha no servidor; confira com dumps list")
}

func (s *server) checkPublisher(who principal) error {
	if !validPublisher(who.user) {
		s.logf("publish negado: identidade sem nome utilizável")
		return apiError{http.StatusForbidden, "publicador não identificado"}
	}
	if s.publishOnly && s.guestAuthors[normalizeOwner(who.user)] == "" {
		s.logf("publish negado a %s: identidade sem nome em --guest-authors", who.user)
		return apiError{http.StatusForbidden, "publicador sem nome configurado no servidor"}
	}
	return nil
}

func (s *server) trySlot() (func(), bool) {
	if s.publish.slots == nil {
		return func() {}, true
	}
	select {
	case s.publish.slots <- struct{}{}:
		return func() { <-s.publish.slots }, true
	default:
		return nil, false
	}
}

func (s *server) takeSlot(w http.ResponseWriter) (func(), bool) {
	release, ok := s.trySlot()
	if !ok {
		w.Header().Set("Retry-After", "5")
		reply(w, http.StatusServiceUnavailable, "publicações demais em andamento")
	}
	return release, ok
}

func (s *server) limitUpload(w http.ResponseWriter, r *http.Request, max int64) (*http.ResponseController, bool) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(s.publish.timeout)
	if err := rc.SetWriteDeadline(deadline.Add(time.Minute)); err != nil {
		s.logf("publish recusado: o ResponseWriter não aceita prazos: %v", err)
		reply(w, http.StatusInternalServerError, "o servidor não aplica prazos de escrita")
		return nil, false
	}
	if err := rc.SetReadDeadline(deadline); err != nil {
		s.logf("publish recusado: o ResponseWriter não aceita prazos: %v", err)
		reply(w, http.StatusInternalServerError, "o servidor não aplica prazos de leitura")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, io.NopCloser(&idleReader{r: r.Body, rc: rc, idle: s.publish.idle, deadline: deadline}), max)
	return rc, true
}

func (s *server) uploadDir() (string, error) {
	staging := filepath.Join(s.root, "dumps-staging")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	cleanStaleUploads(staging)
	return os.MkdirTemp(staging, uploadDirPrefix)
}

func (s *server) finishPublish(ctx context.Context, rc *http.ResponseController, up string, fields *publishFields, hasThumb bool, who principal) (string, string, int64, error) {
	if s.publishOnly {
		if err := checkGuestBundle(filepath.Join(up, "content")); err != nil {
			return "", "", 0, err
		}
		fields.Bar, fields.Footer = nil, nil
		fields.Authors = []publishAuthor{{Name: s.guestAuthors[normalizeOwner(who.user)]}}
	}
	if ctx.Err() != nil {
		return "", "", 0, apiError{http.StatusRequestTimeout, "tempo esgotado"}
	}
	if err := rc.SetWriteDeadline(time.Now().Add(lockWait + time.Minute)); err != nil {
		s.logf("publish: prazo de escrita não renovado: %v", err)
	}
	id, pageURL, size, err := s.commitPublish(up, fields, hasThumb, who)
	if err == nil {
		s.logf("publish %s por %s", id, who.user)
	}
	return id, pageURL, size, err
}

func (s *server) servePublish(w http.ResponseWriter, r *http.Request, who principal) {
	user := who.user
	cfg := s.publish
	if !cfg.enabled {
		reply(w, http.StatusNotFound, "não encontrado")
		return
	}
	if err := s.checkPublisher(who); err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		reply(w, http.StatusUnsupportedMediaType, "envie multipart/form-data")
		return
	}
	if r.ContentLength > cfg.maxBody {
		reply(w, http.StatusRequestEntityTooLarge, "corpo grande demais")
		return
	}
	release, ok := s.takeSlot(w)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), cfg.timeout)
	defer cancel()
	rc, ok := s.limitUpload(w, r, cfg.maxBody)
	if !ok {
		return
	}
	up, err := s.uploadDir()
	if err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	defer os.RemoveAll(up)

	fields, hasThumb, err := readUpload(r, up)
	if err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	files, err := extractBundle(ctx, filepath.Join(up, "content.tgz"), filepath.Join(up, "content"), bundleLimits{cfg.maxUnpacked, cfg.maxFiles})
	if err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	if err := checkBundleShape(filepath.Join(up, "content"), fields.Kind, files); err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	id, pageURL, size, err := s.finishPublish(ctx, rc, up, fields, hasThumb, who)
	if err != nil {
		s.fail(w, user, "publish", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	b, _ := json.Marshal(map[string]any{"ok": true, "id": id, "url": pageURL, "bytes": size})
	w.Write(append(b, '\n'))
}

func readUpload(r *http.Request, up string) (*publishFields, bool, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, false, apiError{http.StatusBadRequest, "corpo inválido"}
	}
	var fields *publishFields
	seen := map[string]bool{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, readError(err)
		}
		name := part.FormName()
		if seen[name] {
			return nil, false, apiError{http.StatusBadRequest, "parte repetida: " + name}
		}
		seen[name] = true
		switch name {
		case "fields":
			raw, err := io.ReadAll(io.LimitReader(part, maxFieldsBytes+1))
			if err != nil {
				return nil, false, readError(err)
			}
			if len(raw) > maxFieldsBytes {
				return nil, false, apiError{http.StatusRequestEntityTooLarge, "fields grande demais"}
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			var f publishFields
			if err := dec.Decode(&f); err != nil {
				return nil, false, apiError{http.StatusBadRequest, "fields inválido"}
			}
			if _, err := dec.Token(); err != io.EOF {
				return nil, false, apiError{http.StatusBadRequest, "fields inválido"}
			}
			fields = &f
		case "content":
			if err := copyCapped(filepath.Join(up, "content.tgz"), part, 1<<62); err != nil {
				return nil, false, err
			}
		case "thumb":
			if err := copyCapped(filepath.Join(up, "thumb.jpg"), part, maxThumbBytes); err != nil {
				return nil, false, err
			}
		default:
			return nil, false, apiError{http.StatusBadRequest, "parte desconhecida: " + name}
		}
	}
	if fields == nil || !seen["content"] {
		return nil, false, apiError{http.StatusBadRequest, "faltam as partes fields e content"}
	}
	if err := validateFields(fields); err != nil {
		return nil, false, err
	}
	hasThumb := false
	if seen["thumb"] {
		head := make([]byte, 3)
		tf, err := os.Open(filepath.Join(up, "thumb.jpg"))
		if err != nil {
			return nil, false, err
		}
		n, _ := io.ReadFull(tf, head)
		tf.Close()
		if n != 3 || !bytes.Equal(head, []byte{0xff, 0xd8, 0xff}) {
			return nil, false, apiError{http.StatusBadRequest, "thumb precisa ser JPEG"}
		}
		hasThumb = true
	}
	return fields, hasThumb, nil
}

func cleanStaleUploads(staging string) {
	matches, _ := filepath.Glob(filepath.Join(staging, uploadDirPrefix+"*"))
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && time.Since(st.ModTime()) > staleUploadAfter {
			os.RemoveAll(m)
		}
	}
}

func newID() (string, error) {
	b := make([]byte, idLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = idAlphabet[int(b[i])&31]
	}
	return string(b), nil
}

func (s *server) commitPublish(up string, f *publishFields, hasThumb bool, who principal) (string, string, int64, error) {
	publisher := who.user
	unlock, err := lockRoot(s.root)
	if err != nil {
		return "", "", 0, err
	}
	defer unlock()
	j := func(parts ...string) string { return filepath.Join(append([]string{s.root}, parts...)...) }
	bar := j("dumps", "_", "dumps-bar.js")
	if st, err := os.Stat(bar); err != nil || !st.Mode().IsRegular() {
		return "", "", 0, apiError{http.StatusConflict, "a instância ainda não tem a barra (dumps/_/dumps-bar.js); publique uma vez por ssh ou instale a barra antes"}
	}
	id := f.ID
	if id == "" {
		for range idAttempts {
			cand, err := newID()
			if err != nil {
				return "", "", 0, err
			}
			if !exists(j("dumps", cand)) && !exists(j("dumps-meta", cand+".json")) && !exists(j("dumps-staging", cand)) {
				id = cand
				break
			}
		}
		if id == "" {
			return "", "", 0, errors.New("sem id livre")
		}
	}
	owned := s.ownerRead || s.publishOnly
	if owned && f.ID != "" && (exists(j("dumps", id)) || exists(j("dumps-meta", id+".json"))) && !s.mayRead(who, id) {
		return "", "", 0, apiError{http.StatusNotFound, "não encontrado"}
	}
	var prev manifest
	data, err := os.ReadFile(j("dumps-meta", id+".json"))
	switch {
	case err == nil:
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&prev); err != nil || prev == nil {
			return "", "", 0, fmt.Errorf("manifest anterior inválido %s: %v", id, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return "", "", 0, err
	}

	now := s.clock()
	stamp := now.Format(manifestTimeFmt)
	created := stamp
	if c, ok := prev["created"].(string); ok && c != "" {
		created = c
	}
	archived := false
	if v, ok := prev["archived"].(bool); ok && v {
		archived = true
	}
	title, titleLocked := f.Title, f.TitleExplicit
	if !f.TitleExplicit {
		if v, ok := prev["title_locked"].(bool); ok && v {
			if pt, ok := prev["title"].(string); ok && pt != "" {
				title, titleLocked = pt, true
			}
		}
	}
	if f.Hidden || (s.publishOnly && prev == nil) {
		archived = true
	}
	source := f.Source
	if source == "" {
		source = "cli"
		if ps, ok := prev["source"].(string); ok && (ps == "cli" || ps == "agent") {
			source = ps
		}
	}
	barOn, footer := true, true
	if f.Bar != nil {
		barOn = *f.Bar
	}
	if f.Footer != nil {
		footer = *f.Footer
	}
	pageURL := strings.TrimRight(s.baseURL, "/") + "/" + id + "/"
	ogImage := ""
	thumbFile := filepath.Join(up, "thumb.jpg")
	kept := !hasThumb && thumbStored(s.root, id, prev)
	auto := false
	if !hasThumb {
		prevAuto := kept && prev["thumb_auto"] == true && prev["thumb_v"] == nil
		if !kept || prevAuto {
			page, err := os.ReadFile(filepath.Join(up, "content", "index.html"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", "", 0, err
			}
			if declaresOGImage(page) {
				kept = false
			} else {
				cover, err := coverJPEG(id)
				if err != nil {
					return "", "", 0, err
				}
				if err := os.WriteFile(thumbFile, cover, 0o600); err != nil {
					return "", "", 0, err
				}
				hasThumb, kept, auto = true, false, true
			}
		}
	}
	if kept {
		thumbFile = thumbPath(s.root, id)
	}
	if hasThumb || kept {
		ogImage = strings.TrimRight(s.baseURL, "/") + "/_/thumbs/" + id + ".jpg?v=" + now.Format("20060102150405")
	}
	doc, names, items := authorsDoc(f.Authors)
	m := manifest{
		"v": 1, "id": id, "title": title, "kind": f.Kind, "entry": "index.html", "source_name": f.SourceName,
		"bytes": 0, "created": created, "updated": stamp, "url": pageURL, "machine": s.publish.machine,
		"bar": barOn, "footer": footer, "authors": items, "thumb": hasThumb || kept, "archived": archived,
		"title_locked": titleLocked, "source": source, "publisher": publisher,
	}
	if auto {
		m["thumb_auto"] = true
	}
	if owned {
		if o := ownerForPublish(prev, publisher); o != "" {
			m["owner"] = o
		}
	}
	if s.publishOnly {
		m["entry"] = guestFile
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return "", "", 0, err
	}
	spec := prepareSpec{Title: title, URL: pageURL, Version: barVersion(bar), Authors: doc, Bar: barOn, Footer: footer, OGImage: ogImage, OGAuthor: names}
	if ogImage != "" {
		spec.OGWidth, spec.OGHeight = thumbSize(thumbFile)
	}

	stage := ".pub-" + id
	st := j("dumps-staging", stage)
	barTmp, thumbTmp := st+".bar.tmp", st+".thumb.tmp"
	metaTmp := j("dumps-meta", "."+stage+".json.tmp")
	cleanup := func() {
		for _, p := range []string{st, barTmp, thumbTmp, metaTmp} {
			os.RemoveAll(p)
		}
	}
	cleanup()
	if err := os.MkdirAll(j("dumps-meta"), 0o755); err != nil {
		return "", "", 0, err
	}
	if err := os.Rename(filepath.Join(up, "content"), st); err != nil {
		return "", "", 0, err
	}
	if hasThumb {
		if err := os.Rename(filepath.Join(up, "thumb.jpg"), thumbTmp); err != nil {
			cleanup()
			return "", "", 0, err
		}
		os.Chmod(thumbTmp, 0o644)
	}
	if err := writeAtomic(metaTmp, buf.Bytes()); err != nil {
		cleanup()
		return "", "", 0, err
	}
	if s.publishOnly {
		if err := writeGuestPage(st, spec); err != nil {
			cleanup()
			return "", "", 0, err
		}
	}
	if err := prepare(st, metaTmp, spec); err != nil {
		cleanup()
		return "", "", 0, err
	}
	total, err := totalBytes(st)
	if err != nil {
		cleanup()
		return "", "", 0, err
	}
	if err := activateStaged(s.root, s.baseURL, false, id, stage); err != nil {
		return "", "", 0, err
	}
	return id, pageURL, total, nil
}
