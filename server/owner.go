package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxManifestBytes = 1 << 20

var errNoOwner = errors.New("manifest sem owner")

func normalizeOwner(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func readManifestStrict(root, id string) (manifest, error) {
	p := filepath.Join(root, "dumps-meta", id+".json")
	st, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("manifest não é arquivo regular")
	}
	if st.Size() > maxManifestBytes {
		return nil, errors.New("manifest grande demais")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m manifest
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, errors.New("manifest malformado")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("manifest com mais de um objeto")
	}
	if mid, _ := m["id"].(string); mid != id {
		return nil, errors.New("id do manifest diverge do nome do arquivo")
	}
	return m, nil
}

func ownerOf(m manifest) (string, error) {
	o, ok := m["owner"].(string)
	if !ok {
		return "", errNoOwner
	}
	o = normalizeOwner(o)
	if o == "" {
		return "", errNoOwner
	}
	return o, nil
}

func ownerForPublish(prev manifest, publisher string) string {
	if prev == nil {
		return normalizeOwner(publisher)
	}
	o, _ := prev["owner"].(string)
	return normalizeOwner(o)
}

func (s *server) mayRead(who principal, id string) bool {
	if !idRe.MatchString(id) {
		return false
	}
	if who.admin {
		return true
	}
	m, err := readManifestStrict(s.root, id)
	if err == nil {
		var owner string
		if owner, err = ownerOf(m); err == nil {
			if who.user != "" && owner == normalizeOwner(who.user) {
				return true
			}
			err = errors.New("não é o dono")
		}
	}
	s.logf("leitura negada a %q em %s: %v", who.user, id, err)
	return false
}

func (s *server) visible(who principal) ([]manifest, error) {
	metaDir := filepath.Join(s.root, "dumps-meta")
	if who.admin {
		return loadManifestsTolerant(metaDir, func(name string, err error) {
			s.logf("manifest ignorado na listagem: %v", err)
		})
	}
	entries, err := os.ReadDir(metaDir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(n, ".json"))
	}
	sort.Strings(ids)
	var out []manifest
	for _, id := range ids {
		if !idRe.MatchString(id) {
			continue
		}
		m, err := readManifestStrict(s.root, id)
		if err != nil {
			continue
		}
		if owner, err := ownerOf(m); err == nil && who.user != "" && owner == normalizeOwner(who.user) {
			out = append(out, m)
		}
	}
	return out, nil
}

func lstatChain(docroot, rel string) (os.FileInfo, bool) {
	cur := docroot
	var st os.FileInfo
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" {
			continue
		}
		cur = filepath.Join(cur, seg)
		var err error
		st, err = os.Lstat(cur)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return nil, false
		}
	}
	return st, st != nil
}

func (s *server) authenticateRead(w http.ResponseWriter, r *http.Request) (principal, bool) {
	who, err := identify(s.auth, r)
	if err != nil {
		s.logf("negado %s %s: %v", r.Method, r.URL.Path, err)
		reply(w, http.StatusForbidden, "acesso negado")
		return principal{}, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		reply(w, http.StatusMethodNotAllowed, "use GET")
		return principal{}, false
	}
	return who, true
}

func serveBytes(w http.ResponseWriter, r *http.Request, body []byte) {
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(body))
}

func (s *server) serveOwned(w http.ResponseWriter, r *http.Request) {
	who, ok := s.authenticateRead(w, r)
	if !ok {
		return
	}
	if strings.ContainsAny(r.URL.Path, "\\\x00") {
		http.NotFound(w, r)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") && p != "/" {
		p += "/"
	}
	if strings.HasPrefix(p, "/_dumps") || hasHiddenSegment(p) {
		http.NotFound(w, r)
		return
	}
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	switch {
	case p == "/":
		s.serveHome(w, r, who)
	case p == "/index.html":
		localRedirect(w, r, "/")
	case p == "/manifest.webmanifest":
		s.sendChain(w, r, "manifest.webmanifest")
	case segs[0] == "_":
		s.serveShared(w, r, who, segs[1:])
	default:
		s.serveDump(w, r, who, p, segs)
	}
}

