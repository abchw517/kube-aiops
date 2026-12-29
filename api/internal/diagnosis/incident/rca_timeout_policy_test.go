package incident

import (
	"context"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

func TestZabbixRCAUsesClaimedTimeoutPolicy(t *testing.T) {
	f, a, _ := hostInvestigationFixtureFor(t, true)
	ctx := t.Context()
	p := holmes.DefaultTimeoutPolicy()
	p.RCAModelSeconds = 180
	p.RCATaskSeconds = 225
	p.RCALeaseSeconds = 260
	p.SlotWaitSeconds = 15
	policy := holmes.Entry[holmes.TimeoutPolicy]{Version: 7, Data: p}
	f.server.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Fatal("expected compare")
		return "", nil
	}
	f.server.CompareModel = func(ctx context.Context, _ Incident, _ string, _ []byte) (string, error) {
		got, err := holmes.EffectiveTimeoutPolicy(ctx)
		if err != nil || got != policy {
			t.Fatal(got, err)
		}
		deadline, ok := ctx.Deadline()
		if left := time.Until(deadline); !ok || left < 224*time.Second || left > 225*time.Second {
			t.Fatal(left, ok)
		}
		return "", context.DeadlineExceeded
	}
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", requestJSON(t, a), "policy-claim", ""), 202)
	if !f.server.processInvestigation(ctx) {
		t.Fatal("not queued")
	}
	j, err := f.server.Store.claimLaneWithPolicy(ctx, allLanes, policy)
	if err != nil {
		t.Fatal(err)
	}
	var started, lease int64
	if err = f.db.DB.QueryRow("SELECT started_at,lease_until FROM diagnostic_rca_run WHERE id=?", j.ID).Scan(&started, &lease); err != nil || lease-started != 260000 {
		t.Fatal(started, lease, err)
	}
	// An updated policy passed in the parent must never shorten a claimed run.
	changed := holmes.Entry[holmes.TimeoutPolicy]{Version: 8, Data: holmes.DefaultTimeoutPolicy()}
	f.server.executeRCA(holmes.WithTimeoutPolicy(ctx, changed), j)
	task := decoded[RCATask](t, f.request("GET", "/incidents/"+x.IncidentID+"/rca-runs/"+j.ID, "admin", "", "", ""), 200)
	if task.State != "timed_out" || task.ErrorCode != "model_timeout" || len(task.Evidence) != 2 {
		t.Fatal(task)
	}
}
