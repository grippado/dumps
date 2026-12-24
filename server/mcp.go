package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	mcpPath       = "/mcp"
	mcpTool       = "publish_page"
	mcpLatest     = "2025-11-25"
	maxMCPHTML    = 2 << 20
	maxMCPBody    = 2*maxMCPHTML + (maxMCPThumb+2)/3*4 + smallMCPBody
	smallMCPBody  = 64 << 10
	mcpParseError = -32700
	mcpBadRequest = -32600
	mcpNoMethod   = -32601
	mcpBadParams  = -32602
)

var mcpVersions = map[string]bool{"2025-06-18": true, mcpLatest: true}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpPublishArgs struct {
	Title *string `json:"title"`
	HTML  *string `json:"html"`
	ID    *string `json:"id"`
	Thumb *string `json:"thumbnail_jpeg_base64"`
}

func mcpTools() []any {
	text := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	return []any{map[string]any{
		"name":  mcpTool,
		"title": "Publish page",
		"description": "Publishes one self-contained HTML page and returns its public link. Anyone with the link can open it, with no login, as soon as this returns. " +
			"Use it only when the user asks to publish. A new page stays off the home until an admin lists it. " +
			"The user can choose the id of a new page. If this same user already has a page with that id, it is replaced and the previous content is lost.",
		"inputSchema": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"title", "html"},
			"properties": map[string]any{
				"title":                 text("Page title, 1 to 200 characters."),
				"html":                  text("The complete HTML document, in UTF-8, up to 2 MiB. Inline the CSS, JavaScript and images: no other file can be sent. JavaScript runs, in an isolated origin with no persistent storage."),
				"id":                    text("Optional. The last part of the page link: lowercase letters, digits and hyphens, up to 63 characters. For a new page, pass it when the user asks for a specific id, or leave it out and the server picks one. To update a page, pass its id. An id that belongs to someone else is refused."),
				"thumbnail_jpeg_base64": text("Optional. Cover image of the page for the home card and the link preview: a JPEG in base64, 16:10, ideally 640x400 and under 40 KB (320x200 to 1920x1200, up to 512 KiB). Prefer a screenshot of the rendered page, or a cover made for its theme. Pass only the exact bytes of an image file you produced with a tool; never write base64 from memory. If you cannot produce one, leave it out: the server draws a plain generic cover, and an update keeps the cover it already has. An invalid image refuses the whole call and nothing changes."),
			},
		},
		"outputSchema": map[string]any{
			"type":     "object",
			"required": []string{"id", "url", "bytes"},
			"properties": map[string]any{
				"id":    text("Page id."),
				"url":   text("Public link."),
				"bytes": map[string]any{"type": "integer", "description": "Size of the published page."},
			},
		},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true},
	}}
}

func strictJSON(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("conteúdo depois do JSON")
	}
	return nil
}

func validMCPID(raw json.RawMessage) bool {
	return len(raw) > 0 && (raw[0] == '"' || raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9')
}

func writeMCP(w http.ResponseWriter, status int, id json.RawMessage, result any, rpcErr *mcpError) {
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		out["error"] = rpcErr
	} else {
		out["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(out)
}

func mcpToolError(msg string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": msg}}, "isError": true}
}

func (s *server) serveMCP(w http.ResponseWriter, r *http.Request) {
	who, err := identify(s.mcpAuth, r)
	if err != nil {
		s.logf("negado %s %s: %v", r.Method, r.URL.Path, err)
		reply(w, http.StatusForbidden, "acesso negado")
		return
	}
	who.admin = false
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		reply(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	if o := r.Header.Values("Origin"); len(o) > 0 && (len(o) != 1 || o[0] != s.origin) {
		s.logf("origin recusado %q para %s", o, who.user)
		reply(w, http.StatusForbidden, "origin não aceito")
		return
	}
	if !s.publish.enabled {
		reply(w, http.StatusNotFound, "não encontrado")
		return
	}
	if err := s.checkPublisher(who); err != nil {
		s.fail(w, who.user, "mcp", err)
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		reply(w, http.StatusUnsupportedMediaType, "envie application/json")
		return
	}
	limit := min(s.publish.maxBody, maxMCPBody)
	if r.ContentLength > limit {
		reply(w, http.StatusRequestEntityTooLarge, "corpo grande demais")
		return
	}
	held := false
	if r.ContentLength < 0 || r.ContentLength > smallMCPBody {
		release, ok := s.takeSlot(w)
		if !ok {
			return
		}
		defer release()
		held = true
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.publish.timeout)
	defer cancel()
	rc, ok := s.limitUpload(w, r, limit)
	if !ok {
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, who.user, "mcp", readError(err))
		return
	}
	var req mcpRequest
	if !utf8.Valid(body) || !json.Valid(body) {
		writeMCP(w, http.StatusBadRequest, nil, nil, &mcpError{mcpParseError, "JSON inválido"})
		return
	}
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" {
		writeMCP(w, http.StatusBadRequest, nil, nil, &mcpError{mcpBadRequest, "envie uma mensagem JSON-RPC 2.0 por pedido"})
		return
	}
	body = nil
	if len(req.ID) == 0 || req.Method == "" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if !validMCPID(req.ID) {
		writeMCP(w, http.StatusBadRequest, nil, nil, &mcpError{mcpBadRequest, "id precisa ser texto ou número"})
		return
	}
	switch req.Method {
	case "initialize", "ping", "tools/list", "tools/call":
	default:
		writeMCP(w, http.StatusOK, req.ID, nil, &mcpError{mcpNoMethod, "método não suportado"})
		return
	}
	if v := r.Header.Get("Mcp-Protocol-Version"); req.Method != "initialize" && v != "" && !mcpVersions[v] {
		writeMCP(w, http.StatusBadRequest, req.ID, nil, &mcpError{mcpBadRequest, "versão do protocolo não suportada"})
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		if !mcpVersions[p.ProtocolVersion] {
			p.ProtocolVersion = mcpLatest
		}
		writeMCP(w, http.StatusOK, req.ID, map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "dumps", "title": "dumps", "version": version},
		}, nil)
	case "ping":
		writeMCP(w, http.StatusOK, req.ID, map[string]any{}, nil)
	case "tools/list":
		writeMCP(w, http.StatusOK, req.ID, map[string]any{"tools": mcpTools()}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name != mcpTool {
			writeMCP(w, http.StatusOK, req.ID, nil, &mcpError{mcpBadParams, "ferramenta desconhecida"})
			return
		}
		if !held {
			release, ok := s.trySlot()
			if !ok {
				writeMCP(w, http.StatusOK, req.ID, mcpToolError("publicações demais em andamento; nada foi publicado, tente de novo em instantes"), nil)
				return
			}
			defer release()
		}
		writeMCP(w, http.StatusOK, req.ID, s.mcpPublish(ctx, rc, p.Arguments, who), nil)
	}
}

