package portal

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestModelRegistryExportVerifyAndReferences(t *testing.T) {
	const alias = "portal-model-test"
	scope := holmes.Scope{Source: "incident", SourceID: "local", Cluster: "local", Namespace: "ops"}
	var loaded atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aliases := []string{"original"}
		if loaded.Load() {
			aliases = append(aliases, alias)
		}
		_ = json.NewEncoder(w).Encode(map[string][]string{"model_name": aliases})
	}))
	defer upstream.Close()
	dir := t.TempDir()
	bindings := filepath.Join(dir, "bindings.json")
	raw, _ := json.Marshal([]any{struct {
		holmes.Scope
		Endpoint string `json:"endpoint"`
		Model    string `json:"model"`
	}{scope, upstream.URL, "original"}})
	if err := os.WriteFile(bindings, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLMES_BINDINGS_FILE", bindings)
	t.Setenv("HOLMES_MODEL_ALLOWED_BASE_URLS", "https://provider.example.test/v1/")
	store, err := identitystore.Open(filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	workspace, err := holmes.OpenWorkspace(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := holmes.WithWorkspace(t.Context(), workspace, nil)
	model := providerModel{ID: "test", Name: "模型", Provider: "OpenAI 兼容", Model: "upstream", Alias: alias,
		BaseURL: "https://provider.example.test/v1", Scope: scope, Secret: []byte("private-fixture")}
	if err := holmes.SaveEntry(ctx, workspace, "model-registry", holmes.Entry[modelRegistry]{ID: "registry", Data: modelRegistry{Items: []providerModel{model}}}); err != nil {
		t.Fatal(err)
	}
	request := func(method string, data any, status int) string {
		t.Helper()
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest(method, "/api/v1/admin/ai-services?action=models", bytes.NewReader(raw)).WithContext(ctx)
		w := httptest.NewRecorder()
		serveModelRegistry(w, req, filepath.Join(dir, "credentials.key"))
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	if got := request("GET", nil, 200); strings.Contains(got, "credential") || strings.Contains(got, "private-fixture") {
		t.Fatal("credential returned in inventory")
	}
	operation := map[string]any{"version": 1, "action": "export", "id": "test"}
	if got := request("POST", operation, 200); !strings.Contains(got, "envRef:PORTAL_MODEL_TEST") || strings.Contains(got, "credential") {
		t.Fatalf("expected only deployment references: %s", got)
	}
	operation["action"] = "verify"
	request("POST", operation, 409)
	loaded.Store(true)
	request("POST", operation, 200)
	operation["action"], operation["version"] = "delete", 2
	if err := holmes.SaveConnection(ctx, workspace, 0, holmes.Entry[holmes.Connection]{ID: holmes.ScopeID(scope), Data: holmes.Connection{
		Scope: scope, Previous: &holmes.ModelConfig{Fast: alias},
	}}); err != nil {
		t.Fatal(err)
	}
	request("POST", operation, 409)

	desired := holmes.ModelConfig{Name: "draft", Provider: "OpenAI 兼容", Fast: "new-draft", Accurate: "new-draft"}
	live := holmes.ModelConfig{Name: "current", Provider: "OpenAI 兼容", Fast: alias, Accurate: alias}
	previous := holmes.ModelConfig{Name: "previous", Provider: "OpenAI 兼容", Fast: "original", Accurate: "original"}
	if err := holmes.SaveConnection(ctx, workspace, 0, holmes.Entry[holmes.Connection]{ID: holmes.ScopeID(scope), Version: 1, Data: holmes.Connection{
		Scope: scope, Desired: desired, Effective: live, EffectiveVersion: 1, Previous: &previous,
	}}); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(struct {
		holmes.Scope
		Version int `json:"version"`
	}{scope, 2})
	rollback := httptest.NewRequest("POST", "/api/v1/admin/ai-services?action=rollback", bytes.NewReader(raw)).WithContext(ctx)
	response := httptest.NewRecorder()
	serveAIServices(response, rollback, nil)
	if response.Code != 200 {
		t.Fatalf("rollback: %d %s", response.Code, response.Body)
	}
	got, err := holmes.GetEntry[holmes.Connection](ctx, workspace, "connection", holmes.ScopeID(scope))
	if err != nil || got.Data.Effective != previous || got.Data.Desired != desired || got.Data.Previous == nil || *got.Data.Previous != live {
		t.Fatalf("rollback did not retain current draft and previous live data: %+v %v", got, err)
	}
}

func TestModelBaseRejectsUnsafeInputs(t *testing.T) {
	for _, input := range []string{"http://provider.example.test/v1", "https://key@provider.example.test/v1", "https://api.example.test/v1?key=x", "https://api.example.test/../v1", "https://api.example.test/v1/chat/completions"} {
		if _, ok := modelBase(input); ok {
			t.Errorf("unexpected valid Base URL: %s", input)
		}
	}
	t.Setenv("HOLMES_MODEL_ALLOWED_BASE_URLS", "https://api.example.test/v1/")
	if !approvedModelBase("https://api.example.test/v1") || approvedModelBase("https://api.example.test/v2") {
		t.Fatal("allowlist must match the complete normalized Base URL")
	}
}

func TestProviderProbeSendsBoundedChatRequest(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer sample-key" {
			t.Error("unexpected provider request")
		}
		var input struct {
			Model           string `json:"model"`
			MaxTokens       int    `json:"max_tokens"`
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "example" || input.MaxTokens != 32 || input.ReasoningEffort != "low" {
			t.Errorf("unexpected probe fields: %+v", input)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer server.Close()
	model := providerModel{BaseURL: server.URL + "/v1", Model: "example", ReasoningEffort: "low", MaxTokens: 4096}
	if err := requestProviderProbe(t.Context(), server.Client(), model, "sample-key"); err != nil {
		t.Fatal(err)
	}
}
