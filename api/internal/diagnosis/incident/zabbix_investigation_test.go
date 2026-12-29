package incident

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/assetmeta"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type hostMetricFixture struct {
	zabbixFixture
	t        *testing.T
	empty    bool
	rabbitMQ bool
}

func (c *hostMetricFixture) ZabbixMetrics(_ context.Context, _ string, _ assetmeta.ZabbixCredential, groups, hosts []string, trigger string) ([]assetmeta.ZabbixMetric, error) {
	if strings.Join(groups, ",") != "10" || strings.Join(hosts, ",") != "80" || trigger != "17" {
		c.t.Fatal("unexpected scope")
	}
	if c.empty {
		return nil, context.DeadlineExceeded
	}
	metric := assetmeta.ZabbixMetric{ID: "92", Host: "80", Name: "Memory utilization", Units: "%", Value: 92, Observed: nowUTC().Add(-time.Minute)}
	if c.rabbitMQ {
		metric.Name, metric.Units, metric.Value = "RabbitMQ queue consumers", "", 0
	}
	return []assetmeta.ZabbixMetric{
		metric,
		{ID: "93", Host: "80", Name: "stale", Value: 92, Observed: nowUTC().Add(-time.Hour)},
		{ID: "94", Host: "81", Name: "foreign", Value: 92, Observed: nowUTC()},
	}, nil
}

func hostInvestigationFixture(t *testing.T) (fixture, alertRef, *hostMetricFixture) {
	return hostInvestigationFixtureFor(t, false)
}

func hostInvestigationFixtureFor(t *testing.T, rabbitMQ bool) (fixture, alertRef, *hostMetricFixture) {
	f := newFixture(t)
	c := &hostMetricFixture{t: t, rabbitMQ: rabbitMQ}
	f.server.Zabbix = &ZabbixIntegration{Collector: c, Authorize: func(_ context.Context, p identity.Principal, _ string, s ZabbixScope) (bool, error) {
		return p.Subject == "admin" && s.Environment == "production" && s.Business == "ops", nil
	}, Open: func(string, string, []byte) (assetmeta.ZabbixCredential, error) {
		return assetmeta.ZabbixCredential{Method: "token", Secret: "DO_NOT_SEND"}, nil
	}}
	f.server.Zabbix.Catalog = func(context.Context) (ZabbixScopeOptions, error) {
		return ZabbixScopeOptions{Environments: []ZabbixOption{{"production", "生产"}}, Businesses: []ZabbixOption{{"ops", "运维"}}}, nil
	}
	f.server.registerZabbix(f.mux)
	host := assetmeta.ZabbixHost{ID: "80", Name: "Windows"}
	row := assetmeta.ZabbixProblem{ID: "20", TriggerID: "17", Name: "内存使用率高", Clock: strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10), Severity: "4", Hosts: []assetmeta.ZabbixHost{host}}
	if rabbitMQ {
		row.Name = "RabbitMQ 队列消费者数量减少80%"
	}
	snap := assetmeta.ZabbixSnapshot{Hosts: []assetmeta.ZabbixHost{host}, Problems: []assetmeta.ZabbixProblem{row}}
	_, err := f.db.DB.Exec(`INSERT INTO diagnostic_zabbix_source (id,endpoint,environment,business,groups_json,auth_method,upstream_version,credential,enabled,version,health,snapshot,synced_at) VALUES ('src','https://zabbix.example/api_jsonrpc.php','production','ops','[{"groupid":"10"}]','token','6.0','sealed',1,1,'available',?,?)`, requestJSON(t, snap), nowUTC().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	rows := decoded[struct{ Items []zabbixProblemRow }](t, f.request("GET", "/zabbix/problems", "admin", "", "", ""), 200)
	if len(rows.Items) != 1 {
		t.Fatalf("missing alarm %+v", rows)
	}
	v := rows.Items[0]
	return f, alertRef{"zabbix", v.SourceID, v.ID, v.StartedAt}, c
}

