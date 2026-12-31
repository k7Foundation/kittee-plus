package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCIMD(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/good/client.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"client_id":                  "http://" + r.Host + r.URL.Path,
			"client_name":                "Test CIMD",
			"redirect_uris":              []string{"http://127.0.0.1:9999/callback"},
			"grant_types":                []string{"authorization_code", "refresh_token"},
			"response_types":             []string{"code"},
			"token_endpoint_auth_method": "none",
		})
	})
	mux.HandleFunc("/bad-id/client.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"client_id":     "https://evil.example/client.json",
			"client_name":   "Bad ID",
			"redirect_uris": []string{"http://127.0.0.1:9999/callback"},
		})
	})
	mux.HandleFunc("/bad-redirect/client.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"client_id":     "http://" + r.Host + r.URL.Path,
			"client_name":   "Bad Redirect",
			"redirect_uris": []string{"ftp://example.com/callback"},
		})
	})
	mux.HandleFunc("/bad-json/client.json", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{not json"))
	})
	mux.HandleFunc("/missing/client.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"client_id": "http://" + r.Host + r.URL.Path,
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	o := newOAuthServer("http://127.0.0.1:1", &http.Client{Timeout: time.Second}, "", "", "", true)
	good := srv.URL + "/good/client.json"
	p := authorizeRequest{
		ClientID:            good,
		RedirectURI:         "http://127.0.0.1:9999/callback",
		ResponseType:        "code",
		CodeChallenge:       "x",
		CodeChallengeMethod: "S256",
	}
	if err := o.validateAuthorize(p); err != nil {
		t.Fatalf("good CIMD rejected: %v", err)
	}
	// Wrong redirect URI.
	if err := o.validateAuthorize(authorizeRequest{
		ClientID: good, RedirectURI: "https://evil.example/callback",
		ResponseType: "code", CodeChallenge: "x", CodeChallengeMethod: "S256",
	}); err == nil {
		t.Fatal("wrong redirect_uri accepted")
	}
	// client_id mismatch.
	if err := o.validateAuthorize(authorizeRequest{
		ClientID: srv.URL + "/bad-id/client.json", RedirectURI: "http://127.0.0.1:9999/callback",
		ResponseType: "code", CodeChallenge: "x", CodeChallengeMethod: "S256",
	}); err == nil {
		t.Fatal("client_id mismatch accepted")
	}
	// Invalid redirect in document.
	if err := o.validateAuthorize(authorizeRequest{
		ClientID: srv.URL + "/bad-redirect/client.json", RedirectURI: "ftp://example.com/callback",
		ResponseType: "code", CodeChallenge: "x", CodeChallengeMethod: "S256",
	}); err == nil {
		t.Fatal("invalid redirect_uri accepted")
	}
	// Bad JSON.
	if err := o.validateAuthorize(authorizeRequest{
		ClientID: srv.URL + "/bad-json/client.json", RedirectURI: "http://127.0.0.1:9999/callback",
		ResponseType: "code", CodeChallenge: "x", CodeChallengeMethod: "S256",
	}); err == nil {
		t.Fatal("bad JSON accepted")
	}
	// Missing required fields.
	if err := o.validateAuthorize(authorizeRequest{
		ClientID: srv.URL + "/missing/client.json", RedirectURI: "http://127.0.0.1:9999/callback",
		ResponseType: "code", CodeChallenge: "x", CodeChallengeMethod: "S256",
	}); err == nil {
		t.Fatal("missing fields accepted")
	}
	// Non-loopback http is not a CIMD client id (even with the dev flag).
	if isCIDDClientID("http://example.com/client.json", true) {
		t.Fatal("http public URL accepted as CIMD client id")
	}

	// AS metadata advertises CIMD.
	rec := httptest.NewRecorder()
	o.handleASMetadata(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m["client_id_metadata_document_supported"] != true {
		t.Fatalf("CIMD not advertised: %v", m)
	}
}