func (s *server) serveHome(w http.ResponseWriter, r *http.Request, who principal) {
	items, err := s.visible(who)
	if err != nil {
		s.logf("home: %v", err)
		reply(w, http.StatusInternalServerError, "falha no servidor")
		return
	}
	site, err := loadSite(s.root, s.baseURL)
	if err != nil {
		s.logf("home: %v", err)
		reply(w, http.StatusInternalServerError, "site.json inválido")
		return
	}
	ver := ""
	bar := filepath.Join(s.root, "dumps", "_", "dumps-bar.js")
	if barHasGA(bar) {
		ver = barVersion(bar)
	}
	serveBytes(w, r, renderHome(items, s.baseURL, ver, site))
}

func (s *server) serveOwnedListing(w http.ResponseWriter, r *http.Request) {
	who, ok := s.authenticateRead(w, r)
	if !ok {
		return
	}
	if r.URL.Path != "/_dumps/" {
		http.Redirect(w, r, "/_dumps/", http.StatusFound)
		return
	}
	if _, err := loadSite(s.root, s.baseURL); err != nil {
		s.logf("listagem: %v", err)
		reply(w, http.StatusInternalServerError, "site.json inválido")
		return
	}
	items, err := s.visible(who)
	if err != nil {
		s.logf("listagem: %v", err)
		reply(w, http.StatusInternalServerError, "falha no servidor")
		return
	}
	serveBytes(w, r, renderListing(items, s.baseURL))
}

func sharedAssets() map[string]bool {
	set := map[string]bool{"dumps-bar.js": true}
	entries, err := pwaAssets.ReadDir("pwa")
	if err != nil {
		return set
	}
	for _, e := range entries {
		if !e.IsDir() && e.Name() != "manifest.webmanifest" {
			set[e.Name()] = true
		}
	}
	return set
}

func (s *server) serveShared(w http.ResponseWriter, r *http.Request, who principal, rest []string) {
	switch {
	case len(rest) == 1 && sharedAssets()[rest[0]]:
		s.sendChain(w, r, "_/"+rest[0])
	case len(rest) == 2 && rest[0] == "thumbs" && strings.HasSuffix(rest[1], ".jpg"):
		id := strings.TrimSuffix(rest[1], ".jpg")
		if !s.mayRead(who, id) {
			http.NotFound(w, r)
			return
		}
		s.sendChain(w, r, "_/thumbs/"+rest[1])
	default:
		http.NotFound(w, r)
	}
}

func (s *server) serveDump(w http.ResponseWriter, r *http.Request, who principal, p string, segs []string) {
	id := segs[0]
	if len(segs) == 1 {
		id = strings.TrimSuffix(id, ".html")
	}
	if !idRe.MatchString(id) || !s.mayRead(who, id) {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(p, "/index.html") {
		localRedirect(w, r, strings.TrimSuffix(p, "index.html"))
		return
	}
	if strings.HasSuffix(p, ".html") {
		localRedirect(w, r, strings.TrimSuffix(p, ".html"))
		return
	}
	docroot := filepath.Join(s.root, "dumps")
	rel := strings.TrimPrefix(p, "/")
	if strings.HasSuffix(p, "/") {
		s.sendChain(w, r, path.Join(rel, "index.html"))
		return
	}
	if st, ok := lstatChain(docroot, rel); ok && st.Mode().IsRegular() {
		s.sendChain(w, r, rel)
		return
	}
	if len(segs) >= 2 {
		if st, ok := lstatChain(docroot, rel+".html"); ok && st.Mode().IsRegular() {
			s.sendChain(w, r, rel+".html")
			return
		}
	}
	if st, ok := lstatChain(docroot, rel+"/index.html"); ok && st.Mode().IsRegular() {
		localRedirect(w, r, p+"/")
		return
	}
	http.NotFound(w, r)
}

func (s *server) sendChain(w http.ResponseWriter, r *http.Request, rel string) {
	docroot := filepath.Join(s.root, "dumps")
	st, ok := lstatChain(docroot, rel)
	if !ok || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	s.sendFile(w, r, filepath.Join(docroot, filepath.FromSlash(rel)))
}
