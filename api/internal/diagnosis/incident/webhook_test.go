package incident

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func TestWebhookDraftTestDeliveryAndAlertLifecycle(t *testing.T) {
	f := newFixture(t)
	f.server.Zabbix = &ZabbixIntegration{
		Authorize: func(_ context.Context, p identity.Principal, _ string, scope ZabbixScope) (bool, error) {
			return p.Subject == "admin" && scope.Business == "ops", nil
		},
		ScopeActive: func(_ context.Context, scope ZabbixScope) (bool, error) { return scope.Business == "ops", nil },
	}
	f.server.RegisterWebhookIngress(f.mux)
	d := webhookConfig{Name: "Shipping alerts", Scope: Scope{EnvironmentID: "production", BusinessID: "ops"}, MinSeverity: "critical",
		Mapping: map[string]string{"array": "alerts", "id": "fingerprint", "title": "labels.alertname", "status": "status", "severity": "labels.severity",
			"service": "labels.service", "startedAt": "startsAt", "endedAt": "endsAt"}}
	doc, _ := json.Marshal(d)
	type issued struct{ ID, Token, TestToken, Path, TestPath string }
	cfg := decoded[issued](t, f.request("POST", "/webhooks", "admin", string(doc), "", ""), 201)
	path := "/webhooks/" + cfg.ID
	if r := f.request("POST", path+"/enable", "admin", "", "", `"1"`); r.Code != 409 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := f.request("GET", "/webhooks", "admin", "", "", ""); strings.Contains(r.Body.String(), cfg.Token) || strings.Contains(r.Body.String(), cfg.TestToken) {
		t.Fatal("credential disclosed")
	}
	at := nowUTC().Add(-time.Hour)
	payload := func(state, severity, service string, started time.Time) string {
		body, _ := json.Marshal(map[string]any{"alerts": []any{map[string]any{"fingerprint": "pay-1", "status": state,
			"startsAt": started, "endsAt": started.Add(5 * time.Minute), "labels": map[string]string{"alertname": "checkouts", "service": service, "severity": severity}}}})
		return string(body)
	}
	send := func(target, credential, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w
	}
	active := payload("firing", "critical", "shipping", at)
	if r := send(cfg.TestPath, cfg.Token, active); r.Code != 401 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := send(cfg.Path, cfg.Token, active); r.Code != 410 {
		t.Fatal(r.Code, r.Body.String())
	}
	test := decoded[webhookResult](t, send(cfg.TestPath, cfg.TestToken, active), 202)
	if test.Accepted != 1 {
		t.Fatal(test)
	}
	alerts := func() []WebhookAlert {
		return decoded[struct{ Items []WebhookAlert }](t, f.request("GET", "/webhook-alerts", "admin", "", "", ""), 200).Items
	}
	if len(alerts()) != 0 {
		t.Fatal("test events entered production statistics")
	}
	if r := f.request("POST", path+"/enable", "admin", "", "", `"1"`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, active), 202); result.Accepted != 1 {
		t.Fatal(result)
	}
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, active), 202); result.Duplicate != 1 {
		t.Fatal(result)
	}
	recovery := payload("resolved", "info", "shipping", at)
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, recovery), 202); result.Accepted != 1 {
		t.Fatal(result)
	}
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, active), 202); result.Duplicate != 1 {
		t.Fatal(result)
	}
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, payload("firing", "critical", "shipping", at.Add(10*time.Minute))), 202); result.Accepted != 1 {
		t.Fatal(result)
	}
	if rows := alerts(); len(rows) != 2 || rows[0].State != "firing" || rows[1].State != "resolved" {
		t.Fatal(rows)
	}
	if r := send(cfg.Path, cfg.Token, strings.Replace(active, `"severity":"critical"`, `"severity":"critical","businessId":"other"`, 1)); r.Code != 400 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := f.request(http.MethodGet, "/webhook-alerts", "reader", "", "", ""); r.Code != 403 {
		t.Fatal(r.Code, r.Body.String())
	}
	d.Name = "new draft"
	doc, _ = json.Marshal(d)
	if r := f.request("PUT", path, "admin", string(doc), "", `"1"`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := f.request("POST", path+"/enable", "admin", "", "", `"2"`); r.Code != 409 {
		t.Fatal(r.Code, r.Body.String())
	}
	if result := decoded[webhookResult](t, send(cfg.Path, cfg.Token, payload("firing", "critical", "shipping", at.Add(20*time.Minute))), 202); result.Items[0].SourceName != "Shipping alerts" {
		t.Fatal(result)
	}
}
