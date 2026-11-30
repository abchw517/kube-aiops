package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestDiscoverMCPHandshakeAndToolAuthorization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message struct {
			Method string
			ID     int
		}
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch message.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "fixture-session")
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26"}}`)
		case "notifications/initialized":
			if r.Header.Get("Mcp-Session-Id") != "fixture-session" {
				t.Error("MCP session lost")
			}
			w.WriteHeader(202)
		case "tools/list":
			if r.Header.Get("MCP-Protocol-Version") != "2025-03-26" {
				t.Error("protocol lost")
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"get_metrics","annotations":{"readOnlyHint":true}},{"name":"unlisted","annotations":{"readOnlyHint":true}},{"name":"modify_resource","annotations":{"readOnlyHint":false}}]}}`, message.ID)
		default:
			t.Errorf("unexpected tool invocation: %s", message.Method)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	tools, err := discoverMCP(context.Background(), mcpTarget{URL: server.URL, Allowed: []string{"get_metrics", "modify_resource"}})
	if err != nil || !slices.Equal(tools, []string{"get_metrics"}) {
		t.Fatalf("%v %v", tools, err)
	}
}
