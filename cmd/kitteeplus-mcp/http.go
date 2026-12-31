package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
)

// httpMCP implements the Streamable HTTP transport (JSON responses; SSE is not
// exposed) for the MCP tools. Clients initialize, send JSON-RPC over POST and
// may terminate the session with DELETE.
type httpMCP struct {
	client   *apiClient
	mu       sync.Mutex
	sessions map[string]struct{}
	bearer   string
	oauth    *oauthServer
}

func newHTTPMCP(client *apiClient, bearer string) *httpMCP {
	h := &httpMCP{
		client:   client,
		sessions: make(map[string]struct{}),
		bearer:   strings.TrimSpace(bearer),
	}
	h.oauth = newOAuthServer(client.baseURL, client.http, h.bearer, client.token, os.Getenv("MCP_PUBLIC_BASE_URL"), os.Getenv("MCP_CIMD_ALLOW_LOOPBACK_HTTP") == "1")
	return h
}

func (h *httpMCP) newSession() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		log.Printf("mcp session id: %v", err)
		return ""
	}
	id := hex.EncodeToString(b)
	h.mu.Lock()
	h.sessions[id] = struct{}{}
	h.mu.Unlock()
	return id
}

func (h *httpMCP) validSession(id string) bool {
	if id == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.sessions[id]
	return ok
}

func (h *httpMCP) deleteSession(id string) {
	if id == "" {
		return
	}
	h.mu.Lock()
	delete(h.sessions, id)
	h.mu.Unlock()
}

func (h *httpMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/mcp", "/mcp/":
		h.handleMCP(w, r)
	case "/authorize":
		h.oauth.handleAuthorize(w, r)
	case "/token":
		h.oauth.handleToken(w, r)
	case "/register":
		h.oauth.handleRegister(w, r)
	case "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp":
		h.oauth.handleProtectedResource(w, r)
	case "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration",
		"/.well-known/oauth-authorization-server/mcp", "/.well-known/openid-configuration/mcp":
		h.oauth.handleASMetadata(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *httpMCP) resolveAPIToken(r *http.Request) (string, bool) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if token == "" {
		return "", false
	}
	if h.oauth.staticBearer != "" && subtle.ConstantTimeCompare([]byte(token), []byte(h.oauth.staticBearer)) == 1 {
		return h.oauth.kitteeToken, true
	}
	if h.oauth.validKitteeToken(r.Context(), token) {
		return token, true
	}
	return "", false
}

func (h *httpMCP) handleMCP(w http.ResponseWriter, r *http.Request) {
	apiToken, ok := h.resolveAPIToken(r)
	if !ok {
		base := h.oauth.base(r)
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource", scope="kittee"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	client := h.client.withToken(apiToken)

	switch r.Method {
	case http.MethodPost:
		h.handlePost(w, r, client)
	case http.MethodDelete:
		h.deleteSession(r.Header.Get("Mcp-Session-Id"))
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet, http.MethodHead:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "SSE streams are not supported; use POST JSON-RPC", http.StatusMethodNotAllowed)
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func parseBearer(v string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(v, prefix) {
		return "", false
	}
	tok := strings.TrimSpace(strings.TrimPrefix(v, prefix))
	return tok, tok != ""
}

func (h *httpMCP) handlePost(w http.ResponseWriter, r *http.Request, client *apiClient) {
	w.Header().Set("Cache-Control", "no-store")
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))

	var req rpcRequest
	if err := dec.Decode(&req); err != nil {
		writeRPC(w, http.StatusBadRequest, json.RawMessage("null"), nil, &rpcError{Code: -32700, Message: "parse error"})
		return
	}
	// The client sends one request per call; reject batches.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeRPC(w, http.StatusBadRequest, json.RawMessage("null"), nil, &rpcError{Code: -32600, Message: "batch requests are not supported"})
		return
	}

	if req.Method == "initialize" {
		if id := h.newSession(); id != "" {
			w.Header().Set("Mcp-Session-Id", id)
		}
		result, rerr, _ := h.client.handleRPC(req)
		writeRPC(w, http.StatusOK, req.ID, result, rerr)
		return
	}

	if len(req.ID) == 0 {
		// JSON-RPC notification (e.g. notifications/initialized).
		w.WriteHeader(http.StatusAccepted)
		return
	}

	sessionID := r.Header.Get("Mcp-Session-Id")
	if sessionID != "" && !h.validSession(sessionID) {
		writeRPC(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: -32600, Message: "invalid or unknown session"})
		return
	}
	if sessionID != "" {
		w.Header().Set("Mcp-Session-Id", sessionID)
	}

	result, rerr, notification := client.handleRPC(req)
	if notification {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeRPC(w, http.StatusOK, req.ID, result, rerr)
}

func writeRPC(w http.ResponseWriter, status int, id json.RawMessage, result any, rerr *rpcError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: rerr})
}
