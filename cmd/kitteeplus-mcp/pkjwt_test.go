package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func pkJWTSetup(t *testing.T, methods ...string) (*oauthServer, *rsa.PrivateKey, string, string, string) {
	t.Helper()
	if len(methods) == 0 {
		methods = []string{"private_key_jwt"}
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks, err := json.Marshal(map[string]any{
		"keys": []any{map[string]any{
			"kty": "RSA",
			"kid": "k1",
			"use": "sig",
			"alg": "RS256",
			"n":   base64.RawURLEncoding.EncodeToString(priv.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString([]byte{byte(priv.PublicKey.E >> 24), byte(priv.PublicKey.E >> 16), byte(priv.PublicKey.E >> 8), byte(priv.PublicKey.E)}),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	})
	mux.HandleFunc("/client.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"client_id":                             "http://" + r.Host + r.URL.Path,
			"client_name":                           "PKCE Test Client",
			"redirect_uris":                         []string{"http://127.0.0.1:9999/callback"},
			"grant_types":                           []string{"authorization_code", "refresh_token"},
			"response_types":                        []string{"code"},
			"token_endpoint_auth_method":            "private_key_jwt",
			"token_endpoint_auth_methods_supported": methods,
			"token_endpoint_auth_signing_alg":       "RS256",
			"jwks_uri":                              "http://" + r.Host + "/jwks.json",
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	clientID := srv.URL + "/client.json"
	o := newOAuthServer("http://127.0.0.1:1", &http.Client{Timeout: time.Second}, "", "", "", true)
	return o, priv, clientID, srv.URL + "/callback", ""
}

func pkJWTAssertionWith(t *testing.T, priv *rsa.PrivateKey, iss, sub, audience string) string {
	t.Helper()
	header := map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"}
	now := time.Now()
	payload := map[string]any{
		"iss": iss,
		"sub": sub,
		"aud": audience,
		"iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
	}
	hb, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func pkJWTAssertion(t *testing.T, priv *rsa.PrivateKey, clientID, audience string) string {
	t.Helper()
	return pkJWTAssertionWith(t, priv, clientID, clientID, audience)
}

func pkJWTIssueCode(o *oauthServer, clientID, redirect, verifier string) string {
	code := "code-" + randomToken()
	o.codes[code] = &oauthCode{
		ClientID:        clientID,
		RedirectURI:     redirect,
		Challenge:       b64uSHA256(verifier),
		ChallengeMethod: "S256",
		AccessToken:     "test-access-token",
		ExpiresAt:       time.Now().Add(time.Minute),
	}
	return code
}

func pkJWTTokenRequest(t *testing.T, o *oauthServer, clientID, code, verifier, assertion string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", clientID)
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	if assertion != "" {
		form.Set("client_assertion_type", "urn:ietf:params:oauth:client-assertion-type:jwt-bearer")
		form.Set("client_assertion", assertion)
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.com/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	o.handleToken(rec, req)
	return rec
}

func TestPKJWTClientAuth(t *testing.T) {
	o, priv, clientID, redirect, _ := pkJWTSetup(t, "private_key_jwt")
	verifier := "test-verifier-123"
	tokenURL := "http://example.com/token"
	assertion := pkJWTAssertion(t, priv, clientID, tokenURL)

	code := pkJWTIssueCode(o, clientID, redirect, verifier)
	rec := pkJWTTokenRequest(t, o, clientID, code, verifier, assertion)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "test-access-token" {
		t.Fatalf("unexpected access token %q", tok.AccessToken)
	}

	// Missing assertion must be rejected.
	code2 := pkJWTIssueCode(o, clientID, redirect, verifier)
	rec = pkJWTTokenRequest(t, o, clientID, code2, verifier, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without assertion, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invalid_client") {
		t.Fatalf("expected invalid_client, got %s", rec.Body.String())
	}

	// Wrong key must be rejected.
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	code3 := pkJWTIssueCode(o, clientID, redirect, verifier)
	rec = pkJWTTokenRequest(t, o, clientID, code3, verifier, pkJWTAssertion(t, other, clientID, tokenURL))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong key, got %d: %s", rec.Code, rec.Body.String())
	}

	// iss = AS issuer with sub = client_id is accepted.
	code4 := pkJWTIssueCode(o, clientID, redirect, verifier)
	rec = pkJWTTokenRequest(t, o, clientID, code4, verifier, pkJWTAssertionWith(t, priv, "http://example.com", clientID, tokenURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for issuer-as-iss, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPKJWTNoneFallback(t *testing.T) {
	o, _, clientID, redirect, _ := pkJWTSetup(t, "none", "private_key_jwt")
	verifier := "test-verifier-none"
	code := pkJWTIssueCode(o, clientID, redirect, verifier)
	rec := pkJWTTokenRequest(t, o, clientID, code, verifier, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for none fallback, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAssertionAudienceValid(t *testing.T) {
	issuer := "https://as.example.com"
	good := []string{issuer, issuer + "/token", issuer + "/token/", issuer + "/mcp"}
	bad := []string{"https://evil.example/token", "https://as.example.com.evil.tv/token"}
	for _, a := range good {
		raw, _ := json.Marshal(a)
		if !assertionAudienceValid(raw, issuer) {
			t.Errorf("expected audience %q to be accepted", a)
		}
	}
	for _, a := range bad {
		raw, _ := json.Marshal(a)
		if assertionAudienceValid(raw, issuer) {
			t.Errorf("expected audience %q to be rejected", a)
		}
	}
}
