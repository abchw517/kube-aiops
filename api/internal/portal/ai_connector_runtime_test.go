package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestRuntimeConnectorScopesAndDeployment(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string
			ID     int
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case "initialize":
			fmt.Fprint(w, `{"id":1,"result":{"protocolVersion":"2025-03-26"}}`)
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			fmt.Fprintf(w, `{"id":%d,"result":{"tools":[{"name":"read_status","annotations":{"readOnlyHint":true}},{"name":"unsafe_write","annotations":{"readOnlyHint":true}}]}}`, request.ID)
		default:
			t.Errorf("unexpected MCP method %s", request.Method)
		}
	}))
	defer target.Close()

	production := mcpScope{"production", "ops"}
	staging := mcpScope{"staging", "ops"}
	runtime := mcpRuntime{ID: "holmes-ops", Scopes: []mcpScope{production, staging},
		Builtin: []mcpBuiltin{{"prometheus", "Prometheus"}}, Origins: []string{target.URL}, Allowed: []string{"read_status"}}
	raw, err := json.Marshal([]mcpRuntime{runtime})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLMES_MCP_RUNTIMES", string(raw))
	t.Setenv("HOLMES_MCP_TARGETS", "")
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
	call := func(action string, payload any, status int) string {
		t.Helper()
		method := http.MethodPost
		if payload == nil {
			method = http.MethodGet
		}
		raw, _ := json.Marshal(payload)
		request := httptest.NewRequest(method, "/api/v1/admin/ai-connectors?action="+action, bytes.NewReader(raw)).WithContext(ctx)
		response := httptest.NewRecorder()
		serveAIConnectors(response, request)
		if response.Code != status {
			t.Fatalf("%s got %d want %d: %s", action, response.Code, status, response.Body)
		}
		return response.Body.String()
	}
	if raw := call("", nil, 200); !strings.Contains(raw, "Prometheus") || strings.Contains(raw, "allowedTools") || strings.Contains(raw, "origins") {
		t.Fatalf("unexpected runtime catalogue: %s", raw)
	}

	native := aiConnector{Origin: "builtin", Runtime: runtime.ID, Builtin: "prometheus", Scopes: []mcpScope{production, staging}}
	var saved struct {
		Entry holmes.Entry[aiConnector]
	}
	if err := json.Unmarshal([]byte(call("save-builtin", native, 200)), &saved); err != nil || !slices.Equal(saved.Entry.Data.Scopes, native.Scopes) {
		t.Fatalf("built-in ranges were not saved: %+v %v", saved, err)
	}
	call("save-builtin", native, 409)
	call("remove-builtin", map[string]any{"id": saved.Entry.ID, "version": 0}, 409)
	call("remove-builtin", map[string]any{"id": saved.Entry.ID, "version": saved.Entry.Version}, 200)

	external := aiConnector{Origin: "external", Name: "Status", Runtime: runtime.ID, Endpoint: target.URL + "/mcp",
		Scopes: []mcpScope{production}, Transport: "streamable-http", Tools: []string{"read_status"}}
	call("stage-custom", external, 409)
	external.Scopes = []mcpScope{{"production", "payments"}}
	call("discover-custom", external, 400)
	external.Scopes = []mcpScope{production, staging}
	external.TokenEnv = "HOLMES_MCP_TOKEN_TEST"
	call("discover-custom", external, 400)
	external.TokenEnv = ""
	originalEndpoint := external.Endpoint
	external.Endpoint = "https://unapproved.example/mcp"
	call("discover-custom", external, 400)
	external.Endpoint = originalEndpoint
	if raw := call("discover-custom", external, 200); !strings.Contains(raw, "read_status") || strings.Contains(raw, "unsafe_write") {
		t.Fatalf("wrong discovered tools: %s", raw)
	}
	external.Tools = []string{"unsafe_write"}
	call("stage-custom", external, 409)
	external.Tools = []string{"read_status"}
	rawText := call("stage-custom", external, 200)
	if !strings.Contains(rawText, `"allowed_tools":["read_status"]`) || !strings.Contains(rawText, `"mode":"streamable-http"`) ||
		!strings.Contains(rawText, `"environmentId":"staging"`) {
		t.Fatalf("unexpected deployment: %s", rawText)
	}
}

func TestLegacyMCPSSEAndSameOrigin(t *testing.T) {
	messages := make(chan string, 8)
	var badEndpoint atomic.Bool
	var redirected atomic.Int32
	unapproved := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Add(1) }))
	defer unapproved.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			destination := "/messages?session=demo"
			if badEndpoint.Load() {
				destination = unapproved.URL + "/messages"
			}
			fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", destination)
			controller := http.NewResponseController(w)
			_ = controller.Flush()
			for {
				select {
				case message := <-messages:
					fmt.Fprintf(w, "event: message\ndata: %s\n\n", message)
					_ = controller.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case "/messages":
			var req struct {
				Method string
				ID     int
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if r.URL.Query().Get("session") != "demo" {
				t.Error("missing SSE session URI")
			}
			w.WriteHeader(202)
			switch req.Method {
			case "initialize":
				messages <- `{"id":1,"result":{"protocolVersion":"2024-11-05"}}`
			case "tools/list":
				messages <- fmt.Sprintf(`{"id":%d,"result":{"tools":[{"name":"read_status","annotations":{"readOnlyHint":true}}]}}`, req.ID)
			}
		}
	}))
	defer server.Close()
	target := mcpTarget{URL: server.URL + "/sse", Transport: "sse", Allowed: []string{"read_status"}, Direct: true}
	tools, err := discoverMCP(context.Background(), target)
	if err != nil || !slices.Equal(tools, []string{"read_status"}) {
		t.Fatalf("legacy tool discovery: %v %v", tools, err)
	}
	badEndpoint.Store(true)
	if _, err := discoverMCP(context.Background(), target); err == nil || redirected.Load() != 0 {
		t.Fatalf("cross-origin URI was contacted: %v", err)
	}
}
