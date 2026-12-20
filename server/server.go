package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	apiPrefix    = "/_dumps/api/"
	maxBodyBytes = 4 << 10
	maxTitle     = 200
)

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type tokenVerifier interface {
	verify(token string) (accessClaims, error)
}

type server struct {
	root    string
	baseURL string
	origin  string
	auth    authenticator
	role    string
	logf    func(format string, args ...any)
	publish publishConfig
	now     func() time.Time

	ownerRead   bool
	publishOnly bool

	guestAuthors map[string]string

	mcpAuth authenticator
}

const (
	roleAPI    = ""
	rolePublic = "public"
	roleAdmin  = "admin"
)

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func serveCmd(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8090", "")
	listenAny := fs.Bool("listen-any", false, "")
	baseURL := fs.String("base-url", "", "")
	team := fs.String("team", "", "")
	aud := fs.String("aud", "", "")
	origin := fs.String("origin", "", "")
	root := fs.String("root", "", "")
	authMode := fs.String("auth", "access", "")
	static := fs.Bool("static", false, "")
	serveDumps := fs.Bool("serve-dumps", false, "")
	adminListen := fs.String("admin-listen", "", "")
	publishOn := fs.Bool("publish", false, "")
	publishOnly := fs.Bool("publish-only", false, "")
	guestAuthorsFile := fs.String("guest-authors", "", "")
	mcpAud := fs.String("mcp-aud", "", "")
	pub := defaultPublishConfig()
	fs.Int64Var(&pub.maxBody, "publish-max-bytes", pub.maxBody, "")
	fs.Int64Var(&pub.maxUnpacked, "publish-max-unpacked", pub.maxUnpacked, "")
	fs.IntVar(&pub.maxFiles, "publish-max-files", pub.maxFiles, "")
	fs.DurationVar(&pub.timeout, "publish-timeout", pub.timeout, "")
	jwtIssuer := fs.String("jwt-issuer", "", "")
	jwtAudience := fs.String("jwt-audience", "", "")
	jwtJWKS := fs.String("jwt-jwks-url", "", "")
	jwtHeader := fs.String("jwt-header", "Authorization", "")
	jwtAlg := fs.String("jwt-alg", "RS256", "")
	jwtGroups := fs.String("jwt-groups-claim", "groups", "")
	hd := fs.String("hd", "", "")
	var allow, rolePublishers, roleAdmins listFlag
	fs.Var(&allow, "allow", "")
	fs.Var(&rolePublishers, "role-publisher", "")
	fs.Var(&roleAdmins, "role-admin", "")
	if err := fs.Parse(args); err != nil || *baseURL == "" || *origin == "" || fs.NArg() != 0 {
		usage()
		return 1
	}
	var auth authenticator
	switch *authMode {
	case "access":
		if *team == "" || *aud == "" {
			fmt.Fprintln(os.Stderr, "erro: --auth access exige --team e --aud")
			return 1
		}
		auth = accessAuth{newAccessVerifier(*team, *aud)}
	case "tailscale":
		set := map[string]bool{}
		for _, a := range allow {
			set[strings.ToLower(strings.TrimSpace(a))] = true
		}
		auth = tailscaleAuth{allow: set}
	case "jwt":
		ja, err := newJWTAuth(*jwtIssuer, *jwtAudience, *jwtJWKS, *jwtHeader, *jwtAlg, *jwtGroups, *hd, allow, rolePublishers, roleAdmins)
		if err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
		auth = ja
	case "none":
		auth = noAuth{}
	default:
		fmt.Fprintln(os.Stderr, "erro: --auth precisa ser access, tailscale, jwt ou none")
		return 1
	}
	if *authMode != "jwt" {
		bad := ""
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "jwt-issuer", "jwt-audience", "jwt-jwks-url", "jwt-header", "jwt-alg", "jwt-groups-claim", "hd", "role-publisher", "role-admin":
				if bad == "" {
					bad = f.Name
				}
			}
		})
		if bad != "" {
			fmt.Fprintf(os.Stderr, "erro: --%s só vale com --auth jwt\n", bad)
			return 1
		}
	}
	if *publishOnly && (!*publishOn || *static || *authMode == "none") {
		fmt.Fprintln(os.Stderr, "erro: --publish-only exige --publish e um --auth com identidade (access, tailscale ou jwt), e não combina com --static")
		return 1
	}
	if *publishOnly != (*guestAuthorsFile != "") {
		fmt.Fprintln(os.Stderr, "erro: --publish-only exige --guest-authors <arquivo JSON identidade: nome>, e --guest-authors só vale com --publish-only")
		return 1
	}
	var mcpAuth authenticator
	if *mcpAud != "" {
		if !*publishOnly || *authMode != "access" {
			fmt.Fprintln(os.Stderr, "erro: --mcp-aud exige --publish-only e --auth access")
			return 1
		}
		if *mcpAud == *aud {
			fmt.Fprintln(os.Stderr, "erro: --mcp-aud precisa ser diferente de --aud: o /mcp usa uma aplicação própria do Access, e a credencial de um não pode servir no outro")
			return 1
		}
		mcpAuth = accessAuth{newAccessVerifier(*team, *mcpAud)}
	}
	var guestAuthors map[string]string
	if *publishOnly {
		var err error
		if guestAuthors, err = loadGuestAuthors(*guestAuthorsFile); err != nil {
			fmt.Fprintln(os.Stderr, "erro: --guest-authors:", err)
			return 1
		}
	}
	if *serveDumps && (*authMode != "jwt" || !*static) {
		fmt.Fprintln(os.Stderr, "erro: --serve-dumps exige --auth jwt e --static; access e tailscale não carregam e-mail verificado e papéis, então não servem dumps/ por dono")
		return 1
	}
	if *static && *authMode != "none" && !*serveDumps {
		fmt.Fprintln(os.Stderr, "erro: --static só com --auth none (modo local); em produção, quem serve os arquivos é o proxy")
		return 1
	}
	if *static && (*adminListen == "" || *adminListen == *listen) {
		fmt.Fprintln(os.Stderr, "erro: --static exige --admin-listen numa porta diferente, para o admin ficar noutra origem que os dumps")
		return 1
	}
	if err := checkListen(*listen, *adminListen, *authMode, *listenAny); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 1
	}
	pub.enabled = *publishOn
	if pub.enabled {
		if pub.maxBody <= 0 || pub.maxUnpacked <= 0 || pub.maxFiles <= 0 || pub.timeout <= 0 {
			fmt.Fprintln(os.Stderr, "erro: os limites de --publish-* precisam ser positivos")
			return 1
		}
		if err := checkPublishOrigin(*origin, *baseURL); err != nil {
			fmt.Fprintln(os.Stderr, "erro:", err)
			return 1
		}
	}
	if r, err := resolveRoot(*root); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		return 1
	} else {
		*root = r
	}
	newSrv := func(addr string, h http.Handler) *http.Server {
		return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
	}
	var servers []*http.Server
	if *static {
		servers = append(servers,
			newSrv(*listen, &server{root: *root, baseURL: *baseURL, origin: *origin, auth: auth, role: rolePublic, logf: log.Printf, ownerRead: *serveDumps}),
			newSrv(*adminListen, &server{root: *root, baseURL: *baseURL, origin: *origin, auth: auth, role: roleAdmin, logf: log.Printf, publish: pub, ownerRead: *serveDumps}))
	} else {
		servers = append(servers, newSrv(*listen, &server{root: *root, baseURL: *baseURL, origin: *origin, auth: auth, role: roleAPI, logf: log.Printf, publish: pub, publishOnly: *publishOnly, guestAuthors: guestAuthors, mcpAuth: mcpAuth}))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	errs := make(chan error, len(servers))
	for _, srv := range servers {
		log.Printf("dumpsd %s ouvindo em %s (auth %s)", version, srv.Addr, *authMode)
		go func(srv *http.Server) { errs <- srv.ListenAndServe() }(srv)
	}
	var failed error
	select {
	case <-ctx.Done():
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			failed = err
		}
	}
	shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, srv := range servers {
		srv.Shutdown(shut)
	}
	if failed != nil {
		fmt.Fprintln(os.Stderr, "erro:", failed)
		return 4
	}
	return 0
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		w.Write([]byte("ok\n"))
		return
	}
	if s.mcpAuth != nil && r.URL.Path == mcpPath {
		s.serveMCP(w, r)
		return
	}
	switch s.role {
	case rolePublic:
		if s.ownerRead {
			s.serveOwned(w, r)
			return
		}
		s.serveStatic(w, r)
		return
	case roleAdmin:
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/_dumps/", http.StatusFound)
			return
		}
		if !strings.HasPrefix(r.URL.Path, apiPrefix) {
			if strings.HasPrefix(r.URL.Path, "/_dumps") {
				if s.ownerRead {
					s.serveOwnedListing(w, r)
					return
				}
				s.serveListing(w, r)
				return
			}
			reply(w, http.StatusNotFound, "não encontrado")
			return
		}
	default:
		if !strings.HasPrefix(r.URL.Path, apiPrefix) {
			reply(w, http.StatusNotFound, "não encontrado")
			return
		}
	}
	if s.publishOnly && r.URL.Path != apiPrefix+"publish" {
		reply(w, http.StatusNotFound, "não encontrado")
		return
	}
	who, err := identify(s.auth, r)
	if err != nil {
		s.logf("negado %s %s: %v", r.Method, r.URL.Path, err)
		reply(w, http.StatusForbidden, "acesso negado")
		return
	}
	if s.publishOnly {
		who.admin = false
	}
	user := who.user
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		reply(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if r.Header.Get("Origin") != s.origin {
		s.logf("origin recusado %q para %s", r.Header.Get("Origin"), user)
		reply(w, http.StatusForbidden, "origin não aceito")
		return
	}
	if strings.TrimPrefix(r.URL.Path, apiPrefix) == "publish" {
		if !who.publisher {
			s.logf("publish negado a %s: sem papel de publicador", user)
			reply(w, http.StatusForbidden, "sem permissão para publicar")
			return
		}
		s.servePublish(w, r, who)
		return
	}
	if !who.admin {
		s.logf("admin negado a %s: sem papel de admin", user)
		reply(w, http.StatusForbidden, "sem permissão de admin")
		return
	}
	ct := strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])
	if !strings.EqualFold(ct, "application/json") {
		reply(w, http.StatusUnsupportedMediaType, "envie application/json")
		return
	}
	var req struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		reply(w, http.StatusBadRequest, "corpo inválido")
		return
	}
	if !idRe.MatchString(req.ID) {
		reply(w, http.StatusBadRequest, "id inválido")
		return
	}
	action := strings.TrimPrefix(r.URL.Path, apiPrefix)
	switch action {
	case "archive":
		err = s.setField(req.ID, func(m manifest) { m["archived"] = true })
	case "unarchive":
		err = s.setField(req.ID, func(m manifest) { m["archived"] = false })
	case "title":
		title, terr := cleanTitle(req.Title)
		if terr != nil {
			reply(w, http.StatusBadRequest, terr.Error())
			return
		}
		err = s.setField(req.ID, func(m manifest) { m["title"] = title; m["title_locked"] = true })
	case "delete":
		err = s.remove(req.ID, false)
	default:
		reply(w, http.StatusNotFound, "ação desconhecida")
		return
	}
	if err != nil {
		var ae apiError
		if errors.As(err, &ae) && ae.status == http.StatusOK {
			s.logf("%s %s por %s, com aviso: %s", action, req.ID, user, ae.msg)
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"ok":true}` + "\n"))
			return
		}
		if errors.As(err, &ae) {
			reply(w, ae.status, ae.msg)
			return
		}
		s.logf("falha %s %s por %s: %v", action, req.ID, user, err)
		reply(w, http.StatusInternalServerError, "falha no servidor; confira com dumps list")
		return
	}
	s.logf("%s %s por %s", action, req.ID, user)
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"ok":true}` + "\n"))
}