func (s *server) mcpPublish(ctx context.Context, rc *http.ResponseController, raw json.RawMessage, who principal) map[string]any {
	id, pageURL, size, err := s.publishHTML(ctx, rc, raw, who)
	if err != nil {
		var ae apiError
		if errors.As(err, &ae) {
			return mcpToolError(ae.msg)
		}
		s.logf("falha publish por %s: %v", who.user, err)
		return mcpToolError("falha no servidor; a página pode não ter sido publicada")
	}
	return map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": "Página publicada: " + pageURL}},
		"structuredContent": map[string]any{"id": id, "url": pageURL, "bytes": size},
	}
}

func (s *server) publishHTML(ctx context.Context, rc *http.ResponseController, raw json.RawMessage, who principal) (string, string, int64, error) {
	var args mcpPublishArgs
	if err := strictJSON(raw, &args); err != nil || args.Title == nil || args.HTML == nil {
		return "", "", 0, apiError{http.StatusBadRequest, "argumentos inválidos: envie title e html em texto, id e thumbnail_jpeg_base64 são opcionais, e nenhum outro campo"}
	}
	if strings.TrimSpace(*args.HTML) == "" {
		return "", "", 0, apiError{http.StatusBadRequest, "html vazio"}
	}
	if len(*args.HTML) > maxMCPHTML {
		return "", "", 0, apiError{http.StatusRequestEntityTooLarge, fmt.Sprintf("HTML grande demais para publicar por MCP (máximo %d bytes); use o CLI", maxMCPHTML)}
	}
	fields := &publishFields{Title: *args.Title, TitleExplicit: true, Kind: "file", SourceName: "index.html", Source: "agent"}
	if args.ID != nil {
		if *args.ID == "" {
			return "", "", 0, apiError{http.StatusBadRequest, "id inválido"}
		}
		fields.ID = *args.ID
	}
	if err := validateFields(fields); err != nil {
		return "", "", 0, err
	}
	encoded, hasThumb := "", args.Thumb != nil && strings.TrimSpace(*args.Thumb) != ""
	if hasThumb {
		encoded = *args.Thumb
	} else {
		var err error
		if encoded, hasThumb, err = declaredThumb([]byte(*args.HTML)); err != nil {
			return "", "", 0, err
		}
	}
	var thumb []byte
	if hasThumb {
		var err error
		if thumb, err = decodeThumb(encoded); err != nil {
			return "", "", 0, err
		}
	}
	up, err := s.uploadDir()
	if err != nil {
		return "", "", 0, err
	}
	defer os.RemoveAll(up)
	content := filepath.Join(up, "content")
	if err := os.Mkdir(content, 0o755); err != nil {
		return "", "", 0, err
	}
	if err := os.WriteFile(filepath.Join(content, "index.html"), []byte(*args.HTML), 0o644); err != nil {
		return "", "", 0, err
	}
	if err := normalizeModes(content); err != nil {
		return "", "", 0, err
	}
	if hasThumb {
		if err := os.WriteFile(filepath.Join(up, "thumb.jpg"), thumb, 0o600); err != nil {
			return "", "", 0, err
		}
	}
	return s.finishPublish(ctx, rc, up, fields, hasThumb, who)
}
