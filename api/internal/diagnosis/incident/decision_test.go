package incident

import (
	"encoding/json"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
	"testing"
	"time"
)

func TestDecisionPreviewScopeAndTrace(t *testing.T) {
	f, i, _, task := comparisonFixture(t)
	x := task.Revisions[0].Conclusion.Comparison.Decision
	if x == nil || x.Version != 1 || len(x.Branches) != 5 {
		t.Fatal(x)
	}
	url := "/incidents/" + i.ID + "/decision-tree/preview"
	id := task.Evidence[0].ID
	post := func(actor string, ids ...string) int {
		return f.request("POST", url, actor, requestJSON(t, map[string]any{"evidenceIds": ids}), "", "").Code
	}
	if post("admin", id) != 200 || post("viewer", id) != 403 || post("admin", id, id) != 400 || post("admin", "foreign") != 404 {
		t.Fatal("incorrect preview authorization or validation")
	}
	now := nowUTC()
	signal := func(value float64, unit correlation.SignalUnit, age time.Duration, key string) rcaEvidence {
		raw, _ := json.Marshal(correlation.CorrelationSignal{Resource: &i.Resource, Name: "pod_cpu_throttled_ratio", Value: &value, Unit: unit, Source: "prometheus", Type: "metric"})
		return rcaEvidence{Evidence: Evidence{ID: key, ObservedAt: now.Add(-age), Source: "prometheus", Kind: "metric"}, Signal: raw}
	}
	ev := []rcaEvidence{signal(.20, "ratio", 0, "threshold"), signal(.19, "ratio", 0, "low"), signal(90, "percent", 0, "wrong-unit"), signal(.9, "ratio", 31*time.Minute, "old")}
	got := traceDecision(i, ev, now, 1, defaultRules())
	b := got.Branches[0]
	if len(b.Matched) != 1 || b.Matched[0] != "threshold" || len(b.Below) != 1 || b.Below[0] != "low" || len(got.Excluded) != 1 {
		t.Fatal(got)
	}
	i.Resource.Name = "other"
	if len(traceDecision(i, ev, now, 1, defaultRules()).Excluded) != 4 {
		t.Fatal("cross resource")
	}
}

func TestDecisionVersionsAndIsolation(t *testing.T) {
	f, i, _, task := comparisonFixture(t)
	ctx := t.Context()
	db := f.server.Store.db
	if _, err := db.Exec("UPDATE diagnostic_incident SET business='shop' WHERE id=?", i.ID); err != nil {
		t.Fatal(err)
	}
	i, err := f.server.Store.Get(ctx, i.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := "/incidents/" + i.ID + "/decision-tree"
	get := func() DecisionCatalog {
		return decoded[DecisionCatalog](t, f.request("GET", path, "admin", "", "", ""), 200)
	}
	v := get()
	if !v.CanWrite || v.History[0].Version != 1 {
		t.Fatal(v)
	}
	publish := func(actor string, version string, rules []DecisionRule, status int) {
		t.Helper()
		w := f.request("PATCH", path, actor, requestJSON(t, DecisionChange{Rules: rules, Reason: "调整阈值"}), "", version)
		if w.Code != status {
			t.Fatalf("got %d want %d %s", w.Code, status, w.Body.String())
		}
	}
	rules := defaultRules()
	rules[0].Title = "限流复核"
	publish("viewer", `"1"`, rules, 403)
	publish("admin", `"1"`, rules, 200)
	publish("admin", `"1"`, rules, 412)
	if get().History[0].Rules[0].Title != "限流复核" {
		t.Fatal("publish lost")
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("DELETE FROM diagnostic_decision_run WHERE run_id=?", task.ID); err == nil {
		err = freezeDecision(ctx, tx, i, task.ID)
	}
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	publish("admin", `"2"`, v.History[0].Rules, 200)
	frozen, err := frozenDecision(ctx, db, task.ID)
	if err != nil || frozen.Version != 2 || get().History[0].Version != 3 {
		t.Fatal("version drift", err)
	}
	other := i
	other.Scope.Namespace = "different"
	h, err := decisionHistory(ctx, db, other, 1)
	if err != nil || h[0].Version != 1 {
		t.Fatal("cross namespace")
	}
	rules[0].Source = "shell"
	publish("admin", `"3"`, rules, 400)
}