func cleanTitle(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("título com UTF-8 inválido")
	}
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", errors.New("título com caractere de controle")
		}
	}
	title := strings.Join(strings.Fields(raw), " ")
	if title == "" || utf8.RuneCountInString(title) > maxTitle {
		return "", fmt.Errorf("título precisa ter de 1 a %d caracteres", maxTitle)
	}
	return title, nil
}

func reply(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]string{"error": msg})
	w.Write(append(b, '\n'))
}

func (s *server) setField(id string, change func(manifest)) error {
	unlock, err := lockRoot(s.root)
	if err != nil {
		return err
	}
	defer unlock()
	return s.setFieldLocked(id, change)
}

func (s *server) setFieldLocked(id string, change func(manifest)) error {
	path := filepath.Join(s.root, "dumps-meta", id+".json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return apiError{http.StatusNotFound, "dump não existe: " + id}
	}
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m manifest
	if err := dec.Decode(&m); err != nil || m == nil {
		return fmt.Errorf("manifest inválido %s: %v", id, err)
	}
	change(m)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return err
	}
	if err := writeAtomic(path, buf.Bytes()); err != nil {
		return err
	}
	if err := renderLocked(s.root, s.baseURL, false); err != nil {
		if rerr := writeAtomic(path, data); rerr != nil {
			return fmt.Errorf("%v; e o manifest anterior não voltou: %v", err, rerr)
		}
		renderLocked(s.root, s.baseURL, false)
		return err
	}
	return nil
}

