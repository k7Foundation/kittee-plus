package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Minimal MCP OAuth provider (authorization code + PKCE, DCR) that issues
// Kittee MCP tokens as access tokens. The MCP endpoint accepts those tokens
// (or a static MCP_BEARER_TOKEN) and uses them against the Kittee API.

type oauthClient struct {
	ID           string
	RedirectURIs []string
	CreatedAt    time.Time
}

type oauthClientMeta struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	ClientURI               string   `json:"client_uri"`
	LogoURI                 string   `json:"logo_uri"`
	TOSURI                  string   `json:"tos_uri"`
	PolicyURI               string   `json:"policy_uri"`
}

type cidmEntry struct {
	client  *oauthClient
	expires time.Time
}

type oauthCode struct {
	ClientID        string
	RedirectURI     string
	Challenge       string
	ChallengeMethod string
	AccessToken     string // Kittee MCP token
	ExpiresAt       time.Time
}

type oauthRefresh struct {
	ClientID    string
	AccessToken string
	ExpiresAt   time.Time
}

type oauthServer struct {
	apiBase      string
	httpClient   *http.Client
	staticBearer string
	kitteeToken  string
	publicBase   string

	mu                sync.Mutex
	clients           map[string]*oauthClient
	codes             map[string]*oauthCode
	refreshes         map[string]*oauthRefresh
	validTokens       map[string]time.Time
	cidmMu            sync.Mutex
	cidm              map[string]cidmEntry
	allowLoopbackHTTP bool
}

func newOAuthServer(apiBase string, httpClient *http.Client, staticBearer, kitteeToken, publicBase string, allowLoopbackHTTP bool) *oauthServer {
	return &oauthServer{
		apiBase:           apiBase,
		httpClient:        httpClient,
		staticBearer:      staticBearer,
		kitteeToken:       kitteeToken,
		publicBase:        publicBase,
		clients:           map[string]*oauthClient{},
		codes:             map[string]*oauthCode{},
		refreshes:         map[string]*oauthRefresh{},
		validTokens:       map[string]time.Time{},
		cidm:              map[string]cidmEntry{},
		allowLoopbackHTTP: allowLoopbackHTTP,
	}
}

func (o *oauthServer) base(r *http.Request) string {
	if o.publicBase != "" {
		return strings.TrimRight(o.publicBase, "/")
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		host = h
	}
	return scheme + "://" + host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]any{
		"error":             code,
		"error_description": description,
	})
}

func b64uSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", sum)
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (o *oauthServer) handleProtectedResource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	base := o.base(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 base + "/mcp",
		"authorization_servers":    []string{base},
		"scopes_supported":         []string{"kittee"},
		"bearer_methods_supported": []string{"header"},
	})
}

func (o *oauthServer) handleASMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	base := o.base(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/authorize",
		"token_endpoint":                        base + "/token",
		"registration_endpoint":                 base + "/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"kittee"},
		"client_id_metadata_document_supported": true,
	})
}

type registerRequest struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

func (o *oauthServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	var req registerRequest
	if err := dec.Decode(&req); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if len(req.RedirectURIs) == 0 || len(req.RedirectURIs) > 5 {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "redirect_uris must contain 1-5 URLs")
		return
	}
	for _, ru := range req.RedirectURIs {
		u, err := url.Parse(ru)
		host := u.Hostname()
		if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1"))) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid redirect_uri")
			return
		}
	}
	clientID := randomToken()
	o.mu.Lock()
	o.clients[clientID] = &oauthClient{ID: clientID, RedirectURIs: req.RedirectURIs, CreatedAt: time.Now()}
	o.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  clientID,
		"client_id_issued_at":        time.Now().Unix(),
		"token_endpoint_auth_method": "none",
		"redirect_uris":              req.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"client_name":                req.ClientName,
	})
}

type authorizeRequest struct {
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
}

func authorizeFromValues(values url.Values) authorizeRequest {
	get := func(k string) string { return strings.TrimSpace(values.Get(k)) }
	return authorizeRequest{
		ClientID:            get("client_id"),
		RedirectURI:         get("redirect_uri"),
		ResponseType:        get("response_type"),
		Scope:               get("scope"),
		State:               get("state"),
		CodeChallenge:       get("code_challenge"),
		CodeChallengeMethod: get("code_challenge_method"),
	}
}

func (o *oauthServer) findClient(clientID string) (*oauthClient, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c, ok := o.clients[clientID]
	return c, ok
}

