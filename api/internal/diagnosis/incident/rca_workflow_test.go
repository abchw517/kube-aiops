package incident

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func comparisonFixture(t *testing.T) (fixture, Incident, string, RCATask) {
	t.Helper()
	f := newFixture(t)
	i, _ := createFixture(t, f, "prod", "new-investigation")
	path := "/incidents/" + i.ID
	i = decoded[Incident](t, f.request("POST", path+"/collect", "admin", "", "", `"1"`), 200)
	ev := decoded[Page[Evidence]](t, f.request("GET", path+"/evidence", "admin", "", "", ""), 200)
	ids := []string{ev.Items[0].ID, ev.Items[1].ID}
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Fatal("used single mode")
		return "", nil
	}
	f.server.CompareModel = func(_ context.Context, _ Incident, prompt string, _ []byte) (string, error) {
		if !strings.Contains(prompt, "candidates") {
			t.Fatal("missing comparison prompt")
		}
		return requestJSON(t, map[string]any{
			"state": "supported", "judgment": "可核对", "references": ids, "gaps": "副本", "next": "核查",
			"comparison": map[string]any{"review": map[string]string{"decision": "confirm"}},
			"candidates": []any{
				map[string]any{"title": "假设一", "support": ids[:1], "against": ids[1:], "steps": "核查", "risk": "风险", "verify": "验证", "rollback": "回退", "score": 100, "id": "X"},
				RCAOption{Title: "假设二", Support: ids, Against: []string{}, Steps: "核查", Risk: "风险", Verify: "验证", Rollback: "回退"},
				RCAOption{Title: "伪造", Support: []string{ids[0], "foreign"}, Against: []string{}, Steps: "核查", Risk: "风险", Verify: "验证", Rollback: "回退"},
			},
		}), nil
	}
	run := decoded[RCATask](t, f.request("POST", path+"/rca-runs", "admin", requestJSON(t, RCAInput{Compare: true, EvidenceIDs: ids}), "new-comparison", ""), 202)
	j, err := f.server.Store.claimRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(t.Context(), j)
	path += "/rca-runs/" + run.ID
	task := decoded[RCATask](t, f.request("GET", path, "admin", "", "", ""), 200)
	if len(task.Revisions) != 1 || task.Revisions[0].Conclusion.Comparison == nil {
		t.Fatalf("comparison missing: %+v", task)
	}
	return f, i, path, task
}

