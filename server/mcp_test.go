package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testMCPAud = "aud-do-mcp"

func newMCP(t *testing.T) (*server, string) {
	t.Helper()
	s, root := newPublishOnly(t)
	s.mcpAuth = fakeAuth{"ana@example.com"}
	return s, root
}

func mcpDo(s *server, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(deadlineWriter{w}, r)
	return w
}

func rpc(method string, params any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	return string(b)
}

func toolCall(args any) string {
	return rpc("tools/call", map[string]any{"name": mcpTool, "arguments": args})
}

type mcpReply struct {
	ID     any `json:"id"`
	Result struct {
		ProtocolVersion   string                        `json:"protocolVersion"`
		Tools             []map[string]any              `json:"tools"`
		IsError           bool                          `json:"isError"`
		Content           []struct{ Type, Text string } `json:"content"`
		StructuredContent map[string]any                `json:"structuredContent"`
	} `json:"result"`
	Error *mcpError `json:"error"`
}

func mcpRead(t *testing.T, w *httptest.ResponseRecorder) mcpReply {
	t.Helper()
	var out mcpReply
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s: %v", w.Code, w.Body.String(), err)
	}
	return out
}

func mcpPublished(t *testing.T, s *server, args map[string]any) string {
	t.Helper()
	w := mcpDo(s, toolCall(args), nil)
	out := mcpRead(t, w)
	if w.Code != 200 || out.Error != nil || out.Result.IsError {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	id, _ := out.Result.StructuredContent["id"].(string)
	return id
}

func TestMCPPublishesAGuestPage(t *testing.T) {
	s, root := newMCP(t)
	w := mcpDo(s, toolCall(map[string]any{"title": "Minha página", "html": "<p>olá</p><script>let a = 1 < 2</script>"}), nil)
	out := mcpRead(t, w)
	id, _ := out.Result.StructuredContent["id"].(string)
	link := testBase + "/" + id + "/"
	if w.Code != 200 || !idRe.MatchString(id) || out.Result.StructuredContent["url"] != link || len(out.Result.Content) != 1 || !strings.Contains(out.Result.Content[0].Text, link) || out.ID != float64(7) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "ana@") {
		t.Fatal("a identidade vazou na resposta")
	}
	files, err := os.ReadDir(filepath.Join(root, "dumps", id))
	if err != nil || len(files) != 1 || files[0].Name() != guestFile {
		t.Fatalf("%v %v", files, err)
	}
	page := guestPage(t, root, id, guestFile)
	if !strings.HasSuffix(page, "<p>olá</p><script>let a = 1 < 2</script>") || !strings.Contains(page, `\"name\": \"Ana Souza\"`) || strings.Contains(page, "ana@example.com") {
		t.Fatal(page)
	}
	m := readManifest(t, root, id)
	if m["owner"] != "ana@example.com" || m["archived"] != true || m["source"] != "agent" || m["title"] != "Minha página" || m["entry"] != guestFile {
		t.Fatalf("%v", m)
	}
	if onHome(t, root, id) {
		t.Fatal("a página nova não devia estar na home")
	}
	noStagingLeft(t, root)
}

func TestMCPLargePageWithScriptKeepsEveryByte(t *testing.T) {
	s, root := newMCP(t)
	html := "<!doctype html><script>const x = `\"\\\u2028<>&é😀`;\n" + strings.Repeat("console.log(\"<b>\\\\</b>\");\n", 80000) + "</script>"
	if len(html) < 1900<<10 {
		t.Fatal(len(html))
	}
	id := mcpPublished(t, s, map[string]any{"title": "Grande", "html": html})
	if !strings.HasSuffix(guestPage(t, root, id, guestFile), html) {
		t.Fatal("o conteúdo mudou no caminho")
	}
}

