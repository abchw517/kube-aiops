package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	token := "mcp_" + strings.Repeat("t", 52)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Path != "/api/v1/mcp" {
			t.Error("bad endpoint")
		}
		var req struct {
			Method string
			ID     int
			Params struct {
				Name      string
				Arguments map[string]string
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("payload")
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]string{"protocolVersion": protocol}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/call":
			if req.Params.Name == "investigate_alert" {
				if req.Params.Arguments["requestId"] != "key" || req.Params.Arguments["sourceId"] != "hook" {
					t.Error("invalid CLI request")
				}
			} else if req.Params.Name != "get_investigation" || req.Params.Arguments["id"] != "job" {
				t.Error(req)
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": `{"state":"queued"}`}}}
		default:
			t.Error("invalid method")
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()
	args := []string{"investigations", "get", "job"}
	var out bytes.Buffer
	if err := run(t.Context(), args, server.URL, file, server.Client().Transport, &out); err != nil || out.String() != "{\"state\":\"queued\"}\n" {
		t.Fatal(err, out.String())
	}
	if err := run(t.Context(), []string{"investigate", "webhook", "hook", "alert", "2026-12-17T00:00:00Z", "key"}, server.URL, file, server.Client().Transport, &out); err != nil {
		t.Fatal(err)
	}
	if run(t.Context(), args, "http://example.org", file, nil, &out) == nil {
		t.Fatal("plaintext")
	}
}