func TestZabbixInvestigationToVerifiedReview(t *testing.T) {
	f, a, _ := hostInvestigationFixture(t)
	ctx := t.Context()
	body := requestJSON(t, a)
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "first", ""), 202)
	repeat := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "second", ""), 202)
	if !repeat.Reused || repeat.IncidentID != x.IncidentID {
		t.Fatal("duplicate incident")
	}
	page := decoded[Page[Incident]](t, f.request("GET", "/incidents?origin=zabbix", "admin", "", "", ""), 200)
	if len(page.Items) != 1 || page.Items[0].ID != x.IncidentID {
		t.Fatal("missing Zabbix incident")
	}
	path := "/incidents/" + x.IncidentID
	var metric, alert string
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Fatal("unexpected single model")
		return "", nil
	}
	f.server.CompareModel = func(_ context.Context, i Incident, prompt string, data []byte) (string, error) {
		if i.ZabbixSourceID() != "src" || i.Resource.Name != "Windows" || i.Scope.ClusterID != "" || strings.Contains(string(data), "DO_NOT_SEND") || !strings.Contains(prompt, "Zabbix") {
			t.Fatal("scope or redaction")
		}
		option := RCAOption{Title: "内存压力", Support: []string{metric, alert}, Against: []string{}, Steps: "核对进程", Risk: "业务中断", Verify: "内存回落", Rollback: "恢复原配置"}
		invalid := option
		invalid.Title = "仅告警"
		invalid.Support = []string{alert}
		return requestJSON(t, map[string]any{"state": "supported", "judgment": "待确认", "references": []string{metric}, "gaps": "进程", "next": "核对", "candidates": []RCAOption{option, invalid}}), nil
	}
	if !f.server.processInvestigation(ctx) {
		t.Fatal("not processed")
	}
	x = decoded[investigation](t, f.request("GET", "/investigations/"+x.ID, "admin", "", "", ""), 200)
	if x.RunID == "" {
		t.Fatalf("no run %+v", x)
	}
	ev := decoded[Page[Evidence]](t, f.request("GET", path+"/evidence", "admin", "", "", ""), 200)
	for _, e := range ev.Items {
		if e.Kind == "metric" {
			metric = e.ID
		} else if e.Kind == "alert" {
			alert = e.ID
		}
	}
	if len(ev.Items) != 2 || metric == "" || alert == "" {
		t.Fatalf("evidence %+v", ev)
	}
	j, err := f.server.Store.claimRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(ctx, j)
	path += "/rca-runs/" + x.RunID
	task := decoded[RCATask](t, f.request("GET", path, "admin", "", "", ""), 200)
	if len(task.Revisions) != 1 {
		t.Fatalf("no result %+v", task)
	}
	comp := task.Revisions[0].Conclusion.Comparison
	if comp == nil || len(comp.Candidates) != 1 || comp.Candidates[0].Score.Independent != 0 || len(comp.Decision.Branches[1].Matched) != 1 {
		t.Fatalf("invalid validation %+v", comp)
	}
	review := RCAWorkflowInput{Decision: "confirm", CandidateID: "H1", Reason: "核对主机内存情况"}
	save := func(v int, in RCAWorkflowInput) RCARevision {
		return decoded[RCARevision](t, f.request("PATCH", path+"/workflow", "admin", requestJSON(t, in), "", fmt.Sprintf(`"%d"`, v)), 200)
	}
	save(3, review)
	if _, err = f.db.DB.Exec("UPDATE diagnostic_zabbix_source SET snapshot=''"); err != nil {
		t.Fatal(err)
	}
	now := nowUTC().Add(-time.Second)
	r := save(4, RCAWorkflowInput{Decision: "record", Receipt: &RCAReceipt{Ticket: "CHG-001", Before: "92%", After: "60%", Actual: "人工处置", Outcome: "verified", StartedAt: now.Add(-time.Minute), EndedAt: now, Rollback: "无"}})
	item, err := f.server.Store.Get(ctx, x.IncidentID)
	if err != nil {
		t.Fatal(err)
	}
	item.ID = "another"
	cases, err := verifiedHostCases(ctx, f.server.Store.db, item)
	if err != nil || len(cases) != 1 || cases[0].RunID != x.RunID {
		t.Fatal("missing verified case", cases, err)
	}
	previous := item.ResourceID
	item.ResourceID = "zbx:src:different-host:abc"
	if cases, err = verifiedHostCases(ctx, f.server.Store.db, item); err != nil || len(cases) != 0 {
		t.Fatal("same host name but different ID")
	}
	item.ResourceID = previous
	item.Scope.BusinessID = "different"
	if cases, err = verifiedHostCases(ctx, f.server.Store.db, item); err != nil || len(cases) != 0 {
		t.Fatal("cross-business recall")
	}
	if r.Conclusion.KnowledgeSummary() == "" {
		t.Fatal("missing verified summary")
	}
}

func TestZabbixInvestigationGuards(t *testing.T) {
	f, a, c := hostInvestigationFixture(t)
	post := func(a alertRef, actor string) int {
		return f.request("POST", "/investigations", actor, requestJSON(t, a), "key", "").Code
	}
	fake := a
	fake.Occurrence = a.Occurrence.Add(time.Second)
	if _, err := f.db.DB.Exec(`UPDATE diagnostic_zabbix_source SET health='unavailable',lease_until=?`, nowUTC().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if post(a, "admin") != 409 {
		t.Fatal("active lease after failed sync allowed stale snapshot")
	}
	if _, err := f.db.DB.Exec(`UPDATE diagnostic_zabbix_source SET health='available',lease_until=0`); err != nil {
		t.Fatal(err)
	}
	if post(fake, "admin") != 409 || post(a, "viewer") != 403 {
		t.Fatal("stale or unauthorized request")
	}
	c.empty = true
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", requestJSON(t, a), "first", ""), 202)
	f.server.processInvestigation(t.Context())
	x = decoded[investigation](t, f.request("GET", "/investigations/"+x.ID, "admin", "", "", ""), 200)
	if x.State != "needs_evidence" || x.RunID != "" {
		t.Fatalf("should not analyze alert alone %+v", x)
	}
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) { panic("unexpected model") }
	if w := f.request("POST", "/incidents/"+x.IncidentID+"/rca-runs", "admin", `{}`, "no-metrics", ""); w.Code != 409 {
		t.Fatal("manual run without numeric evidence", w.Code)
	}
	c.empty = false
	decoded[Incident](t, f.request("POST", "/incidents/"+x.IncidentID+"/collect", "admin", "", "", `"2"`), 200)
	for _, sql := range []string{`UPDATE diagnostic_zabbix_source SET snapshot=json_set(snapshot,'$.problems[0].r_eventid','88')`, `UPDATE diagnostic_zabbix_source SET synced_at=1`} {
		if _, err := f.db.DB.Exec(sql); err != nil {
			t.Fatal(err)
		}
		if post(a, "admin") != 409 {
			t.Fatal("outdated alert accepted")
		}
	}
}