func TestMCPCredentialsDoNotCross(t *testing.T) {
	kp := newKeypair(t, "k1")
	s, root := newMCP(t)
	mcpV := testVerifier(t, kp)
	mcpV.aud = testMCPAud
	s.auth, s.mcpAuth = accessAuth{testVerifier(t, kp)}, accessAuth{mcpV}
	tok := func(aud string) string {
		return kp.token(t, func(h, c map[string]any) { c["aud"], c["email"] = []string{aud}, "ana@example.com" })
	}
	viaMCP := func(aud, id string) int {
		return mcpDo(s, toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "id": id}), map[string]string{"Cf-Access-Jwt-Assertion": tok(aud)}).Code
	}
	viaAPI := func(aud, id string) int {
		b, ct := mpBody(t, basicFields(id), guestBundle(t, "<p>x</p>"), nil)
		r := httptest.NewRequest(http.MethodPost, apiPrefix+"publish", b)
		r.Header.Set("Content-Type", ct)
		r.Header.Set("Origin", testOrigin)
		r.Header.Set("Cf-Access-Jwt-Assertion", tok(aud))
		w := httptest.NewRecorder()
		s.ServeHTTP(deadlineWriter{w}, r)
		return w.Code
	}
	if c := viaMCP(testAud, "a"); c != 403 {
		t.Errorf("credencial da API no /mcp: %d", c)
	}
	if c := viaAPI(testMCPAud, "b"); c != 403 {
		t.Errorf("credencial do MCP na API: %d", c)
	}
	if exists(filepath.Join(root, "dumps", "a")) || exists(filepath.Join(root, "dumps", "b")) {
		t.Error("a credencial trocada publicou")
	}
	if c := viaMCP(testMCPAud, "c"); c != 200 {
		t.Errorf("controle do /mcp: %d", c)
	}
	if c := viaAPI(testAud, "d"); c != 200 {
		t.Errorf("controle da API: %d", c)
	}
	if !exists(filepath.Join(root, "dumps", "c")) || !exists(filepath.Join(root, "dumps", "d")) {
		t.Error("os controles deviam publicar")
	}
	if c := mcpDo(s, rpc("tools/list", nil), nil).Code; c != 403 {
		t.Errorf("sem credencial: %d", c)
	}
}

func TestMCPOwnership(t *testing.T) {
	s, root := newMCP(t)
	args := func(body string) map[string]any {
		return map[string]any{"title": "T " + body, "html": "<p>" + body + "</p>", "id": "abc"}
	}
	mcpPublished(t, s, args("um"))
	mcpPublished(t, s, args("dois"))
	if p := guestPage(t, root, "abc", guestFile); !strings.HasSuffix(p, "<p>dois</p>") {
		t.Fatal(p)
	}
	if m := readManifest(t, root, "abc"); m["title"] != "T dois" {
		t.Fatalf("%v", m["title"])
	}
	before := readTree(t, root)
	s.mcpAuth = fakeAuth{"bia@example.com"}
	if out := mcpRead(t, mcpDo(s, toolCall(args("invasora")), nil)); !out.Result.IsError || out.Result.Content[0].Text != "não encontrado" {
		t.Fatalf("%+v", out)
	}
	if !reflect.DeepEqual(before, readTree(t, root)) {
		t.Fatal("a recusa alterou a árvore")
	}
	if w := publishAs(t, *s, "ana@example.com", "abc", "pela api"); w.Code != 200 {
		t.Fatalf("a mesma identidade pela API: %d", w.Code)
	}
}

func TestMCPToolErrorsChangeNothing(t *testing.T) {
	cases := map[string]string{
		"sem html":         toolCall(map[string]any{"title": "x"}),
		"sem título":       toolCall(map[string]any{"html": "<p>x</p>"}),
		"html vazio":       toolCall(map[string]any{"title": "x", "html": " \n"}),
		"html não é texto": toolCall(map[string]any{"title": "x", "html": 1}),
		"título em branco": toolCall(map[string]any{"title": " ", "html": "<p>x</p>"}),
		"id com caminho":   toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "id": "../abc"}),
		"id vazio":         toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "id": ""}),
		"autor escolhido":  toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "authors": []any{map[string]any{"name": "Dono"}}}),
		"dono escolhido":   toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "owner": "bia@example.com"}),
		"byte nulo":        toolCall(map[string]any{"title": "x", "html": "<p>\x00</p>"}),
		"grande demais":    toolCall(map[string]any{"title": "x", "html": strings.Repeat("a", maxMCPHTML+1)}),
		"sem argumentos":   rpc("tools/call", map[string]any{"name": mcpTool}),
	}
	s, root := newMCP(t)
	mcpPublished(t, s, map[string]any{"title": "antes", "html": "<p>antes</p>", "id": "abc"})
	before := readTree(t, root)
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			w := mcpDo(s, body, nil)
			out := mcpRead(t, w)
			if w.Code != 200 || !out.Result.IsError || out.Error != nil || len(out.Result.Content) != 1 || out.Result.Content[0].Text == "" {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if !reflect.DeepEqual(before, readTree(t, root)) {
				t.Fatal("a recusa alterou a árvore")
			}
		})
	}
}

