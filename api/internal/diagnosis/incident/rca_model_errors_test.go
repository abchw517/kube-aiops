package incident

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

func TestClassifyModelError(t *testing.T) {
	for _, tc := range []struct{ upstream, code, state string }{
		{"HOLMES_CHAT_TIMEOUT", "model_timeout", "timed_out"},
		{"HOLMES_CHAT_BUSY", "model_busy", "failed"},
		{"HOLMES_CHAT_CONNECT_FAILED", "model_connect_failed", "failed"},
		{"HOLMES_CHAT_ENDPOINT_INVALID", "model_endpoint_invalid", "failed"},
		{"HOLMES_CHAT_AUTH_FAILED", "model_auth_failed", "failed"},
		{"HOLMES_CHAT_ROUTE_NOT_FOUND", "model_route_not_found", "failed"},
		{"HOLMES_CHAT_REQUEST_REJECTED", "model_request_rejected", "failed"},
		{"HOLMES_CHAT_RATE_LIMITED", "model_rate_limited", "failed"},
		{"HOLMES_CHAT_UPSTREAM_ERROR", "model_upstream_error", "failed"},
		{"HOLMES_CHAT_INVALID_RESPONSE", "invalid_model_response", "failed"},
		{"UNRECOGNIZED_SECRET", "model_unavailable", "failed"},
	} {
		state, code, status := classifyModelError(t.Context(), &holmes.ChatError{Code: tc.upstream, UpstreamStatus: 503, Message: "PRIVATE"})
		if state != tc.state || code != tc.code || status != 503 {
			t.Fatalf("%s: %s %s %d", tc.upstream, state, code, status)
		}
	}
	for _, tc := range []struct {
		err         error
		code, state string
	}{
		{context.DeadlineExceeded, "model_timeout", "timed_out"},
		{context.Canceled, "model_interrupted", "failed"},
		{holmes.ErrUnconfigured, "model_unconfigured", "failed"},
		{errors.New("PRIVATE"), "model_unavailable", "failed"},
	} {
		if state, code, _ := classifyModelError(t.Context(), tc.err); state != tc.state || code != tc.code {
			t.Fatal(state, code)
		}
	}
}

func TestZabbixHolmesTimeoutThenExplicitRetry(t *testing.T) {
	f, a, _ := hostInvestigationFixtureFor(t, true)
	ctx := t.Context()
	var calls atomic.Int32
	var metric, alert string
	var evidenceIDs atomic.Value
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" || r.Header.Get("X-API-Key") != "secret-test-key" {
			t.Error("incorrect binding")
		}
		var request struct {
			Ask, Model     string
			ResponseFormat map[string]any `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "deep" || request.ResponseFormat == nil || strings.Contains(request.Ask, "DO_NOT_SEND") {
			t.Error("invalid or unsafe payload")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusGatewayTimeout)
			_, _ = w.Write([]byte("PRIVATE upstream exception"))
			return
		}
		ids := evidenceIDs.Load().([]string)
		metric, alert := ids[0], ids[1]
		result := map[string]any{"state": "supported", "judgment": "待核对", "references": []string{metric}, "gaps": "核实消费者进程", "next": "读取进程状态",
			"candidates": []RCAOption{{Title: "消费者离线", Support: []string{metric, alert}, Against: []string{}, Steps: "核对进程", Risk: "只读取", Verify: "指标恢复", Rollback: "无变更"}}}
		_ = json.NewEncoder(w).Encode(map[string]string{"analysis": requestJSON(t, result)})
	}))
	defer s.Close()
	scope := holmes.Scope{Source: "zabbix", SourceID: "src", Environment: "production", Business: "ops"}
	binding := map[string]any{"source": "zabbix", "sourceId": "src", "environmentId": "production", "businessId": "ops", "endpoint": s.URL, "model": "deep", "apiKey": "secret-test-key"}
	raw, _ := json.Marshal([]any{binding})
	file := filepath.Join(t.TempDir(), "bindings.json")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLMES_BINDINGS_FILE", file)
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Error("unexpected single model")
		return "", errors.New("unexpected model")
	}
	f.server.ModelAvailable = func(i Incident) bool { return i.ZabbixSourceID() == "src" && holmes.HasBinding(ctx, scope) }
	f.server.CompareModel = func(ctx context.Context, i Incident, prompt string, data []byte) (string, error) {
		if i.ZabbixSourceID() != scope.SourceID || i.Scope.EnvironmentID != scope.Environment || i.Scope.BusinessID != scope.Business {
			t.Fatal("wrong scope")
		}
		return holmes.ChatRCA(ctx, scope, prompt, json.RawMessage(data), holmes.IncidentAssessmentFormat())
	}
	body := requestJSON(t, a)
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "first", ""), 202)
	if !f.server.processInvestigation(ctx) {
		t.Fatal("not processed")
	}
	path := "/incidents/" + x.IncidentID
	ev := decoded[Page[Evidence]](t, f.request("GET", path+"/evidence", "admin", "", "", ""), 200)
	for _, e := range ev.Items {
		if e.Kind == "metric" {
			metric = e.ID
			if !strings.Contains(e.Summary, "RabbitMQ queue consumers") || !strings.Contains(e.Summary, "= 0") {
				t.Fatalf("zero-consumer metric not preserved: %s", e.Summary)
			}
		}
		if e.Kind == "alert" {
			alert = e.ID
		}
	}
	if len(ev.Items) != 2 || metric == "" || alert == "" {
		t.Fatal("missing evidence")
	}
	evidenceIDs.Store([]string{metric, alert})
	j, err := f.server.Store.claimRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(ctx, j)
	runs := path + "/rca-runs"
	first := decoded[RCATask](t, f.request("GET", runs+"/"+j.ID, "admin", "", "", ""), 200)
	if first.State != "timed_out" || first.ErrorCode != "model_timeout" || len(first.Evidence) != 2 || len(first.Revisions) != 0 || calls.Load() != 1 {
		t.Fatalf("incorrect failed run: %+v", first)
	}
	if strings.Contains(requestJSON(t, first), "PRIVATE") || strings.Contains(requestJSON(t, first), "secret-test-key") {
		t.Fatal("leaked upstream content")
	}
	input := requestJSON(t, RCAInput{Compare: true, Observation: first.Observation, EvidenceIDs: []string{metric, alert}})
	retry := decoded[RCATask](t, f.request("POST", runs, "admin", input, "retry", ""), 202)
	duplicate := decoded[RCATask](t, f.request("POST", runs, "admin", input, "retry", ""), 202)
	if retry.ID == first.ID || duplicate.ID != retry.ID {
		t.Fatal("not idempotent")
	}
	j, err = f.server.Store.claimRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(ctx, j)
	out := decoded[RCATask](t, f.request("GET", runs+"/"+retry.ID, "admin", "", "", ""), 200)
	if out.State != "succeeded" || len(out.Revisions) != 1 || len(out.Revisions[0].Conclusion.Comparison.Candidates) != 1 || calls.Load() != 2 {
		t.Fatalf("retry did not finish: %+v", out)
	}
	reopened := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "reopen", ""), 202)
	if reopened.RunID != retry.ID || !reopened.Reused {
		t.Fatal("reopen failed")
	}
	history := decoded[RCATask](t, f.request("GET", runs+"/"+first.ID, "admin", "", "", ""), 200)
	if history.State != "timed_out" || len(history.Evidence) != 2 {
		t.Fatal("history changed")
	}
}
