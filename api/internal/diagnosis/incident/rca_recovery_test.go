package incident

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestReviewExpiry(t *testing.T) {
	f := newFixture(t)
	i, _ := createFixture(t, f, "prod", "rca-test")
	path := "/incidents/" + i.ID
	i = decoded[Incident](t, f.request("POST", path+"/collect", "admin", "", "", `"1"`), 200)
	ev := decoded[Page[Evidence]](t, f.request("GET", path+"/evidence", "admin", "", "", ""), 200)
	eid := ev.Items[0].ID
	modelResult := RCAConclusion{State: "supported", Judgment: "evidence available", References: []string{eid, "fake-reference"}, Gaps: "verify", Next: "inspect status"}
	f.server.Model = func(_ context.Context, _ Incident, _ string, data []byte) (string, error) {
		if strings.Contains(string(data), "supersecret-fixture") {
			return "", errors.New("unsafe model input")
		}
		return requestJSON(t, modelResult), nil
	}
	input := requestJSON(t, RCAInput{Observation: "operator notes", EvidenceIDs: []string{eid}})
	var events []string
	f.server.Store.audit = func(_ context.Context, _ *sql.Tx, actor, kind, target string) error {
		events = append(events, kind)
		return nil
	}
	a := decoded[RCATask](t, f.request("POST", path+"/rca-runs", "admin", input, "request-one", ""), 202)
	retry := decoded[RCATask](t, f.request("POST", path+"/rca-runs", "admin", input, "request-one", ""), 202)
	if retry.ID != a.ID || a.State != "queued" {
		t.Fatalf("queue repeat: %+v", retry)
	}
	decoded[map[string]any](t, f.request("POST", path+"/rca-runs", "admin", input, "other-key", ""), 409)
	j, err := f.server.Store.claimRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_rca_run SET lease_until=1 WHERE id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.server.Store.claimRun(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	f.server.executeRCA(t.Context(), j)
	out := decoded[RCATask](t, f.request("GET", path+"/rca-runs/"+a.ID, "admin", "", "", ""), 200)
	var n int
	if err = f.db.DB.QueryRow("select count(*) from diagnostic_timeline where incident_id=? and kind like 'rca_%'", i.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 || out.State != "timed_out" || out.ErrorCode != "lease_expired" || strings.Join(events, ",") != "rca_queued,rca_rejected,rca_expired" {
		t.Fatal(n, events, out.State)
	}
	t.Logf("state=%s code=%s timeline=%d audit=%v", out.State, out.ErrorCode, n, events)
}

func TestReopenInvestigationFollowsRetry(t *testing.T) {
	f, body := investigationFixture(t)
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) { return "", context.DeadlineExceeded }
	f.server.CompareModel = f.server.Model
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "once", ""), 202)
	if !f.server.processInvestigation(t.Context()) {
		t.Fatal("investigation")
	}
	j, err := f.server.Store.claimRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(t.Context(), j)
	path := "/incidents/" + x.IncidentID + "/rca-runs"
	a := decoded[RCATask](t, f.request("GET", path+"/"+j.ID, "admin", "", "", ""), 200)
	if !a.Compare || a.State != "timed_out" {
		t.Fatal(a.State)
	}
	b := decoded[RCATask](t, f.request("POST", path, "admin", "{}", "new-run", ""), 202)
	y := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "again", ""), 202)
	if !y.Reused || y.RunID != b.ID || x.IncidentID != y.IncidentID {
		t.Fatal("wrong retry", y)
	}
	page := decoded[Page[RCATask]](t, f.request("GET", path, "admin", "", "", ""), 200)
	if len(page.Items) != 2 || page.Items[0].Actor != "admin" || len(page.Items[0].Evidence) != 0 {
		t.Fatal("summary", page)
	}
}