func TestMCPGates(t *testing.T) {
	list := rpc("tools/list", nil)
	for name, tc := range map[string]struct {
		set  func(s *server)
		hdr  map[string]string
		body string
		code int
	}{
		"controle":                   {nil, nil, list, 200},
		"origin igual":               {nil, map[string]string{"Origin": testOrigin}, list, 200},
		"origin de outro site":       {nil, map[string]string{"Origin": "https://evil.example"}, list, 403},
		"origin dos dumps":           {nil, map[string]string{"Origin": testBase}, list, 403},
		"origin nulo":                {nil, map[string]string{"Origin": "null"}, list, 403},
		"formulário":                 {nil, map[string]string{"Content-Type": "text/plain"}, list, 415},
		"identidade sem nome":        {func(s *server) { s.mcpAuth = fakeAuth{"eva@example.com"} }, nil, list, 403},
		"identidade vazia":           {func(s *server) { s.mcpAuth = fakeAuth{""} }, nil, list, 403},
		"mcp desligado":              {func(s *server) { s.mcpAuth = nil }, nil, list, 404},
		"corpo acima do teto":        {nil, nil, strings.Repeat(" ", maxMCPBody+1), 413},
		"json inválido":              {nil, nil, "{", 400},
		"utf-8 inválido":             {nil, nil, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\",\"x\":\"\xff\"}", 400},
		"lote":                       {nil, nil, "[" + list + "]", 400},
		"id nulo":                    {nil, nil, `{"jsonrpc":"2.0","id":null,"method":"ping"}`, 400},
		"versão desconhecida":        {nil, map[string]string{"Mcp-Protocol-Version": "2020-01-01"}, list, 400},
		"versão conhecida":           {nil, map[string]string{"Mcp-Protocol-Version": "2025-06-18"}, list, 200},
		"vagas cheias, pedido leve":  {func(s *server) { s.publish.slots = make(chan struct{}) }, nil, list, 200},
		"vagas cheias, corpo pesado": {func(s *server) { s.publish.slots = make(chan struct{}) }, nil, list + strings.Repeat(" ", smallMCPBody), 503},
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newMCP(t)
			if tc.set != nil {
				tc.set(s)
			}
			before := readTree(t, root)
			w := mcpDo(s, tc.body, tc.hdr)
			if w.Code != tc.code || strings.Contains(w.Body.String(), "@example.com") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if !reflect.DeepEqual(before, readTree(t, root)) {
				t.Fatal("o pedido alterou a árvore")
			}
		})
	}
	s, _ := newMCP(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		w := httptest.NewRecorder()
		s.ServeHTTP(deadlineWriter{w}, httptest.NewRequest(method, mcpPath, nil))
		if w.Code != 405 || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s: %d", method, w.Code)
		}
	}
	for _, p := range []string{"/mcp/", "/mcp/x", "/MCP", "/mcpx", "/"} {
		if w := post(s, p, strings.NewReader(list), "application/json", testOrigin); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if w := post(s, apiPrefix+"archive", strings.NewReader(`{"id":"abc"}`), "application/json", testOrigin); w.Code != 404 {
		t.Errorf("archive: %d", w.Code)
	}
}

func TestMCPProtocol(t *testing.T) {
	s, root := newMCP(t)
	for ask, want := range map[string]string{"2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2099-01-01": mcpLatest, "": mcpLatest} {
		out := mcpRead(t, mcpDo(s, rpc("initialize", map[string]any{"protocolVersion": ask}), nil))
		if out.Result.ProtocolVersion != want {
			t.Errorf("%q: %q", ask, out.Result.ProtocolVersion)
		}
	}
	for _, m := range []string{"server/discover", "resources/list", "resources/templates/list", "prompts/list"} {
		w := mcpDo(s, rpc(m, nil), map[string]string{"Mcp-Protocol-Version": "2026-07-28"})
		if out := mcpRead(t, w); w.Code != 200 || out.Error == nil || out.Error.Code != mcpNoMethod {
			t.Errorf("%s: %d %s", m, w.Code, w.Body.String())
		}
	}
	if out := mcpRead(t, mcpDo(s, rpc("tools/call", map[string]any{"name": "delete_page", "arguments": map[string]any{"id": "abc"}}), nil)); out.Error == nil || out.Error.Code != mcpBadParams {
		t.Errorf("%+v", out)
	}
	tools := mcpRead(t, mcpDo(s, rpc("tools/list", nil), nil)).Result.Tools
	if len(tools) != 1 || tools[0]["name"] != mcpTool {
		t.Fatalf("%v", tools)
	}
	schema, _ := tools[0]["inputSchema"].(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	if schema["additionalProperties"] != false || len(props) != 4 || !reflect.DeepEqual(schema["required"], []any{"title", "html"}) {
		t.Fatalf("%v", schema)
	}
	if w := mcpDo(s, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil); w.Code != 202 || w.Body.Len() != 0 {
		t.Errorf("notificação: %d %q", w.Code, w.Body.String())
	}
	silent := `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"publish_page","arguments":{"title":"x","html":"<p>x</p>","id":"abc"}}}`
	if w := mcpDo(s, silent, nil); w.Code != 202 || exists(filepath.Join(root, "dumps", "abc")) {
		t.Errorf("notificação não pode publicar: %d", w.Code)
	}
}

func TestMCPFullSlotsAndDuplicateOrigin(t *testing.T) {
	s, root := newMCP(t)
	slots := s.publish.slots
	s.publish.slots = make(chan struct{})
	call := toolCall(map[string]any{"title": "x", "html": "<p>x</p>", "id": "abc"})
	if w := mcpDo(s, call, nil); w.Code != 200 || !mcpRead(t, w).Result.IsError || exists(filepath.Join(root, "dumps", "abc")) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	s.publish.slots = slots
	for range cap(slots) + 1 {
		mcpPublished(t, s, map[string]any{"title": "x", "html": "<p>x</p>", "id": "abc"})
	}
	if len(slots) != 0 {
		t.Fatalf("vagas presas: %d", len(slots))
	}
	r := httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(call))
	r.Header.Set("Content-Type", "application/json")
	r.Header["Origin"] = []string{testOrigin, "https://evil.example"}
	w := httptest.NewRecorder()
	s.ServeHTTP(deadlineWriter{w}, r)
	if w.Code != 403 {
		t.Fatalf("origin repetido: %d", w.Code)
	}
}

