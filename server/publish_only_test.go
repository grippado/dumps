package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func newPublishOnly(t *testing.T) (*server, string) {
	t.Helper()
	s, root := newPubServer(t)
	s.publishOnly = true
	s.guestAuthors = map[string]string{"ana@example.com": "Ana Souza", "bia@example.com": "Bia Lima", "service:um.access": "Um", "service:dois.access": "Dois"}
	for i := range 8 {
		s.guestAuthors[fmt.Sprintf("u%d@example.com", i)] = fmt.Sprintf("Pessoa %d", i)
	}
	return s, root
}

func guestBundle(t *testing.T, html string) []byte {
	t.Helper()
	return makeTar(t, tent{name: "index.html", body: html})
}

func publishAs(t *testing.T, s server, user, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	s.auth = fakeAuth{user}
	return publishOnce(t, &s, basicFields(id), makeTar(t, tent{name: "index.html", body: "<html><body>" + body + "</body></html>"}), nil)
}

func TestPublishOnlyOwnerRepublishes(t *testing.T) {
	s, root := newPublishOnly(t)
	for _, step := range []struct{ user, body string }{{"Ana@Example.com", "um"}, {"ana@example.com", "dois"}} {
		if w := publishAs(t, *s, step.user, "abc", step.body); w.Code != 200 {
			t.Fatalf("%s: %d %s", step.body, w.Code, w.Body.String())
		}
		if m := readManifest(t, root, "abc"); m["owner"] != "ana@example.com" {
			t.Fatalf("owner: %v", m["owner"])
		}
		if html, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", guestFile)); !strings.Contains(string(html), step.body) {
			t.Fatalf("conteúdo não é o de %q", step.body)
		}
	}
}

func TestPublishOnlyRefusesForeignDumps(t *testing.T) {
	cases := map[string]func(t *testing.T, s *server, root string){
		"de outra identidade": func(t *testing.T, s *server, root string) {
			if w := publishAs(t, *s, "bia@example.com", "abc", "da bia"); w.Code != 200 {
				t.Fatal(w.Code)
			}
		},
		"sem owner": func(t *testing.T, s *server, root string) {
			full := *s
			full.publishOnly = false
			if w := publishAs(t, full, "ana@example.com", "abc", "legado"); w.Code != 200 {
				t.Fatal(w.Code)
			}
		},
		"manifest malformado": func(t *testing.T, s *server, root string) {
			os.WriteFile(filepath.Join(root, "dumps-meta", "abc.json"), []byte("{"), 0o644)
		},
		"pasta sem manifest": func(t *testing.T, s *server, root string) {
			os.MkdirAll(filepath.Join(root, "dumps", "abc"), 0o755)
			os.WriteFile(filepath.Join(root, "dumps", "abc", "index.html"), []byte("orfao"), 0o644)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s, root := newPublishOnly(t)
			if w := publishAs(t, *s, "ana@example.com", "outro", "prepara"); w.Code != 200 {
				t.Fatal(w.Code)
			}
			setup(t, s, root)
			before := readTree(t, root)
			w := publishAs(t, *s, "ana@example.com", "abc", "invasor")
			if w.Code != 404 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if after := readTree(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("a recusa alterou a árvore")
			}
		})
	}
}

func TestPublishOnlyRaceOnNewID(t *testing.T) {
	s, root := newPublishOnly(t)
	s.publish.slots = make(chan struct{}, 16)
	codes := make([]int, 8)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = publishAs(t, *s, fmt.Sprintf("u%d@example.com", i), "same", fmt.Sprintf("versao-%d.", i)).Code
		}()
	}
	wg.Wait()
	winner := -1
	for i, c := range codes {
		switch {
		case c == 200 && winner < 0:
			winner = i
		case c != 404:
			t.Fatalf("códigos: %v", codes)
		}
	}
	if winner < 0 {
		t.Fatalf("ninguém publicou: %v", codes)
	}
	if m := readManifest(t, root, "same"); m["owner"] != fmt.Sprintf("u%d@example.com", winner) {
		t.Fatalf("owner %v, vencedor %d", m["owner"], winner)
	}
	if html, _ := os.ReadFile(filepath.Join(root, "dumps", "same", guestFile)); !strings.Contains(string(html), fmt.Sprintf("versao-%d.", winner)) {
		t.Fatal("conteúdo não é o do vencedor")
	}
	noStagingLeft(t, root)
}

