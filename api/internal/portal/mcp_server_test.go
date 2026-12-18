package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestMCPServerPublicationGrantAndRevocation(t *testing.T) {
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := initResourceCatalog(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	_, err = store.ExecContext(t.Context(), "INSERT INTO resource_catalog(kind,id,name) VALUES('business-lines','ops','运维')")
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := holmes.OpenWorkspace(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := holmes.WithWorkspace(t.Context(), workspace, nil)
	service := mcpPortal{store: store, origin: "https://aiops.example", read: func(_ context.Context, tool, environment, business, id string) (any, error) {
		if environment != "production" || business != "ops" || tool != "get_incident_summary" {
			t.Fatalf("unscoped call: %s %s %s", tool, environment, business)
		}
		if id != "own" {
			return nil, incident.ErrNotFound
		}
		return map[string]string{"id": id}, nil
	}}
	admin := func(body any, status int) string {
		t.Helper()
		method := http.MethodPost
		if body == nil {
			method = http.MethodGet
		}
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		service.admin(w, httptest.NewRequest(method, "/api/v1/admin/mcp-server", bytes.NewReader(raw)).WithContext(ctx))
		if w.Code != status {
			t.Fatalf("admin status %d, want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	rpc := func(body, token, origin string, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", mcpPath, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		service.serve(w, r)
		if w.Code != status {
			t.Fatalf("rpc status %d, want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	admin(map[string]any{"version": 0, "action": "toggle", "enabled": true}, 200)
	input := map[string]any{"version": 1, "action": "issue", "name": "运维客户端", "environmentId": "production", "businessId": "ops", "days": 7, "tools": []string{"get_incident_summary"}}
	admin(input, 400)
	admin(map[string]any{"version": 1, "action": "publish", "tools": []string{"get_incident_summary", "list_alerts"}}, 200)
	input["version"] = 2
	var result map[string]string
	if err := json.Unmarshal([]byte(admin(input, 200)), &result); err != nil || result["token"] == "" {
		t.Fatal("missing issued token")
	}
	token := result["token"]
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	rpc(list, "", "", 401)
	rpc(list, token, "https://untrusted.example", 403)
	if got := rpc(list, token, "", 200); !strings.Contains(got, "get_incident_summary") || strings.Contains(got, "list_alerts") {
		t.Fatalf("unexpected visible tools: %s", got)
	}
	rpc(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, token, "", 202)
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_incident_summary","arguments":{"id":"own"}}}`
	if got := rpc(call, token, "", 200); !strings.Contains(got, "own") || strings.Contains(got, "isError") {
		t.Fatalf("tool failed: %s", got)
	}
	if got := rpc(strings.Replace(call, "own", "other", 1), token, "", 200); !strings.Contains(got, "isError") {
		t.Fatalf("cross-scope call was not hidden: %s", got)
	}
	if got := rpc(strings.Replace(call, `"id":"own"`, `"id":"own","environmentId":"other"`, 1), token, "", 200); !strings.Contains(got, "Invalid incident ID") {
		t.Fatalf("client supplied scope was not rejected: %s", got)
	}
	var state struct {
		Grants []mcpGrant `json:"grants"`
	}
	if raw := admin(nil, 200); strings.Contains(raw, token) || strings.Contains(raw, "digest") || json.Unmarshal([]byte(raw), &state) != nil || len(state.Grants) != 1 {
		t.Fatal("grant metadata was not safely returned")
	}
	admin(map[string]any{"version": 3, "action": "publish", "tools": []string{}}, 200)
	if got := rpc(call, token, "", 200); !strings.Contains(got, "Tool unavailable") {
		t.Fatalf("unpublished tool remained available: %s", got)
	}
	admin(map[string]any{"version": 4, "action": "revoke", "id": state.Grants[0].ID}, 200)
	rpc(list, token, "", 401)
	admin(map[string]any{"version": 5, "action": "toggle", "enabled": false}, 200)
	rpc(list, token, "", 503)
	service.canDelegate = func(ctx context.Context, id string) bool { return id == "operator" }
	service.start = func(ctx context.Context, g mcpGrant, ref incident.ExternalAlert) (any, error) {
		if g.Actor != "operator" || g.Business != "ops" || ref.ID != "alert" {
			t.Fatal("invalid binding")
		}
		return map[string]string{"investigationId": "inv-1"}, nil
	}
	admin(map[string]any{"version": 6, "action": "toggle", "enabled": true}, 200)
	admin(map[string]any{"version": 7, "action": "publish", "tools": []string{"investigate_alert"}}, 200)
	input["version"] = 8
	input["tools"] = []string{"investigate_alert"}
	admin(input, 400)
	input["actor"] = "operator"
	if err := json.Unmarshal([]byte(admin(input, 200)), &result); err != nil {
		t.Fatal(err)
	}
	writeToken := result["token"]
	if !strings.Contains(rpc(list, writeToken, "", 200), `"readOnlyHint":false`) {
		t.Fatal("write tool advertised as read-only")
	}
	invoke := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"investigate_alert","arguments":{"source":"webhook","sourceId":"src","id":"alert","occurrence":"2026-12-17T00:00:00Z","requestId":"once"}}}`
	if !strings.Contains(rpc(invoke, writeToken, "", 200), "inv-1") {
		t.Fatal("start failed")
	}
	service.canDelegate = func(context.Context, string) bool { return false }
	if !strings.Contains(rpc(invoke, writeToken, "", 200), "Tool unavailable") {
		t.Fatal("revoked operator")
	}
}

func TestMCPClientDisableAndDeleteKeepsRevisionGuard(t *testing.T) {
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	workspace, err := holmes.OpenWorkspace(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := holmes.WithWorkspace(t.Context(), workspace, nil)
	entry := holmes.Entry[aiConnector]{ID: "connector", Data: aiConnector{Name: "Monitor", Target: "mcp", Tools: []string{"query_metrics"}}}
	if err := holmes.SaveEntry(ctx, workspace, "ai-connector", entry); err != nil {
		t.Fatal(err)
	}
	call := func(action string, version, status int, applied bool) string {
		t.Helper()
		result := httptest.NewRecorder()
		manageMCPClient(result, httptest.NewRequest("POST", "/api/v1/admin/ai-connectors", nil).WithContext(ctx), workspace, nil, action, entry.ID, version, applied)
		if result.Code != status {
			t.Fatalf("%s: %d, want %d: %s", action, result.Code, status, result.Body)
		}
		return result.Body.String()
	}
	call("delete-mcp", 1, 409, true)
	if got := call("disable-mcp", 1, 200, false); !strings.Contains(got, `"enabled":false`) {
		t.Fatalf("missing stopped configuration: %s", got)
	}
	call("delete-mcp", 1, 409, true)
	call("delete-mcp", 2, 409, false)
	call("delete-mcp", 2, 200, true)
	call("read-mcp", 2, 404, false)
}
