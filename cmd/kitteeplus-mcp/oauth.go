package main

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/tls"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"sort"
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

	TokenEndpointAuthMethod string
	AuthMethods             []string
	JWKSURI                 string
	SigningAlg              string
}

type oauthClientMeta struct {
	ClientID                          string   `json:"client_id"`
	ClientName                        string   `json:"client_name"`
	RedirectURIs                      []string `json:"redirect_uris"`
	GrantTypes                        []string `json:"grant_types"`
	ResponseTypes                     []string `json:"response_types"`
	TokenEndpointAuthMethod           string   `json:"token_endpoint_auth_method"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	TokenEndpointAuthSigningAlg       string   `json:"token_endpoint_auth_signing_alg"`
	JWKSURI                           string   `json:"jwks_uri"`
	ClientURI                         string   `json:"client_uri"`
	LogoURI                           string   `json:"logo_uri"`
	TOSURI                            string   `json:"tos_uri"`
	PolicyURI                         string   `json:"policy_uri"`
}

type cidmEntry struct {
	client  *oauthClient
	expires time.Time
}

type jwkEntry struct {
	keys    map[string]crypto.PublicKey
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
	jwksMu            sync.Mutex
	jwks              map[string]jwkEntry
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
		jwks:              map[string]jwkEntry{},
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

func formKeys(r *http.Request) string {
	keys := make([]string, 0, len(r.PostForm))
	for k := range r.PostForm {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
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
		"token_endpoint_auth_methods_supported": []string{"none", "private_key_jwt"},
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
	method := m.TokenEndpointAuthMethod
	if method == "" {
		method = "none"
	}
	if method != "none" && method != "private_key_jwt" {
		return nil, fmt.Errorf("invalid token_endpoint_auth_method")
	}
	if len(m.TokenEndpointAuthMethodsSupported) > 0 && !containsString(m.TokenEndpointAuthMethodsSupported, method) {
		return nil, fmt.Errorf("token_endpoint_auth_method not supported")
	}
	alg := ""
	if method == "private_key_jwt" {
		if m.JWKSURI == "" {
			return nil, fmt.Errorf("missing jwks_uri")
		}
		alg = m.TokenEndpointAuthSigningAlg
		if alg == "" {
			alg = "RS256"
		}
		if !supportedSigningAlg(alg) {
			return nil, fmt.Errorf("unsupported signing alg")
		}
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
	return &oauthClient{
		ID:                      clientID,
		RedirectURIs:            m.RedirectURIs,
		CreatedAt:               time.Now(),
		TokenEndpointAuthMethod: method,
		AuthMethods:             m.TokenEndpointAuthMethodsSupported,
		JWKSURI:                 m.JWKSURI,
		SigningAlg:              alg,
	}, nil
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func supportedSigningAlg(alg string) bool {
	switch alg {
	case "RS256", "PS256", "ES256", "ES384", "ES512":
		return true
	}
	return false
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

func (o *oauthServer) fetchRemoteJSON(ctx context.Context, rawURL string, allowLoopback bool) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.User != nil || u.Fragment != "" || u.Host == "" || u.Path == "" {
		return nil, fmt.Errorf("invalid metadata URL")
	}
	loopback := isLoopbackHost(u.Hostname())
	if u.Scheme != "https" && !(allowLoopback && loopback) {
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
				if allowLoopback && isLoopbackIP(ip) {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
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
		return nil, fmt.Errorf("document too large")
	}
	return body, nil
}

func (o *oauthServer) fetchCIDDocument(ctx context.Context, clientID string) ([]byte, error) {
	return o.fetchRemoteJSON(ctx, clientID, o.allowLoopbackHTTP)
}

func (o *oauthServer) fetchJWKS(ctx context.Context, uri string) ([]byte, error) {
	return o.fetchRemoteJSON(ctx, uri, o.allowLoopbackHTTP)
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
		log.Printf("oauth token grant=%s client_id_len=%d code_len=%d verifier_len=%d assertion_len=%d ct=%s keys=%s",
			val("grant_type"), len(clientID), len(code), len(verifier), len(r.PostForm.Get("client_assertion")),
			r.Header.Get("Content-Type"), formKeys(r))
		client, err := o.resolveClient(clientID)
		if err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "invalid or unknown client")
			return
		}
		if err := o.verifyClientAuth(client, r); err != nil {
			log.Printf("oauth client auth (%s): %v", clientID, err)
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client authentication failed")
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
		client, err := o.resolveClient(clientID)
		if err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "invalid or unknown client")
			return
		}
		if err := o.verifyClientAuth(client, r); err != nil {
			log.Printf("oauth client auth refresh (%s): %v", clientID, err)
			writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client authentication failed")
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

func (o *oauthServer) verifyClientAuth(c *oauthClient, r *http.Request) error {
	method := c.TokenEndpointAuthMethod
	if method == "" || method == "none" {
		return nil
	}
	if method != "private_key_jwt" {
		return fmt.Errorf("unsupported client auth method %q", method)
	}
	if c.JWKSURI == "" {
		return fmt.Errorf("missing jwks_uri")
	}
	if r.PostForm.Get("client_assertion_type") != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
		if containsString(c.AuthMethods, "none") {
			log.Printf("oauth client auth: %s accepted none (no assertion)", c.ID)
			return nil
		}
		return fmt.Errorf("missing client assertion")
	}
	assertion := r.PostForm.Get("client_assertion")
	if assertion == "" {
		if containsString(c.AuthMethods, "none") {
			log.Printf("oauth client auth: %s accepted none (empty assertion)", c.ID)
			return nil
		}
		return fmt.Errorf("missing client assertion")
	}
	return o.verifyClientJWT(c, assertion, o.base(r))
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type jwtClaims struct {
	Iss      string          `json:"iss"`
	Sub      string          `json:"sub"`
	ClientID string          `json:"client_id"`
	Aud      json.RawMessage `json:"aud"`
	Exp      int64           `json:"exp"`
	Iat      int64           `json:"iat"`
	Nbf      int64           `json:"nbf"`
}

type jwkJSON struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (o *oauthServer) jwksFor(ctx context.Context, uri string) (map[string]crypto.PublicKey, error) {
	o.jwksMu.Lock()
	if e, ok := o.jwks[uri]; ok && time.Now().Before(e.expires) {
		keys := e.keys
		o.jwksMu.Unlock()
		return keys, nil
	}
	o.jwksMu.Unlock()

	body, err := o.fetchJWKS(ctx, uri)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("invalid jwks")
	}
	keys := make(map[string]crypto.PublicKey, len(doc.Keys))
	for _, raw := range doc.Keys {
		var k jwkJSON
		if err := json.Unmarshal(raw, &k); err != nil {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		var pub crypto.PublicKey
		switch k.Kty {
		case "RSA":
			n, ok1 := parseJWKInt(k.N)
			e, ok2 := parseJWKInt(k.E)
			if !ok1 || !ok2 || n.Sign() <= 0 || e.Sign() <= 0 || e.BitLen() > 31 {
				continue
			}
			pub = &rsa.PublicKey{N: n, E: int(e.Int64())}
		case "EC":
			x, ok1 := parseJWKInt(k.X)
			y, ok2 := parseJWKInt(k.Y)
			if !ok1 || !ok2 {
				continue
			}
			var curve elliptic.Curve
			switch k.Crv {
			case "P-256":
				curve = elliptic.P256()
			case "P-384":
				curve = elliptic.P384()
			case "P-521":
				curve = elliptic.P521()
			default:
				continue
			}
			pub = &ecdsa.PublicKey{Curve: curve, X: x, Y: y}
		default:
			continue
		}
		if k.Kid == "" {
			continue
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("no usable jwk keys")
	}
	o.jwksMu.Lock()
	o.jwks[uri] = jwkEntry{keys: keys, expires: time.Now().Add(5 * time.Minute)}
	o.jwksMu.Unlock()
	return keys, nil
}

func parseJWKInt(s string) (*big.Int, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return new(big.Int).SetBytes(b), true
}

func (o *oauthServer) verifyClientJWT(c *oauthClient, assertion, issuer string) error {
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		return fmt.Errorf("malformed client assertion")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return fmt.Errorf("bad assertion header encoding")
	}
	var header jwtHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return fmt.Errorf("bad assertion header json")
	}
	alg := header.Alg
	if alg == "" {
		alg = c.SigningAlg
	}
	if alg == "" {
		alg = "RS256"
	}
	if !supportedSigningAlg(alg) {
		return fmt.Errorf("unsupported assertion alg")
	}
	if header.Kid == "" {
		return fmt.Errorf("missing assertion kid")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return fmt.Errorf("bad assertion payload encoding")
	}
	var claims jwtClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return fmt.Errorf("bad assertion payload json")
	}
	if claims.Iss == "" || (claims.Iss != c.ID && claims.Iss != issuer) {
		return fmt.Errorf("bad assertion issuer")
	}
	subOK := claims.Sub == c.ID || (claims.Sub == "" && claims.ClientID == c.ID)
	if !subOK {
		return fmt.Errorf("bad assertion subject")
	}
	if !assertionAudienceValid(claims.Aud, issuer) {
		return fmt.Errorf("bad assertion audience")
	}
	now := time.Now()
	if claims.Exp == 0 || now.After(time.Unix(claims.Exp, 0).Add(60*time.Second)) {
		return fmt.Errorf("assertion expired")
	}
	if claims.Iat != 0 && now.Add(60*time.Second).Before(time.Unix(claims.Iat, 0)) {
		return fmt.Errorf("assertion not yet valid")
	}
	if claims.Nbf != 0 && now.Before(time.Unix(claims.Nbf, 0).Add(-60*time.Second)) {
		return fmt.Errorf("assertion not yet valid")
	}

	keys, err := o.jwksFor(context.Background(), c.JWKSURI)
	if err != nil {
		return err
	}
	pub, ok := keys[header.Kid]
	if !ok {
		o.jwksMu.Lock()
		delete(o.jwks, c.JWKSURI)
		o.jwksMu.Unlock()
		keys, err = o.jwksFor(context.Background(), c.JWKSURI)
		if err != nil {
			return err
		}
		pub, ok = keys[header.Kid]
		if !ok {
			return fmt.Errorf("unknown assertion kid")
		}
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("bad assertion signature encoding")
	}
	var digest []byte
	switch alg {
	case "RS256", "PS256", "ES256":
		sum := sha256.Sum256(signingInput)
		digest = sum[:]
	case "ES384":
		sum := sha512.Sum384(signingInput)
		digest = sum[:]
	case "ES512":
		sum := sha512.Sum512(signingInput)
		digest = sum[:]
	default:
		return fmt.Errorf("unsupported assertion alg")
	}

	ok = false
	switch key := pub.(type) {
	case *rsa.PublicKey:
		switch alg {
		case "RS256":
			ok = rsa.VerifyPKCS1v15(key, crypto.SHA256, digest, sig) == nil
		case "PS256":
			ok = rsa.VerifyPSS(key, crypto.SHA256, digest, sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto}) == nil
		default:
			return fmt.Errorf("unsupported alg for RSA key")
		}
	case *ecdsa.PublicKey:
		asn1Sig, err := ecDSAToASN1(sig, key)
		if err != nil {
			return err
		}
		ok = ecdsa.VerifyASN1(key, digest, asn1Sig)
	default:
		return fmt.Errorf("unsupported assertion key type")
	}
	if !ok {
		return fmt.Errorf("bad assertion signature")
	}
	return nil
}

func ecDSAToASN1(sig []byte, key *ecdsa.PublicKey) ([]byte, error) {
	keyBytes := (key.Curve.Params().BitSize + 7) / 8
	if len(sig) != 2*keyBytes {
		return nil, fmt.Errorf("bad ecdsa signature length")
	}
	r := new(big.Int).SetBytes(sig[:keyBytes])
	s := new(big.Int).SetBytes(sig[keyBytes:])
	return asn1.Marshal(struct {
		R *big.Int
		S *big.Int
	}{r, s})
}

func assertionAudienceValid(raw json.RawMessage, issuer string) bool {
	if len(raw) == 0 {
		return false
	}
	issuer = strings.TrimRight(issuer, "/")
	issuerURL, err := url.Parse(issuer)
	if err != nil {
		return false
	}
	check := func(a string) bool {
		a = strings.TrimRight(a, "/")
		if a == issuer || a == issuer+"/token" {
			return true
		}
		p, err := url.Parse(a)
		if err != nil || p.Scheme == "" || p.Host == "" {
			return false
		}
		return p.Scheme == issuerURL.Scheme && p.Host == issuerURL.Host
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return check(one)
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		for _, a := range many {
			if check(a) {
				return true
			}
		}
	}
	return false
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