func TestComparisonWorkflow(t *testing.T) {
	f, _, path, task := comparisonFixture(t)
	c := task.Revisions[0].Conclusion
	x := c.Comparison
	if x.Review != nil || len(x.Candidates) != 2 || x.Candidates[0].ID != "H2" || x.Candidates[1].Score.Total >= x.Candidates[0].Score.Total || x.Rejected != 1 || c.KnowledgeSummary() != "" {
		t.Fatalf("untrusted result: %+v", x)
	}
	edit := func(version int, in RCAWorkflowInput, status int) RCARevision {
		t.Helper()
		w := f.request("PATCH", path+"/workflow", "admin", requestJSON(t, in), "", fmt.Sprintf(`"%d"`, version))
		return decoded[RCARevision](t, w, status)
	}
	confirm := RCAWorkflowInput{Decision: "confirm", CandidateID: "H2", Reason: "两类证据一致"}
	if w := f.request("PATCH", path+"/workflow", "viewer", requestJSON(t, confirm), "", `"3"`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	c.Comparison = nil
	if w := f.request("PATCH", path+"/conclusion", "admin", requestJSON(t, c), "", `"3"`); w.Code != 409 {
		t.Fatalf("legacy edit bypass: %d", w.Code)
	}
	edit(3, RCAWorkflowInput{Decision: "confirm", CandidateID: "H2"}, 400)
	edit(3, RCAWorkflowInput{Decision: "confirm", CandidateID: "H99", Reason: "x"}, 400)
	edit(3, RCAWorkflowInput{Decision: "record"}, 409)
	r := edit(3, confirm, 200)
	if r.Conclusion.Judgment != "假设二" || r.Conclusion.Comparison.Review.Actor != "admin" || r.Conclusion.KnowledgeSummary() != "" {
		t.Fatalf("review: %+v", r)
	}
	edit(3, confirm, 412)
	edit(4, confirm, 409)
	now := nowUTC().Add(-time.Second)
	a := RCAWorkflowInput{Decision: "record", Receipt: &RCAReceipt{Ticket: "CHG-123", Before: "10%", After: "1%", Actual: "已手工验证", Outcome: "unknown", StartedAt: now.Add(-time.Hour), EndedAt: now, Rollback: "无"}}
	original := f.server.Authorize
	f.server.Authorize = func(ctx context.Context, p identity.Principal, code string, scope Scope, global bool) (bool, error) {
		if code == UpdatePermission {
			return false, nil
		}
		return original(ctx, p, code, scope, global)
	}
	edit(4, a, http.StatusForbidden)
	f.server.Authorize = original
	if edit(4, a, 200).Conclusion.KnowledgeSummary() != "" {
		t.Fatal("unknown became verified")
	}
	a.Receipt.Outcome = "verified"
	a.Receipt.EndedAt = now.Add(-365 * 24 * time.Hour)
	start := a.Receipt.StartedAt
	a.Receipt.StartedAt = a.Receipt.EndedAt.Add(-time.Minute)
	edit(5, a, 400)
	a.Receipt.StartedAt = start
	a.Receipt.EndedAt = now.Add(time.Hour)
	edit(5, a, 400)
	a.Receipt.EndedAt = now
	r = edit(5, a, 200)
	if !strings.Contains(r.Conclusion.KnowledgeSummary(), "已手工验证") {
		t.Fatal("missing action")
	}
	edit(6, a, 409)
	task = decoded[RCATask](t, f.request("GET", path, "admin", "", "", ""), 200)
	if len(task.Revisions) != 4 || task.Revisions[3].Conclusion.Comparison.Review != nil {
		t.Fatal("history overwritten")
	}
	q, err := decisionQuality(t.Context(), f.server.Store.db, task.IncidentID)
	if err != nil || q != (DecisionQuality{Runs: 1, Reviewed: 1, Accepted: 1, First: 1, Verified: 1}) {
		t.Fatalf("duplicate or missing review: %+v %v", q, err)
	}
	if _, err = f.server.Store.db.Exec("DELETE FROM diagnostic_evidence WHERE incident_id=?", task.IncidentID); err != nil {
		t.Fatal(err)
	}
	q, err = decisionQuality(t.Context(), f.server.Store.db, task.IncidentID)
	if err != nil || q.Runs != 0 {
		t.Fatal("inaccessible snapshots counted", q, err)
	}
}

func TestComparisonInvalidationAndAbstention(t *testing.T) {
	f, i, path, task := comparisonFixture(t)
	j, err := readRun(t.Context(), f.db.DB, i.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	opt := task.Revisions[0].Conclusion.Comparison.Candidates[0].RCAOption
	for _, in := range []RCAWorkflowInput{{Decision: "return", Reason: "缺少反例"}, {Decision: "inconclusive", Reason: "不足"}} {
		c := RCAConclusion{Comparison: rankOptions(i, i.Version, j.Snapshots, []RCAOption{opt}, nowUTC())}
		if _, err = advanceWorkflow(&c, in, j.Snapshots, "user", nowUTC()); err != nil || c.State != "insufficient" || c.KnowledgeSummary() != "" {
			t.Fatal("abstention", err)
		}
	}
	if len(rankOptions(i, i.Version, j.Snapshots, []RCAOption{opt}, nowUTC().Add(time.Hour)).Candidates) > 0 {
		t.Fatal("expired evidence")
	}
	opt.Against = opt.Support
	if len(rankOptions(i, i.Version, j.Snapshots, []RCAOption{opt}, nowUTC()).Candidates) > 0 {
		t.Fatal("conflicting references")
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_incident SET version=version+1 WHERE id=?", i.ID); err != nil {
		t.Fatal(err)
	}
	w := f.request("PATCH", path+"/workflow", "admin", `{"decision":"confirm","candidateId":"H2","reason":"test"}`, "", `"3"`)
	if w.Code != 409 {
		t.Fatalf("stale decision %d", w.Code)
	}
	out := decoded[RCATask](t, f.request("GET", path, "admin", "", "", ""), 200)
	if out.Version != 3 {
		t.Fatal("stale update leaked")
	}
}

func TestComparisonReviewIsolation(t *testing.T) {
	f, i, path, task := comparisonFixture(t)
	detail := decoded[Detail](t, f.request("GET", "/incidents/"+i.ID, "admin", "", "", ""), 200)
	if len(detail.Extensions) != 7 || !detail.Actions.RCA["compare"] {
		t.Fatal("missing extensions or opt-in")
	}
	seen := map[string]bool{}
	for _, v := range detail.Extensions {
		if v.State != "reserved" || seen[v.ID] {
			t.Fatal(v)
		}
		seen[v.ID] = true
	}
	j, err := readRun(t.Context(), f.db.DB, i.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := task.Revisions[0].Conclusion
	if _, err = advanceWorkflow(&c, RCAWorkflowInput{Decision: "confirm", Reason: "核查", CandidateID: "H2"}, j.Snapshots, "admin", nowUTC().Add(time.Hour)); err == nil {
		t.Fatal("stale review accepted")
	}
	for _, outcome := range []string{"failed", "rolled_back"} {
		copy := *c.Comparison
		copy.Review = &RCAReview{Decision: "confirm", CandidateID: "H2"}
		result := RCAConclusion{Comparison: &copy}
		now := nowUTC()
		receipt := RCAWorkflowInput{Decision: "record", Receipt: &RCAReceipt{Ticket: "C1", Actual: "a", Before: "b", After: "c", Outcome: outcome, Rollback: "r", StartedAt: now.Add(-time.Minute), EndedAt: now}}
		if _, err = advanceWorkflow(&result, receipt, j.Snapshots, "user", now); err != nil || result.State != "conflicting" || result.KnowledgeSummary() != "" {
			t.Fatal("negative verification", err)
		}
		if _, err = advanceWorkflow(&result, receipt, j.Snapshots, "user", now); err == nil {
			t.Fatal("receipt overwritten")
		}
	}
	// Only one reviewer may advance the same version.
	statuses := make(chan int, 2)
	for range 2 {
		go func() {
			statuses <- f.request("PATCH", path+"/workflow", "admin", `{"decision":"confirm","candidateId":"H2","reason":"private-comment"}`, "", `"3"`).Code
		}()
	}
	a, b := <-statuses, <-statuses
	if !(a == 200 && b == 412 || b == 200 && a == 412) {
		t.Fatalf("concurrent status %d %d", a, b)
	}
	f.server.Model = func(_ context.Context, _ Incident, _ string, data []byte) (string, error) {
		if strings.Contains(string(data), "private-comment") || strings.Contains(string(data), `"comparison"`) {
			t.Fatal("review details sent to model")
		}
		return `{"state":"insufficient","judgment":"待查","gaps":"日志","next":"补采","references":[]}`, nil
	}
	decoded[RCAConclusion](t, f.request("POST", path+"/questions", "admin", `{"version":4,"question":"下一步"}`, "", ""), 200)
}

func TestComparisonScoreSources(t *testing.T) {
	f, i, _, task := comparisonFixture(t)
	j, err := readRun(t.Context(), f.db.DB, i.ID, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	opt := task.Revisions[0].Conclusion.Comparison.Candidates[0].RCAOption
	now := nowUTC()
	sources := []string{"prometheus", "alertmanager", "webhook", "kubernetes-events", "victorialogs"}
	kinds := []string{"metric", "alert", "alert", "event", "log"}
	snapshots := []rcaEvidence{}
	for n, src := range sources {
		v := j.Snapshots[0]
		v.ID = src
		v.Kind = kinds[n]
		v.Source = src
		v.Signal = []byte(requestJSON(t, map[string]any{"source": src, "resource": i.Resource, "type": v.Kind}))
		snapshots = append(snapshots, v)
	}
	for n, want := range []int{50, 50, 50, 60, 70} {
		opt.Support = sources[:n+1]
		x := rankOptions(i, i.Version, snapshots, []RCAOption{opt}, now)
		if len(x.Candidates) != 1 || x.Candidates[0].Score.Total != want {
			t.Fatalf("rank %d: %+v", n, x)
		}
	}
	snapshots[0].Kind = "log"
	if len(rankOptions(i, i.Version, snapshots, []RCAOption{opt}, now).Candidates) != 0 {
		t.Fatal("forged kind accepted")
	}
}

func TestRCAAvailabilitySeparatesAccessAndBinding(t *testing.T) {
	f := newFixture(t)
	item, _ := createFixture(t, f, "prod", "access-test")
	path := "/incidents/" + item.ID
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Fatal("unexpected model call")
		return "", nil
	}
	f.server.CompareModel = f.server.Model
	checks := 0
	f.server.ModelAvailable = func(Incident) bool { checks++; return false }
	detail := func(account string) Detail {
		return decoded[Detail](t, f.request("GET", path, account, "", "", ""), 200)
	}
	if d := detail("viewer"); len(d.Actions.RCA) != 0 || len(d.Extensions) != 0 || checks != 0 {
		t.Fatal("evidence access required")
	}
	if caps := detail("admin").Actions.RCA; !caps["runAuthorized"] || caps["run"] || caps["compare"] || !caps["read"] {
		t.Fatal(caps)
	}
	if w := f.request("POST", path+"/rca-runs", "admin", `{"observation":"test"}`, "unbound", ""); w.Code != 503 {
		t.Fatal(w.Code)
	}
	original := f.server.Authorize
	f.server.Authorize = func(ctx context.Context, p identity.Principal, code string, scope Scope, global bool) (bool, error) {
		if code == RCARun {
			return false, nil
		}
		return original(ctx, p, code, scope, global)
	}
	before := checks
	if caps := detail("admin").Actions.RCA; caps["runAuthorized"] || caps["run"] || !caps["read"] || checks != before {
		t.Fatalf("read-only account probed binding: %v", caps)
	}
}
