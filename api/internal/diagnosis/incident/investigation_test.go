package incident

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"net/http/httptest"
	"testing"
	"time"
)

func investigationFixture(t *testing.T) (fixture, string) {
	f := newFixture(t)
	f.server.Zabbix = &ZabbixIntegration{Authorize: func(_ context.Context, p identity.Principal, _ string, sc ZabbixScope) (bool, error) {
		return p.Subject == "admin", nil
	}}
	a := WebhookAlert{ID: "alert", SourceID: "hook", Title: "Gateway", State: "firing", Severity: "critical", StartedAt: nowUTC().Add(-time.Minute), Scope: Scope{EnvironmentID: "prod", ClusterID: "prod", Namespace: "orders", BusinessID: "ops"}}
	doc, _ := json.Marshal(a)
	if _, err := f.db.DB.Exec(`INSERT INTO diagnostic_webhook (id,config,revision,token,test_token,test_until,enabled) VALUES('hook','{}',1,'','',0,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.Exec(`INSERT INTO diagnostic_webhook_alert(id,source_id,started,updated,state,document) VALUES('alert','hook',1,1,'firing',?)`, doc); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(alertRef{"webhook", "hook", "alert", a.StartedAt})
	return f, string(b)
}

func TestInvestigationConcurrent(t *testing.T) {
	f, body := investigationFixture(t)
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) { panic("no synchronous model") }
	f.server.CompareModel = f.server.Model
	out := make(chan *httptest.ResponseRecorder, 100)
	for n := range 100 {
		go func() { out <- f.request("POST", "/investigations", "admin", body, fmt.Sprintf("request-%d", n), "") }()
	}
	var x investigation
	fresh := 0
	for range 100 {
		v := decoded[investigation](t, <-out, 202)
		if x.ID != "" && (v.ID != x.ID || v.IncidentID != x.IncidentID) {
			t.Fatal("duplicate")
		}
		if !v.Reused {
			fresh++
		}
		x = v
	}
	if fresh != 1 || !f.server.processInvestigation(t.Context()) || f.server.processInvestigation(t.Context()) {
		t.Fatal("job count", fresh)
	}
	y := decoded[investigation](t, f.request("GET", "/investigations/"+x.ID, "admin", "", "", ""), 200)
	f.server.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	if _, err := f.server.MCPRead(t.Context(), "get_investigation", "prod", "other", x.ID); err != ErrNotFound {
		t.Fatal("cross-business read", err)
	}
	if view, err := f.server.MCPRead(t.Context(), "get_investigation", "prod", "ops", x.ID); err != nil || view.(map[string]any)["runId"] != y.RunID {
		t.Fatal("MCP task", err)
	}
	if y.RunID == "" {
		t.Fatalf("missing RCA %+v", y)
	}
	if f.request("GET", "/investigations/"+x.ID, "viewer", "", "", "").Code == 200 {
		t.Fatal("RCA permission bypass")
	}
	var ref alertRef
	json.Unmarshal([]byte(body), &ref)
	item, _ := f.server.Store.Get(t.Context(), x.IncidentID)
	ref.ID = "other"
	if _, err := f.server.Store.acceptInvestigation(t.Context(), identity.Principal{Subject: "admin", Provider: "local"}, "request-1", ref, item); err != ErrConflict {
		t.Fatal("idempotency", err)
	}
}
func TestInvestigationRecheck(t *testing.T) {
	for _, state := range []string{"access_changed", "model_unavailable"} {
		t.Run(state, func(t *testing.T) {
			f, body := investigationFixture(t)
			if f.request("POST", "/investigations", "viewer", body, "request", "").Code == 202 {
				t.Fatal("unauthorized")
			}
			x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "request", ""), 202)
			if state == "access_changed" {
				if _, err := f.db.DB.Exec("UPDATE diagnostic_webhook SET enabled=0"); err != nil {
					t.Fatal(err)
				}
			}
			f.server.processInvestigation(t.Context())
			y := decoded[investigation](t, f.request("GET", "/investigations/"+x.ID, "admin", "", "", ""), 200)
			if y.State != state || y.RunID != "" {
				t.Fatal(y)
			}
		})
	}
}

func TestInvestigationFromScopedAlertmanager(t *testing.T) {
	f := newFixture(t)
	f.server.Zabbix = &ZabbixIntegration{
		Authorize:      func(context.Context, identity.Principal, string, ZabbixScope) (bool, error) { return true, nil },
		ClusterBinding: func(context.Context, ZabbixScope, string) (bool, error) { return true, nil },
	}
	f.server.Observability = &ObservabilityIntegration{
		Allowed:        func(string, string) bool { return true },
		AlertNamespace: func(_ context.Context, _ ObservabilityScope, ns string) (bool, error) { return ns == "orders", nil },
	}
	scope := ObservabilityScope{"prod", "ops", "prod"}
	start := nowUTC().Add(-time.Minute)
	spec := requestJSON(t, ObservabilitySource{Kind: "alertmanager", Name: "Gateway", Scope: scope, Endpoint: "https://example.org", Auth: "bearer"})
	snapshot := requestJSON(t, []ObservabilityAlert{{ID: "a", Title: "Gateway", TargetPod: "checkout", Namespace: "orders", Scope: scope, State: "active", StartedAt: start.Format(time.RFC3339Nano)}})
	if _, err := f.db.Exec(`INSERT INTO diagnostic_observability (id,kind,environment,business,cluster,spec,credential,snapshot,synced) VALUES('am','alertmanager','prod','ops','prod',?,'',?,?)`, spec, snapshot, nowUTC().Unix()); err != nil {
		t.Fatal(err)
	}
	prev := f.server.Resolve
	f.server.Resolve = func(ctx context.Context, p identity.Principal, r CreateRequest) (Incident, error) {
		if r.Resource.Kind != "Pod" || r.Resource.Name != "checkout" {
			t.Fatal("lost pod mapping")
		}
		return prev(ctx, p, r)
	}
	ref := alertRef{"alertmanager", "am", "a", start}
	request := func() *httptest.ResponseRecorder {
		return f.request("POST", "/investigations", "admin", requestJSON(t, ref), "request", "")
	}
	result := decoded[investigation](t, request(), 202)
	d := decoded[Detail](t, f.request("GET", "/incidents/"+result.IncidentID, "admin", "", "", ""), 200)
	f.server.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	view, e := f.server.MCPRead(t.Context(), "search_alerts_v2", "prod", "ops", "")
	if e != nil || len(view.(map[string]any)["items"].([]activeAlert)) != 1 {
		t.Fatal("active alert", e)
	}
	view, e = f.server.MCPRead(t.Context(), "search_alerts_v2", "prod", "other", "")
	if e != nil || len(view.(map[string]any)["items"].([]activeAlert)) != 0 {
		t.Fatal("scope leak", e)
	}
	if d.InvestigationID != result.ID {
		t.Fatal("lost investigation id")
	}
	if _, err := f.db.Exec("UPDATE diagnostic_observability SET failed=1"); err != nil {
		t.Fatal(err)
	}
	if request().Code == 202 {
		t.Fatal("stale snapshot was accepted")
	}
}

func TestInvestigationNoEvidence(t *testing.T) {
	f, body := investigationFixture(t)
	s := f.server
	s.InvestigationEnabled = func(Scope) bool { return false }
	if f.request("POST", "/investigations", "admin", body, "attempt", "").Code != 403 {
		t.Fatal("rollout guard")
	}
	s.InvestigationEnabled = nil
	s.CompareModel = func(context.Context, Incident, string, []byte) (string, error) { panic("insufficient evidence") }
	s.Model = s.CompareModel
	collect := s.Collect
	s.Collect = func(ctx context.Context, i Incident) (correlation.CorrelationBundle, error) {
		bundle, err := collect(ctx, i)
		bundle.Signals = nil
		return bundle, err
	}
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "attempt", ""), 202)
	s.processInvestigation(t.Context())
	y := decoded[investigation](t, f.request("GET", "/investigations/"+x.ID, "admin", "", "", ""), 200)
	if y.State != "needs_evidence" || y.RunID != "" {
		t.Fatal(y)
	}
}
