package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPStreamable(t *testing.T) {
	h := newHTTPMCP(&apiClient{baseURL: "http://127.0.0.1:1", token: "test"}, "static")
	srv := httptest.NewServer(h)
	defer srv.Close()

	post := func(body, session string) (int, http.Header, map[string]any) {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer static")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil && resp.StatusCode != 202 {
			t.Fatalf("decode %s: %v", resp.Status, err)
		}
		return resp.StatusCode, resp.Header, out
	}

	status, hdr, res := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, "")
	if status != http.StatusOK {
		t.Fatalf("initialize status = %d", status)
	}
	result := res["result"].(map[string]any)
	if got := result["serverInfo"].(map[string]any)["version"]; got != "0.2.0" {
		t.Fatalf("server version = %v", got)
	}
	session := hdr.Get("Mcp-Session-Id")
	if session == "" {
		t.Fatal("initialize did not return Mcp-Session-Id")
	}

	if status, _, _ := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, session); status != http.StatusAccepted {
		t.Fatalf("notification status = %d", status)
	}

	status, _, list := post(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, session)
	if status != http.StatusOK {
		t.Fatalf("tools/list status = %d", status)
	}
	tools := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) == 0 {
		t.Fatal("tools/list returned no tools")
	}

	status, _, errObj := post(`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, "bad-session")
	if status != http.StatusBadRequest {
		t.Fatalf("bad session status = %d", status)
	}
	if code := errObj["error"].(map[string]any)["code"]; code != float64(-32600) {
		t.Fatalf("bad session error code = %v", code)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/mcp", nil)
	delReq.Header.Set("Mcp-Session-Id", session)
	delReq.Header.Set("Authorization", "Bearer static")
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", delResp.StatusCode)
	}

	if status, _, _ := post(`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{}}`, session); status != http.StatusBadRequest {
		t.Fatalf("reused session status = %d", status)
	}

	status, _, _ = post(`[{"jsonrpc":"2.0","id":5,"method":"ping"}]`, "")
	if status != http.StatusBadRequest {
		t.Fatalf("batch status = %d", status)
	}

	noAuth, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"initialize","params":{}}`))
	noAuthResp, err := http.DefaultClient.Do(noAuth)
	if err != nil {
		t.Fatal(err)
	}
	noAuthResp.Body.Close()
	if noAuthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no auth status = %d", noAuthResp.StatusCode)
	}
}