func TestMCPEscapedPageFitsTheBody(t *testing.T) {
	s, root := newMCP(t)
	html := "<p>" + strings.Repeat("\"\n", (maxMCPHTML-3)/2)
	id := mcpPublished(t, s, map[string]any{"title": "x", "html": html})
	if !strings.HasSuffix(guestPage(t, root, id, guestFile), html) {
		t.Fatal("o conteúdo mudou")
	}
}

func TestMCPNeedsDeadlineSupport(t *testing.T) {
	s, _ := newMCP(t)
	r := httptest.NewRequest(http.MethodPost, mcpPath, strings.NewReader(rpc("ping", nil)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatal(w.Code)
	}
}

func TestMCPSlowUploadOutlivesTheReadTimeout(t *testing.T) {
	s, root := newMCP(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: s, ReadTimeout: 300 * time.Millisecond, WriteTimeout: 300 * time.Millisecond}
	go srv.Serve(ln)
	defer srv.Shutdown(context.Background())
	body := []byte(toolCall(map[string]any{"title": "x", "html": "<p>" + strings.Repeat("lento ", 20000) + "</p>", "id": "abc"}))
	pr, pw := io.Pipe()
	go func() {
		for i := range 6 {
			pw.Write(body[i*len(body)/6 : (i+1)*len(body)/6])
			time.Sleep(150 * time.Millisecond)
		}
		pw.Close()
	}()
	res, err := http.Post(fmt.Sprintf("http://%s%s", ln.Addr(), mcpPath), "application/json", pr)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || bytes.Contains(out, []byte("isError")) || !exists(filepath.Join(root, "dumps", "abc", guestFile)) {
		t.Fatalf("%d %s", res.StatusCode, out)
	}
}

func TestMCPServeFlags(t *testing.T) {
	names := filepath.Join(t.TempDir(), "names.json")
	os.WriteFile(names, []byte(`{"ana@example.com":"Ana Souza"}`), 0o600)
	serve := func(args ...string) (int, string) {
		base := []string{"serve", "--base-url", "https://dumps.example.com", "--origin", "https://admin.example.com", "--root", t.TempDir(), "--listen", busyAddr(t), "--publish", "--mcp-aud", "m"}
		var code int
		out := captureStderr(t, func() { code = run(append(base, args...)) })
		return code, out
	}
	access := []string{"--auth", "access", "--team", "t.example"}
	guest := []string{"--publish-only", "--guest-authors", names}
	for name, args := range map[string][]string{
		"sem publish-only": append(access, "--aud", "a"),
		"mesmo aud":        append(append(access[:4:4], "--aud", "m"), guest...),
		"com tailscale":    append([]string{"--auth", "tailscale"}, guest...),
	} {
		if code, out := serve(args...); code != 1 || !strings.Contains(out, "--mcp-aud") {
			t.Errorf("%s: %d %q", name, code, out)
		}
	}
	if code, out := serve(append(append(access[:4:4], "--aud", "a"), guest...)...); code != 4 || strings.Contains(out, "--mcp-aud") {
		t.Errorf("caso feliz recusado na validação: %d %q", code, out)
	}
	if out := captureStdout(t, func() { run([]string{"capabilities"}) }); !strings.Contains(" "+strings.TrimSpace(out)+" ", " mcp-publish ") {
		t.Fatalf("capabilities: %q", out)
	}
}