func (o *oauthServer) resolveClient(clientID string) (*oauthClient, error) {
	if c, ok := o.findClient(clientID); ok {
		return c, nil
	}
	if !isCIDDClientID(clientID, o.allowLoopbackHTTP) {
		return nil, fmt.Errorf("invalid_client")
	}
	o.cidmMu.Lock()
	if e, ok := o.cidm[clientID]; ok && time.Now().Before(e.expires) {
		c := e.client
		o.cidmMu.Unlock()
		return c, nil
	}
	o.cidmMu.Unlock()

	c, err := o.loadCIMD(clientID)
	if err != nil {
		log.Printf("cimd resolve %s: %v", clientID, err)
		return nil, fmt.Errorf("invalid_client")
	}
	o.cidmMu.Lock()
	o.cidm[clientID] = cidmEntry{client: c, expires: time.Now().Add(5 * time.Minute)}
	o.cidmMu.Unlock()
	return c, nil
}

func (o *oauthServer) loadCIMD(clientID string) (*oauthClient, error) {
	body, err := o.fetchCIDDocument(context.Background(), clientID)
	if err != nil {
		return nil, err
	}
	return parseCIMDMeta(body, clientID)
}

func parseCIMDMeta(body []byte, clientID string) (*oauthClient, error) {
	var m oauthClientMeta
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("invalid json")
	}
	if m.ClientID != clientID {
		return nil, fmt.Errorf("client_id mismatch")
	}
	if strings.TrimSpace(m.ClientName) == "" || len(m.RedirectURIs) == 0 {
		return nil, fmt.Errorf("missing required fields")
	}
	grants := m.GrantTypes
	if len(grants) == 0 {
		grants = []string{"authorization_code"}
	}
	for _, g := range grants {
		if g != "authorization_code" && g != "refresh_token" {
			return nil, fmt.Errorf("invalid grant_types")
		}
	}
	resp := m.ResponseTypes
	if len(resp) == 0 {
		resp = []string{"code"}
	}
	if len(resp) != 1 || resp[0] != "code" {
		return nil, fmt.Errorf("invalid response_types")
	}
	if m.TokenEndpointAuthMethod != "" && m.TokenEndpointAuthMethod != "none" {
		return nil, fmt.Errorf("invalid token_endpoint_auth_method")
	}
	for _, ru := range m.RedirectURIs {
		if !validCIMDRedirectURI(ru) {
			return nil, fmt.Errorf("invalid redirect_uri")
		}
	}
	for _, u := range []string{m.ClientURI, m.LogoURI, m.TOSURI, m.PolicyURI} {
		if u == "" {
			continue
		}
		p, err := url.Parse(u)
		if err != nil || p.Scheme != "https" {
			return nil, fmt.Errorf("invalid metadata URL")
		}
	}
	return &oauthClient{ID: clientID, RedirectURIs: m.RedirectURIs, CreatedAt: time.Now()}, nil
}

func validCIMDRedirectURI(ru string) bool {
	u, err := url.Parse(ru)
	if err != nil || u.Scheme == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		host := u.Hostname()
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	default:
		// Custom/native app scheme, e.g. com.example.app:/callback
		return strings.Contains(u.Scheme, ".") && u.Host == "" && (u.Opaque != "" || u.Path != "")
	}
}

func isCIDDClientID(s string, allowLoopbackHTTP bool) bool {
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Fragment != "" || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Path != ""
	case "http":
		if !allowLoopbackHTTP {
			return false
		}
		return isLoopbackHost(u.Hostname()) && u.Path != ""
	default:
		return false
	}
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackIP(ip net.IP) bool {
	return ip != nil && ip.IsLoopback()
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
		return true // CGNAT
	}
	return false
}

func (o *oauthServer) fetchCIDDocument(ctx context.Context, clientID string) ([]byte, error) {
	u, err := url.Parse(clientID)
	if err != nil {
		return nil, err
	}
	if u.User != nil || u.Fragment != "" || u.Host == "" || u.Path == "" {
		return nil, fmt.Errorf("invalid client metadata URL")
	}
	loopback := isLoopbackHost(u.Hostname())
	if u.Scheme != "https" && !(o.allowLoopbackHTTP && loopback) {
		return nil, fmt.Errorf("unsupported scheme")
	}
	if u.Scheme == "http" && !loopback {
		return nil, fmt.Errorf("insecure scheme")
	}

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.LookupHost(host)
			if err != nil {
				return nil, err
			}
			for _, raw := range ips {
				ip := net.ParseIP(raw)
				if ip == nil {
					continue
				}
				if o.allowLoopbackHTTP && isLoopbackIP(ip) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				}
				if !isBlockedIP(ip) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				}
			}
			return nil, fmt.Errorf("address blocked")
		},
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 64<<10 {
		return nil, fmt.Errorf("metadata too large")
	}
	return body, nil
}

