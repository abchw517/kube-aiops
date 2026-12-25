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
