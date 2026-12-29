package holmes

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestTimeoutPolicyValidation(t *testing.T) {
	p := DefaultTimeoutPolicy()
	if p != (TimeoutPolicy{45, 120, 150, 180, 10, 4}) || p.Validate() != nil {
		t.Fatal(p)
	}
	for _, edit := range []func(*TimeoutPolicy){
		func(p *TimeoutPolicy) { p.SyncSeconds = 121 },
		func(p *TimeoutPolicy) { p.RCAModelSeconds = 601 },
		func(p *TimeoutPolicy) { p.RCATaskSeconds = 149 },
		func(p *TimeoutPolicy) { p.RCALeaseSeconds = 179 },
		func(p *TimeoutPolicy) { p.SlotWaitSeconds = -1 },
		func(p *TimeoutPolicy) { p.Concurrency = 17 },
	} {
		bad := p
		edit(&bad)
		if bad.Validate() == nil {
			t.Fatal("invalid accepted", bad)
		}
	}
}

func TestTimeoutPolicyPersistenceSnapshotAndAudit(t *testing.T) {
	db, err := identitystore.Open(t.TempDir() + "/timeout.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w, err := OpenWorkspace(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithWorkspace(t.Context(), w, nil)
	initial, err := EffectiveTimeoutPolicy(ctx)
	if err != nil || initial.Version != 0 {
		t.Fatal(initial, err)
	}
	snapshot := WithTimeoutPolicy(ctx, initial)
	p := initial.Data
	p.SyncSeconds = 60
	p.RCAModelSeconds = 180
	p.RCATaskSeconds = 210
	p.RCALeaseSeconds = 240
	if _, err = SaveTimeoutPolicy(ctx, w, 0, p, "admin", func(context.Context, *sql.Tx, string, string, string) error { return errors.New("audit failed") }); err == nil {
		t.Fatal("audit failure ignored")
	}
	rolledBack, err := LoadTimeoutPolicy(ctx, w)
	if err != nil || rolledBack != initial {
		t.Fatal(rolledBack, err)
	}
	var audits int
	audit := func(_ context.Context, _ *sql.Tx, actor, action, target string) error {
		if actor != "admin" || action != "timeout_policy_saved" || target == "" {
			t.Fatal(actor, action, target)
		}
		audits++
		return nil
	}
	saved, err := SaveTimeoutPolicy(ctx, w, 0, p, "admin", audit)
	if err != nil || saved.Version != 1 {
		t.Fatal(saved, err)
	}
	if _, err = SaveTimeoutPolicy(ctx, w, 0, p, "admin", audit); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = SaveTimeoutPolicy(ctx, w, 1, p, "admin", audit); err != nil || audits != 1 {
		t.Fatal(audits, err)
	}
	reopened, err := OpenWorkspace(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	live, err := EffectiveTimeoutPolicy(WithWorkspace(ctx, reopened, nil))
	if err != nil || live != saved || live.Data.SyncTimeout() != 60*time.Second || live.Data.ModelTimeout() != 180*time.Second {
		t.Fatal(live, err)
	}
	old, err := EffectiveTimeoutPolicy(snapshot)
	if err != nil || old != initial {
		t.Fatal("snapshot changed", old, err)
	}
}

func TestSlotPoolLiveCapacityAndDrain(t *testing.T) {
	db, err := identitystore.Open(t.TempDir() + "/slots.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w, err := OpenWorkspace(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithWorkspace(t.Context(), w, nil)
	audit := func(context.Context, *sql.Tx, string, string, string) error { return nil }
	p := DefaultTimeoutPolicy()
	p.Concurrency = 2
	if _, err = SaveTimeoutPolicy(ctx, w, 0, p, "admin", audit); err != nil {
		t.Fatal(err)
	}
	pool := slotPool{changed: make(chan struct{})}
	for range 2 {
		if err = pool.acquire(ctx, 0); err != nil {
			t.Fatal(err)
		}
	}
	var busy *ChatError
	if err = pool.acquire(ctx, 0); !errors.As(err, &busy) || busy.Code != "HOLMES_CHAT_BUSY" {
		t.Fatal(err)
	}
	p.Concurrency = 1
	if _, err = SaveTimeoutPolicy(ctx, w, 1, p, "admin", audit); err != nil {
		t.Fatal(err)
	}
	pool.release()
	if err = pool.acquire(ctx, 0); !errors.As(err, &busy) {
		t.Fatal("lowered cap failed", err)
	}
	pool.release()
	if err = pool.acquire(ctx, 0); err != nil {
		t.Fatal(err)
	}
	defer pool.release()
	p.Concurrency = 3
	if _, err = SaveTimeoutPolicy(ctx, w, 2, p, "admin", audit); err != nil {
		t.Fatal(err)
	}
	if err = pool.acquire(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	pool.release()
}