func (o *oauthServer) validateAuthorize(p authorizeRequest) error {
	if p.ResponseType != "code" {
		return fmt.Errorf("unsupported response_type")
	}
	c, err := o.resolveClient(p.ClientID)
	if err != nil {
		return fmt.Errorf("invalid_client")
	}
	okRedirect := false
	for _, ru := range c.RedirectURIs {
		if ru == p.RedirectURI {
			okRedirect = true
			break
		}
	}
	if !okRedirect {
		return fmt.Errorf("invalid_request: redirect_uri")
	}
	if p.CodeChallenge == "" || p.CodeChallengeMethod != "S256" {
		return fmt.Errorf("invalid_request: PKCE S256 is required")
	}
	return nil
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func renderLogin(w http.ResponseWriter, p authorizeRequest, csrf, errorText string) {
	q := url.Values{}
	q.Set("error", "access_denied")
	if p.State != "" {
		q.Set("state", p.State)
	}
	cancel := p.RedirectURI + "?" + q.Encode()
	hidden := url.Values{
		"client_id":             {p.ClientID},
		"redirect_uri":          {p.RedirectURI},
		"response_type":         {"code"},
		"scope":                 {p.Scope},
		"state":                 {p.State},
		"code_challenge":        {p.CodeChallenge},
		"code_challenge_method": {"S256"},
		"csrf":                  {csrf},
	}
	hiddenHTML := make([]string, 0, len(hidden))
	for k, v := range hidden {
		if v[0] == "" {
			continue
		}
		hiddenHTML = append(hiddenHTML, fmt.Sprintf(`<input type="hidden" name="%s" value="%s">`, html.EscapeString(k), html.EscapeString(v[0])))
	}
	errorBlock := ""
	if errorText != "" {
		errorBlock = fmt.Sprintf(`<p class="error">%s</p>`, html.EscapeString(errorText))
	}
	page := `<!doctype html>
<html lang="ru"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Вход в Kittee Plus</title>
<style>
body{font-family:system-ui,sans-serif;background:#111;color:#eee;display:grid;place-items:center;min-height:100vh;margin:0}
form{background:#1b1b1f;padding:24px;border-radius:14px;width:min(360px,90vw);display:grid;gap:12px}
input,button{font:inherit;padding:10px 12px;border-radius:9px;border:0}
input{background:#2a2a2e;color:#eee;border:1px solid #444}
button{background:#5b8def;color:#fff;font-weight:600;cursor:pointer}
.error{color:#ff9b9b;font-size:14px}
a{color:#9dbfff}
</style></head><body>
<form method="post" action="/authorize">
  <h1 style="margin:0 0 4px;font-size:20px">Kittee Plus</h1>
  <p style="margin:0 0 8px;font-size:14px;color:#aaa">Вход для подключения MCP-клиента</p>
  __ERROR__
  __HIDDEN__
  <input name="identifier" placeholder="Логин или email" autocomplete="username" required>
  <input name="password" type="password" placeholder="Пароль" autocomplete="current-password" required>
  <button type="submit">Войти и разрешить</button>
  <a href="__CANCEL__">Отмена</a>
</form>
</body></html>`
	page = strings.ReplaceAll(page, "__ERROR__", errorBlock)
	page = strings.ReplaceAll(page, "__HIDDEN__", strings.Join(hiddenHTML, "\n  "))
	page = strings.ReplaceAll(page, "__CANCEL__", html.EscapeString(cancel))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, page)
}