func TestPublishOnlyHasNoAdminActions(t *testing.T) {
	for _, action := range []string{"archive", "unarchive", "title", "delete"} {
		t.Run(action, func(t *testing.T) {
			s, root := newPublishOnly(t)
			if w := publishAs(t, *s, "ana@example.com", "abc", "x"); w.Code != 200 {
				t.Fatal(w.Code)
			}
			call := func() int {
				return post(s, apiPrefix+action, strings.NewReader(`{"id":"abc","title":"Novo"}`), "application/json", testOrigin).Code
			}
			before := readTree(t, root)
			if c := call(); c != 404 {
				t.Fatalf("com a flag: %d", c)
			}
			if !reflect.DeepEqual(before, readTree(t, root)) {
				t.Fatal("a recusa alterou a árvore")
			}
			s.publishOnly = false
			if c := call(); c != 200 {
				t.Fatalf("controle sem a flag: %d", c)
			}
		})
	}
}

func TestPublishOnlyServiceTokenOwnsItsDumps(t *testing.T) {
	kp := newKeypair(t, "k1")
	s, root := newPublishOnly(t)
	s.auth = accessAuth{testVerifier(t, kp)}
	send := func(name string) int {
		tok := kp.token(t, func(h, c map[string]any) { delete(c, "email"); c["common_name"] = name })
		b, ct := mpBody(t, basicFields("abc"), guestBundle(t, "<p>oi</p>"), nil)
		r := httptest.NewRequest(http.MethodPost, apiPrefix+"publish", b)
		r.Header.Set("Content-Type", ct)
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Cf-Access-Jwt-Assertion", tok)
		w := httptest.NewRecorder()
		s.ServeHTTP(deadlineWriter{w}, r)
		return w.Code
	}
	for i, want := range []struct {
		name string
		code int
	}{{"um.access", 200}, {"um.access", 200}, {"dois.access", 404}} {
		if c := send(want.name); c != want.code {
			t.Fatalf("passo %d: %d", i, c)
		}
	}
	if m := readManifest(t, root, "abc"); m["owner"] != "service:um.access" {
		t.Fatalf("owner: %v", m["owner"])
	}
}

func TestPublishOnlyServeFlags(t *testing.T) {
	access := []string{"--auth", "access", "--team", "t.example", "--aud", "a"}
	names := filepath.Join(t.TempDir(), "names.json")
	os.WriteFile(names, []byte(`{"ana@example.com":"Ana Souza"}`), 0o600)
	serve := func(parts ...[]string) (int, string) {
		args := []string{"serve", "--guest-authors", names, "--base-url", "https://dumps.example.com", "--origin", "https://admin.example.com", "--root", t.TempDir(), "--listen", busyAddr(t), "--publish-only"}
		for _, p := range parts {
			args = append(args, p...)
		}
		var code int
		out := captureStderr(t, func() { code = run(args) })
		return code, out
	}
	for name, args := range map[string][]string{
		"sem publish": access,
		"com none":    {"--auth", "none", "--publish"},
		"com static":  {"--auth", "none", "--publish", "--static", "--admin-listen", "127.0.0.1:1"},
	} {
		if code, out := serve(args); code != 1 || !strings.Contains(out, "--publish-only") {
			t.Errorf("%s: %d %q", name, code, out)
		}
	}
	if code, out := serve(access, []string{"--publish"}); code != 4 || strings.Contains(out, "--publish-only") {
		t.Errorf("caso feliz recusado na validação: %d %q", code, out)
	}
	if out := captureStdout(t, func() { run([]string{"capabilities"}) }); !strings.Contains(" "+strings.TrimSpace(out)+" ", " publish-only ") {
		t.Fatalf("capabilities: %q", out)
	}
}