func (s *server) remove(id string, allowOrphan bool) error {
	unlock, err := lockRoot(s.root)
	if err != nil {
		return err
	}
	defer unlock()
	meta := filepath.Join(s.root, "dumps-meta", id+".json")
	content := filepath.Join(s.root, "dumps", id)
	_, errMeta := os.Stat(meta)
	_, errContent := os.Lstat(content)
	if errors.Is(errMeta, os.ErrNotExist) && (!allowOrphan || errors.Is(errContent, os.ErrNotExist)) {
		return apiError{http.StatusNotFound, "dump não existe: " + id}
	}
	if err := os.RemoveAll(content); err != nil {
		return err
	}
	if err := os.Remove(meta); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	os.Remove(filepath.Join(s.root, "dumps", "_", "thumbs", id+".jpg"))
	if err := renderLocked(s.root, s.baseURL, false); err != nil {
		return apiError{http.StatusOK, "apagado, mas home e listagem não foram regeneradas: " + err.Error()}
	}
	return nil
}

func newJWTAuth(issuer, aud, jwksURL, header, alg, groupsClaim, hd string, allow, publishers, admins []string) (jwtAuth, error) {
	var zero jwtAuth
	if issuer == "" || aud == "" || jwksURL == "" || hd == "" {
		return zero, errors.New("--auth jwt exige --jwt-issuer, --jwt-audience, --jwt-jwks-url e --hd")
	}
	u, err := url.Parse(jwksURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return zero, errors.New("--jwt-jwks-url precisa ser https")
	}
	if alg != "RS256" && alg != "ES256" {
		return zero, errors.New("--jwt-alg precisa ser RS256 ou ES256")
	}
	if !validHeaderName(header) {
		return zero, errors.New("--jwt-header inválido")
	}
	if groupsClaim == "" {
		return zero, errors.New("--jwt-groups-claim não pode ser vazio")
	}
	hd = strings.ToLower(strings.TrimSpace(hd))
	if hd == "" || strings.ContainsAny(hd, "@ \t") {
		return zero, errors.New("--hd precisa ser um domínio, como example.com")
	}
	verifier, err := newOIDCVerifier(issuer, aud, jwksURL, alg, hd, groupsClaim)
	if err != nil {
		return zero, err
	}
	a := jwtAuth{v: verifier, header: header}
	if a.allow, err = parseRoleSet(allow); err != nil {
		return zero, fmt.Errorf("--allow: %w", err)
	}
	if a.publishers, err = parseRoleSet(publishers); err != nil {
		return zero, fmt.Errorf("--role-publisher: %w", err)
	}
	if a.admins, err = parseRoleSet(admins); err != nil {
		return zero, fmt.Errorf("--role-admin: %w", err)
	}
	return a, nil
}