func (o *oauthServer) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		p := authorizeFromValues(r.URL.Query())
		if err := o.validateAuthorize(p); err != nil {
			http.Error(w, "invalid authorization request: "+err.Error(), http.StatusBadRequest)
			return
		}
		csrf := randomToken()
		http.SetCookie(w, &http.Cookie{
			Name: "oauth_csrf", Value: csrf, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r), MaxAge: 900,
		})
		renderLogin(w, p, csrf, "")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie("oauth_csrf")
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Error(w, "invalid csrf", http.StatusBadRequest)
		return
	}
	p := authorizeFromValues(r.PostForm)
	if err := o.validateAuthorize(p); err != nil {
		http.Error(w, "invalid authorization request: "+err.Error(), http.StatusBadRequest)
		return
	}
	identifier := strings.TrimSpace(r.PostForm.Get("identifier"))
	password := r.PostForm.Get("password")
	if identifier == "" || password == "" {
		renderLogin(w, p, cookie.Value, "Введите логин/email и пароль")
		return
	}

	loginClient := &apiClient{baseURL: o.apiBase, http: o.httpClient}
	resp, err := loginClient.request("POST", "/api/v1/login", map[string]string{
		"identifier": identifier,
		"password":   password,
	})
	if err != nil {
		log.Printf("oauth login: %v", err)
		renderLogin(w, p, cookie.Value, "Не удалось войти; проверьте данные и попробуйте снова")
		return
	}
	loginMap, ok := resp.(map[string]any)
	if !ok {
		renderLogin(w, p, cookie.Value, "Неожиданный ответ сервера")
		return
	}
	sessionToken, _ := loginMap["token"].(string)
	if sessionToken == "" {
		renderLogin(w, p, cookie.Value, "Не удалось получить сессию")
		return
	}
	mcpClient := &apiClient{baseURL: o.apiBase, token: sessionToken, http: o.httpClient}
	resp2, err := mcpClient.request("POST", "/api/v1/mcp/tokens", map[string]string{"name": "OAuth MCP"})
	if err != nil {
		log.Printf("oauth create token: %v", err)
		renderLogin(w, p, cookie.Value, "Не удалось создать MCP-токен")
		return
	}
	mcpMap, ok := resp2.(map[string]any)
	if !ok {
		renderLogin(w, p, cookie.Value, "Неожиданный ответ при создании токена")
		return
	}
	kitteeToken, _ := mcpMap["token"].(string)
	if kitteeToken == "" {
		renderLogin(w, p, cookie.Value, "Не удалось создать MCP-токен")
		return
	}

	code := randomToken()
	o.mu.Lock()
	o.codes[code] = &oauthCode{
		ClientID:        p.ClientID,
		RedirectURI:     p.RedirectURI,
		Challenge:       p.CodeChallenge,
		ChallengeMethod: p.CodeChallengeMethod,
		AccessToken:     kitteeToken,
		ExpiresAt:       time.Now().Add(60 * time.Second),
	}
	o.mu.Unlock()

	q := url.Values{}
	q.Set("code", code)
	if p.State != "" {
		q.Set("state", p.State)
	}
	http.Redirect(w, r, p.RedirectURI+"?"+q.Encode(), http.StatusFound)
}

func (o *oauthServer) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid form")
		return
	}
	val := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }

	switch val("grant_type") {
	case "authorization_code":
		clientID, code, verifier := val("client_id"), val("code"), val("code_verifier")
		if clientID == "" || code == "" || verifier == "" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "client_id, code and code_verifier are required")
			return
		}
		o.mu.Lock()
		rec := o.codes[code]
		if rec != nil {
			delete(o.codes, code)
		}
		o.mu.Unlock()
		if rec == nil || time.Now().After(rec.ExpiresAt) || rec.ClientID != clientID {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "invalid or expired code")
			return
		}
		if subtle.ConstantTimeCompare([]byte(b64uSHA256(verifier)), []byte(rec.Challenge)) != 1 {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
			return
		}
		refresh := randomToken()
		o.mu.Lock()
		o.refreshes[refresh] = &oauthRefresh{ClientID: clientID, AccessToken: rec.AccessToken, ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}
		o.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token":  rec.AccessToken,
			"token_type":    "Bearer",
			"expires_in":    31536000,
			"scope":         "kittee",
			"refresh_token": refresh,
		})
	case "refresh_token":
		refresh, clientID := val("refresh_token"), val("client_id")
		if refresh == "" || clientID == "" {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "refresh_token and client_id are required")
			return
		}
		o.mu.Lock()
		rec := o.refreshes[refresh]
		if rec != nil {
			delete(o.refreshes, refresh)
		}
		o.mu.Unlock()
		if rec == nil || time.Now().After(rec.ExpiresAt) || rec.ClientID != clientID {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "invalid refresh token")
			return
		}
		refresh2 := randomToken()
		o.mu.Lock()
		o.refreshes[refresh2] = &oauthRefresh{ClientID: clientID, AccessToken: rec.AccessToken, ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}
		o.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token":  rec.AccessToken,
			"token_type":    "Bearer",
			"expires_in":    31536000,
			"scope":         "kittee",
			"refresh_token": refresh2,
		})
	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "")
	}
}

// validKitteeToken checks a bearer token against the Kittee API (/api/v1/me)
// and caches the result briefly.
func (o *oauthServer) validKitteeToken(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	h := hashToken(token)
	o.mu.Lock()
	if exp, ok := o.validTokens[h]; ok && exp.After(time.Now()) {
		o.mu.Unlock()
		return true
	}
	o.mu.Unlock()

	client := &apiClient{baseURL: o.apiBase, token: token, http: o.httpClient}
	if _, err := client.request("GET", "/api/v1/me", nil); err != nil {
		return false
	}
	o.mu.Lock()
	o.validTokens[h] = time.Now().Add(5 * time.Minute)
	o.mu.Unlock()
	return true
}