func onHome(t *testing.T, root, id string) bool {
	t.Helper()
	html, err := os.ReadFile(filepath.Join(root, "dumps", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(html), `href="/`+id+`/"`)
}

func TestPublishOnlyNewDumpsStartOffTheHome(t *testing.T) {
	hidden := func(v bool) map[string]any {
		f := basicFields("abc")
		f["hidden"] = v
		return f
	}
	for name, tc := range map[string]struct {
		guest    bool
		fields   map[string]any
		archived bool
	}{
		"convidado sem o campo":      {true, basicFields("abc"), true},
		"convidado com false":        {true, hidden(false), true},
		"convidado com true":         {true, hidden(true), true},
		"convidado sem id":           {true, basicFields(""), true},
		"sem a flag, sem o campo":    {false, basicFields("abc"), false},
		"sem a flag, com true":       {false, hidden(true), true},
		"sem a flag, id do servidor": {false, basicFields(""), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newPublishOnly(t)
			s.publishOnly = tc.guest
			w := publishOnce(t, s, tc.fields, guestBundle(t, "<p>oi</p>"), nil)
			if w.Code != 200 {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			id, _ := decode(t, w)["id"].(string)
			if got := readManifest(t, root, id)["archived"]; got != tc.archived {
				t.Fatalf("archived: %v", got)
			}
			if got := onHome(t, root, id); got == tc.archived {
				t.Fatalf("na home: %v", got)
			}
			page := "index.html"
			if tc.guest {
				page = guestFile
			}
			if !exists(filepath.Join(root, "dumps", id, page)) {
				t.Fatal("o link direto precisa continuar no ar")
			}
		})
	}
}

func TestPublishOnlyOwnerReadPublisherKeepsDefault(t *testing.T) {
	s, root := newPubServer(t)
	s.ownerRead = true
	s.auth = userAuth{principal{user: "ana@example.com", publisher: true}}
	if w := ownerPublish(t, s, "abc"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if got := readManifest(t, root, "abc")["archived"]; got != false {
		t.Fatalf("archived: %v", got)
	}
}

func TestPublishOnlyUpdateKeepsVisibility(t *testing.T) {
	s, root := newPublishOnly(t)
	step := func(body string, hide, archived bool) {
		t.Helper()
		f := basicFields("abc")
		f["hidden"] = hide
		w := publishOnce(t, s, f, makeTar(t, tent{name: "index.html", body: "<html><body>" + body + "</body></html>"}), nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d", body, w.Code)
		}
		if html, _ := os.ReadFile(filepath.Join(root, "dumps", "abc", guestFile)); !strings.Contains(string(html), body) {
			t.Fatalf("%s: conteúdo não mudou", body)
		}
		if got := readManifest(t, root, "abc")["archived"]; got != archived {
			t.Fatalf("%s: archived %v", body, got)
		}
		if got := onHome(t, root, "abc"); got == archived {
			t.Fatalf("%s: na home %v", body, got)
		}
	}
	step("novo", false, true)
	step("ainda oculto", false, true)
	if err := s.setField("abc", func(m manifest) { m["archived"] = false }); err != nil {
		t.Fatal(err)
	}
	step("visivel", false, false)
	step("oculto a pedido", true, true)
	if err := s.setField("abc", func(m manifest) { delete(m, "archived") }); err != nil {
		t.Fatal(err)
	}
	step("manifest antigo sem o campo", false, false)
	if err := s.remove("abc", false); err != nil {
		t.Fatal(err)
	}
	step("recriado", false, true)
}
