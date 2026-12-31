package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newAdminTestAPI(t *testing.T, admin bool, updatePath *string, updateBody map[string]any) *apiClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/me" {
			writeJSON(w, http.StatusOK, map[string]any{"is_admin": admin})
			return
		}
		if updatePath != nil && r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/admin/users/") {
			*updatePath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&updateBody)
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": r.URL.Path, "method": r.Method})
	}))
	t.Cleanup(srv.Close)
	return &apiClient{baseURL: srv.URL, token: "test", http: srv.Client()}
}

func TestAdminToolsVisibility(t *testing.T) {
	nonAdmin := newAdminTestAPI(t, false, nil, nil)
	for _, tool := range nonAdmin.availableTools() {
		if strings.HasPrefix(tool.Name, "admin_") {
			t.Fatalf("non-admin sees admin tool %q", tool.Name)
		}
	}

	admin := newAdminTestAPI(t, true, nil, nil)
	seen := map[string]bool{}
	for _, tool := range admin.availableTools() {
		seen[tool.Name] = true
	}
	for _, name := range []string{"admin_overview", "admin_users", "admin_user_update", "admin_request_email", "admin_delete_user", "admin_posts", "admin_reports", "admin_support_messages", "admin_client_command"} {
		if !seen[name] {
			t.Fatalf("admin does not see %q", name)
		}
	}
}

func TestAdminToolsGateNonAdmin(t *testing.T) {
	c := newAdminTestAPI(t, false, nil, nil)
	text, isErr := c.callTool("admin_overview", nil)
	if !isErr {
		t.Fatalf("expected admin gate error, got %q", text)
	}
	if !strings.Contains(text, "administrator") {
		t.Fatalf("unexpected gate error: %s", text)
	}
}

func TestAdminUserUpdateSendsOnlyProvidedFields(t *testing.T) {
	path := ""
	body := map[string]any{}
	c := newAdminTestAPI(t, true, &path, body)
	text, isErr := c.callTool("admin_user_update", map[string]any{
		"user_id":      float64(42),
		"is_muted":     true,
		"muted_reason": "test reason",
		"muted_until":  "2030-01-01T00:00:00Z",
	})
	if isErr {
		t.Fatalf("unexpected error: %s", text)
	}
	if path != "/api/admin/users/42" {
		t.Fatalf("path = %q", path)
	}
	if body["is_muted"] != true || body["muted_reason"] != "test reason" || body["muted_until"] != "2030-01-01T00:00:00Z" {
		t.Fatalf("unexpected body: %#v", body)
	}
	if _, ok := body["is_admin"]; ok {
		t.Fatalf("unprovided is_admin was sent: %#v", body)
	}
}

func TestAdminPostHideRequiresReason(t *testing.T) {
	c := newAdminTestAPI(t, true, nil, nil)
	text, isErr := c.callTool("admin_post_hide", map[string]any{"post_id": float64(7)})
	if !isErr {
		t.Fatalf("expected missing reason error, got %q", text)
	}
	if !strings.Contains(text, "reason") {
		t.Fatalf("unexpected error: %s", text)
	}
}
