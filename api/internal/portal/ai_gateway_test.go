package portal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func gatewayWorkspace(t *testing.T) (context.Context, *holmes.Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := identitystore.Open(filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ws, err := holmes.OpenWorkspace(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	return holmes.WithWorkspace(t.Context(), ws, nil), ws, filepath.Join(dir, "credentials.key")
}

func TestGatewayRoutingAndRedaction(t *testing.T) {
	ctx, ws, path := gatewayWorkspace(t)
	var primary, backup, private atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Model  string
			Stream bool
		}
		if json.NewDecoder(r.Body).Decode(&payload) != nil || r.URL.Path != "/"+payload.Model+"/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer provider-"+payload.Model || r.Header.Get("Cookie") != "" {
			t.Error("unexpected upstream request")
			w.WriteHeader(400)
			return
		}
		switch payload.Model {
		case "private":
			private.Add(1)
			w.WriteHeader(503)
		case "first":
			primary.Add(1)
			w.WriteHeader(429)
		case "backup":
			backup.Add(1)
			if payload.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":11,\"completion_tokens\":7}}\n\ndata: [DONE]\n\n")
				return
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		default:
			t.Error("unexpected model")
		}
	}))
	defer server.Close()
	const alias = "gateway-model"
	token := rand.Text() + rand.Text()
	gatewayStats.recoverKey(alias, "primary")
	t.Cleanup(func() { gatewayStats.recoverKey(alias, "primary") })
	t.Setenv("HOLMES_GATEWAY_TOKENS", `{"gateway-model":"`+token+`"}`)
	t.Setenv("HOLMES_GATEWAY_BASE_URL", "https://gateway.test"+gatewayPrefix)
	t.Setenv("HOLMES_GATEWAY_PUBLIC_ALIASES", "")
	t.Setenv("HOLMES_BINDINGS_FILE", path+".json")
	if err := os.WriteFile(path+".json", []byte(`[{"source":"incident","sourceId":"local","clusterId":"local","namespace":"orders","endpoint":"`+server.URL+`","model":"gateway-model"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	g := newGateway(path)
	g.client = server.Client()
	ring, err := modelCredentialCipher(path, true)
	if err != nil {
		t.Fatal(err)
	}
	scope := holmes.Scope{Source: "incident", SourceID: "local", Cluster: "local", Namespace: "orders"}
	now := time.Now()
	reg := modelRegistry{Gateway: gatewayConfig{Enabled: true, Weighted: true, Cooldown: 60, Threshold: .95, Private: []string{"private"}, Rules: []gatewayRule{{Name: "故障分析", Match: "first", Primary: "first", Backup: "backup", Priority: 2, Enabled: true}}}}
	var bases []string
	for _, name := range []string{"first", "backup", "private"} {
		m := providerModel{ID: name, Alias: name, Model: name, BaseURL: server.URL + "/" + name + "/v1", Scope: scope, CheckedAt: &now}
		if name == "first" {
			m.Alias = alias
		}
		m.Secret = ring.Seal(nil, nil, []byte("provider-"+name), m.associatedData())
		reg.Items = append(reg.Items, m)
		bases = append(bases, m.BaseURL)
	}
	t.Setenv("HOLMES_MODEL_ALLOWED_BASE_URLS", strings.Join(bases, ","))
	t.Setenv("HOLMES_GATEWAY_PRIVATE_BASE_URLS", bases[2])
	reg.Items[1].Scope.Namespace = "other"
	if validateGateway(&reg, &reg.Gateway) == nil {
		t.Fatal("accepted cross-scope backup")
	}
	reg.Items[1].Scope = scope
	if err := validateGateway(&reg, &reg.Gateway); err != nil {
		t.Fatal(err)
	}
	if err := holmes.SaveEntry(ctx, ws, "model-registry", holmes.Entry[modelRegistry]{ID: "registry", Data: reg}); err != nil {
		t.Fatal(err)
	}
	send := func(bearer, text string, stream bool, code int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"model": alias, "messages": []any{map[string]string{"role": "user", "content": text}}, "stream": stream})
		r := httptest.NewRequest("POST", gatewayPrefix+"/chat/completions", bytes.NewReader(body)).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Cookie", "session=ignore")
		w := httptest.NewRecorder()
		g.serve(w, r)
		if w.Code != code {
			t.Fatalf("gateway got %d want %d %s", w.Code, code, w.Body)
		}
		return w.Body.String()
	}
	admin := func(body string, code int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "/api/v1/admin/ai-services?action=gateway", strings.NewReader(body)).WithContext(ctx)
		w := httptest.NewRecorder()
		serveGatewayAdmin(w, r, path)
		if w.Code != code {
			t.Fatalf("admin got %d want %d: %s", w.Code, code, w.Body)
		}
		return w.Body.String()
	}
	other := scope
	other.Namespace = "other"
	if scopeAllowsAliases(ctx, ws, other, alias) || !scopeAllowsAliases(ctx, ws, scope, alias) || !scopeAllowsAliases(ctx, ws, other, "legacy") {
		t.Fatal("alias scope isolation")
	}
	view := admin("", 200)
	for _, s := range []string{token, "provider-", "credential", "encrypted"} {
		if strings.Contains(view, s) {
			t.Fatal("credential disclosed")
		}
	}
	if !strings.Contains(view, "初始密钥") {
		t.Fatal("missing legacy credential")
	}
	admin(`{"action":"key","id":"first","version":0}`, 409)
	if !strings.Contains(admin(`{"action":"simulate","id":"first","version":1}`, 200), "P1") {
		t.Fatal("preview ignored private default")
	}
	send("other", "hello", false, 401)
	send(token, "hello", false, 503)
	t.Setenv("HOLMES_GATEWAY_PUBLIC_ALIASES", alias)
	send(token, "password=example", false, 503)
	t.Setenv("HOLMES_GATEWAY_PRIVATE_BASE_URLS", "")
	send(token, "涉密", false, 403)
	send(token, `{"password":"example"}`, false, 403)
	if private.Load() != 2 || primary.Load() != 0 || backup.Load() != 0 {
		t.Fatal("private traffic escaped")
	}
	send(token, "hello", false, 200)
	prior := gatewayStats.snapshot().Tokens["backup"]
	if out := send(token, "hello", true, 200); !strings.Contains(out, "[DONE]") || gatewayStats.snapshot().TTFT["backup"] < 1 {
		t.Fatal("stream or TTFT missing")
	}
	if got := gatewayStats.snapshot().Tokens["backup"]; got.Prompt-prior.Prompt != 11 || got.Completion-prior.Completion != 7 || got.Measured-prior.Measured != 1 {
		t.Fatal("stream usage", got, prior)
	}
	if got := gatewayStats.snapshot().Usage["first"]; got.Blocked < 4 || got.Fallback < 2 {
		t.Fatal("per-alias counters", got)
	}
	if primary.Load() != 1 || backup.Load() != 2 || gatewayStats.retryAt(alias, "primary") == 0 {
		t.Fatal("cooldown or fallback failed")
	}
	admin(`{"action":"key","id":"backup","keyId":"primary","name":"备用","weight":1,"disabled":true,"version":1}`, 200)
	send(token, "hello", false, 503)
	if backup.Load() != 2 {
		t.Fatal("disabled key used")
	}
	if err := holmes.SaveEntry(ctx, ws, "connection", holmes.Entry[holmes.Connection]{ID: holmes.ScopeID(scope), Data: holmes.Connection{Scope: scope, EffectiveVersion: 1, Effective: holmes.ModelConfig{Fast: alias, Disabled: true}}}); err != nil {
		t.Fatal(err)
	}
	send(token, "hello", false, 403)
}

func TestGatewayCachePartition(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Error(r.URL.Path)
		}
		io.WriteString(w, `{"data":[{"embedding":[3,4]}]}`)
	}))
	defer server.Close()
	for _, k := range []string{"HOLMES_MODEL_ALLOWED_BASE_URLS", "HOLMES_GATEWAY_PRIVATE_BASE_URLS", "HOLMES_GATEWAY_EMBEDDING_BASE"} {
		t.Setenv(k, server.URL+"/v1")
	}
	t.Setenv("HOLMES_GATEWAY_EMBEDDING_MODEL", "fixture")
	t.Setenv("HOLMES_GATEWAY_EMBEDDING_TOKEN", "")
	g := newGateway("")
	g.client = server.Client()
	r := httptest.NewRequest("POST", "/", nil)
	m := &providerModel{Alias: "a", Scope: holmes.Scope{Source: "wiki"}}
	body := map[string]any{"messages": []any{map[string]any{"role": "user", "content": "如何定位告警"}}}
	lookup := func(v int) *cacheRequest { return g.lookup(t.Context(), r, body, v, m) }
	if lookup(1) != nil {
		t.Fatal("cache without trusted headers")
	}
	for _, k := range []string{"X-Holmes-Subject", "X-Holmes-ACL-Version", "X-Holmes-Knowledge-Version"} {
		r.Header.Set(k, "v1")
	}
	key := lookup(1)
	if key == nil {
		t.Fatal("embedding unavailable")
	}
	g.cache.put(key, []byte("ok"), 5)
	hit := func(v int) bool { return g.cache.hit(httptest.NewRecorder(), lookup(v), .95) }
	if !hit(1) || hit(2) {
		t.Fatal("revision partition")
	}
	for _, k := range []string{"X-Holmes-Subject", "X-Holmes-ACL-Version", "X-Holmes-Knowledge-Version"} {
		r.Header.Set(k, "v2")
		if hit(1) {
			t.Fatal(k)
		}
		r.Header.Set(k, "v1")
	}
	body["stream"] = true
	if lookup(1) != nil {
		t.Fatal("stream not bypassed")
	}
}

func TestGatewayWeightedSelection(t *testing.T) {
	s := gatewayRuntime{cursor: map[string]int{}}
	m := &providerModel{Keys: []modelKey{{ID: "a", Weight: 2}, {ID: "b", Weight: 1}, {ID: "c", Weight: 2, Disabled: true}}}
	for _, want := range []string{"a", "a", "b", "a"} {
		got := s.candidates(m, true, true)
		if len(got) != 2 || got[0].ID != want || got[0].ID == got[1].ID {
			t.Fatal(got)
		}
	}
}

func TestMCPDeploymentAcknowledgement(t *testing.T) {
	ctx, ws, _ := gatewayWorkspace(t)
	entry := holmes.Entry[aiConnector]{ID: "fixture", Data: aiConnector{Origin: "external", Disabled: true}}
	if err := holmes.SaveEntry(ctx, ws, "ai-connector", entry); err != nil {
		t.Fatal(err)
	}
	run := func(action string, v int, ack bool, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		manageMCPClient(w, httptest.NewRequest("POST", "/", nil).WithContext(ctx), ws, nil, action, entry.ID, v, ack)
		if w.Code != status {
			t.Fatalf("%s got %d %s", action, w.Code, w.Body)
		}
	}
	run("confirm-mcp", 1, false, 400)
	run("confirm-mcp", 1, true, 200)
	run("confirm-mcp", 1, true, 409)
	for _, confirmed := range []bool{true, false} {
		saved, err := holmes.GetEntry[aiConnector](ctx, ws, "ai-connector", entry.ID)
		if err != nil || saved.Data.Confirmed != confirmed {
			t.Fatal("deployment acknowledgement", err)
		}
		if confirmed {
			run("disable-mcp", 2, false, 200)
		}
	}
}
