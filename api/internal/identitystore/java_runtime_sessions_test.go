package identitystore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

func TestJavaRuntimeSessionPersistenceActorScopeAndTransitions(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	session := javaruntime.Session{
		ID:     "session-1",
		Target: javaruntime.Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid-1", Container: "app", ContainerID: "containerd://abc"},
		State:  javaruntime.StateRequested, TelnetPort: 32123, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
	}
	if err := store.CreateJavaRuntimeSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetJavaRuntimeSession(ctx, session.ID, "bob"); !errors.Is(err, ErrJavaRuntimeSessionNotFound) {
		t.Fatalf("cross-actor read must be hidden as not found, got %v", err)
	}
	got, err := store.GetJavaRuntimeSession(ctx, session.ID, "alice")
	if err != nil || got.Target.PodUID != session.Target.PodUID || got.State != javaruntime.StateRequested {
		t.Fatalf("session did not round-trip: %+v, %v", got, err)
	}
	list, err := store.ListJavaRuntimeSessions(ctx, "alice", 20)
	if err != nil || len(list) != 1 || list[0].ID != session.ID {
		t.Fatalf("actor session list mismatch: %+v, %v", list, err)
	}
	emptyList, err := store.ListJavaRuntimeSessions(ctx, "bob", 20)
	if err != nil || len(emptyList) != 0 {
		t.Fatalf("empty actor list must succeed: %+v, %v", emptyList, err)
	}
	if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "alice", javaruntime.StateRequested, javaruntime.StateAuthorizing, now.Add(time.Second), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "alice", javaruntime.StateRequested, javaruntime.StateAuthorizing, now.Add(2*time.Second), "", ""); !errors.Is(err, ErrJavaRuntimeSessionConflict) {
		t.Fatalf("stale transition must conflict, got %v", err)
	}
	if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "bob", javaruntime.StateAuthorizing, javaruntime.StateInjecting, now.Add(2*time.Second), "", ""); !errors.Is(err, ErrJavaRuntimeSessionNotFound) {
		t.Fatalf("cross-actor transition must be hidden, got %v", err)
	}
}

func TestJavaRuntimeSessionPreventsConcurrentTargetSessions(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC()
	target := javaruntime.Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid-1", Container: "app", ContainerID: "containerd://abc"}
	first := javaruntime.Session{ID: "one", Target: target, State: javaruntime.StateRequested, TelnetPort: 32123, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(time.Minute)}
	second := first
	second.ID = "two"
	if err := store.CreateJavaRuntimeSession(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateJavaRuntimeSession(context.Background(), second); err == nil {
		t.Fatal("second active session for the same Pod UID/container must be rejected")
	}
	if _, err := store.TransitionJavaRuntimeSession(context.Background(), first.ID, "alice", javaruntime.StateRequested, javaruntime.StateFailed, now, "TEST", "failed"); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateJavaRuntimeSession(context.Background(), second); err != nil {
		t.Fatalf("terminal session must release target lock: %v", err)
	}
}

func TestCreateJavaRuntimeSessionRejectsInvalidTargetAndTTL(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC()
	valid := javaruntime.Session{
		ID: "session-valid", Target: javaruntime.Target{
			Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
			Container: "app", ContainerID: "containerd://abc",
		},
		State: javaruntime.StateRequested, TelnetPort: 32123, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
	}
	invalidTarget := valid
	invalidTarget.ID = "session-no-container-id"
	invalidTarget.Target.ContainerID = ""
	if err := store.CreateJavaRuntimeSession(context.Background(), invalidTarget); err == nil {
		t.Fatal("session without a stable Container ID must be rejected")
	}
	invalidTTL := valid
	invalidTTL.ID = "session-long-ttl"
	invalidTTL.ExpiresAt = now.Add(31 * time.Minute)
	if err := store.CreateJavaRuntimeSession(context.Background(), invalidTTL); err == nil {
		t.Fatal("session TTL above the policy maximum must be rejected")
	}
	if err := store.CreateJavaRuntimeSession(context.Background(), valid); err != nil {
		t.Fatalf("valid session rejected: %v", err)
	}
}

func TestExpireJavaRuntimeSessionsDoesNotAbandonRuntimeSideEffects(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	session := javaruntime.Session{
		ID:     "session-injecting",
		Target: javaruntime.Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"},
		State:  javaruntime.StateRequested, TelnetPort: 32123, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(time.Minute),
	}
	if err := store.CreateJavaRuntimeSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "alice", javaruntime.StateRequested, javaruntime.StateAuthorizing, now, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "alice", javaruntime.StateAuthorizing, javaruntime.StateInjecting, now, "", ""); err != nil {
		t.Fatal(err)
	}
	count, err := store.ExpireJavaRuntimeSessions(ctx, now.Add(2*time.Minute))
	if err != nil || count != 0 {
		t.Fatalf("runtime-side-effect state must be left for executor reconciliation, count=%d err=%v", count, err)
	}
	got, err := store.GetJavaRuntimeSession(ctx, session.ID, "alice")
	if err != nil || got.State != javaruntime.StateInjecting {
		t.Fatalf("injecting session must not be abandoned by metadata sweeper: %+v, %v", got, err)
	}
}

func TestExpireJavaRuntimeSessionsReleasesExpiredTargetLock(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	target := javaruntime.Target{
		Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
		Container: "app", ContainerID: "containerd://abc",
	}
	first := javaruntime.Session{
		ID: "session-expiring", Target: target, State: javaruntime.StateRequested, TelnetPort: 32123,
		CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(time.Minute),
	}
	if err := store.CreateJavaRuntimeSession(ctx, first); err != nil {
		t.Fatal(err)
	}
	expired, err := store.ExpireJavaRuntimeSessions(ctx, now.Add(2*time.Minute))
	if err != nil || expired != 1 {
		t.Fatalf("expected one expired session, count=%d err=%v", expired, err)
	}
	got, err := store.GetJavaRuntimeSession(ctx, first.ID, "alice")
	if err != nil || got.State != javaruntime.StateTimedOut {
		t.Fatalf("expired session state mismatch: %+v, %v", got, err)
	}
	second := first
	second.ID = "session-after-expiry"
	second.CreatedBy = "bob"
	second.CreatedAt = now.Add(2 * time.Minute)
	second.UpdatedAt = second.CreatedAt
	second.ExpiresAt = second.CreatedAt.Add(15 * time.Minute)
	if err := store.CreateJavaRuntimeSession(ctx, second); err != nil {
		t.Fatalf("expired session must release the target lock: %v", err)
	}
}

func TestExpireJavaRuntimeSessionsLeavesRuntimeSideEffectsForExplicitStop(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	session := javaruntime.Session{
		ID: "session-active", Target: javaruntime.Target{
			Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
			Container: "app", ContainerID: "containerd://abc",
		},
		State: javaruntime.StateRequested, TelnetPort: 32123, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(time.Minute),
	}
	if err := store.CreateJavaRuntimeSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	transitions := [][2]javaruntime.State{
		{javaruntime.StateRequested, javaruntime.StateAuthorizing},
		{javaruntime.StateAuthorizing, javaruntime.StateInjecting},
		{javaruntime.StateInjecting, javaruntime.StateDiscoveringPID},
		{javaruntime.StateDiscoveringPID, javaruntime.StateAttaching},
		{javaruntime.StateAttaching, javaruntime.StateReady},
		{javaruntime.StateReady, javaruntime.StatePortForwarding},
		{javaruntime.StatePortForwarding, javaruntime.StateActive},
	}
	for _, pair := range transitions {
		if _, err := store.TransitionJavaRuntimeSession(ctx, session.ID, "alice", pair[0], pair[1], now, "", ""); err != nil {
			t.Fatalf("transition %s -> %s: %v", pair[0], pair[1], err)
		}
	}
	expired, err := store.ExpireJavaRuntimeSessions(ctx, now.Add(2*time.Minute))
	if err != nil || expired != 0 {
		t.Fatalf("active session must not be auto-expired, count=%d err=%v", expired, err)
	}
	got, err := store.GetJavaRuntimeSession(ctx, session.ID, "alice")
	if err != nil || got.State != javaruntime.StateActive {
		t.Fatalf("active session must remain stoppable: %+v, %v", got, err)
	}
}

func TestJavaRuntimeSessionsReservePortsAcrossContainersInSamePod(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UTC()
	base := javaruntime.Session{
		ID: "app-session", Target: javaruntime.Target{
			Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
			Container: "app", ContainerID: "containerd://abc",
		},
		State: javaruntime.StateRequested, TelnetPort: 32123,
		CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
	}
	if err := store.CreateJavaRuntimeSession(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	sidecar := base
	sidecar.ID = "sidecar-session"
	sidecar.Target.Container = "sidecar"
	sidecar.Target.ContainerID = "containerd://def"
	sidecar.CreatedBy = "bob"
	if err := store.CreateJavaRuntimeSession(context.Background(), sidecar); err == nil {
		t.Fatal("two containers in the same Pod must not reserve the same Arthas port")
	}
	sidecar.TelnetPort++
	if err := store.CreateJavaRuntimeSession(context.Background(), sidecar); err != nil {
		t.Fatalf("different Arthas port should be available: %v", err)
	}
}

func TestScopedRuntimePolicyGatesNewSessions(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "scoped-policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	now := time.Now()
	makeSession := func(id string, ttl time.Duration) javaruntime.Session {
		return javaruntime.Session{ID: id, Target: javaruntime.Target{Cluster: "prod", Namespace: "orders", Pod: id, PodUID: id, Container: "java", ContainerID: "containerd://abc"},
			TelnetPort: 31000, CreatedBy: "operator", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(ttl), State: javaruntime.StateRequested}
	}
	save := func(policy JavaRuntimePolicy) {
		t.Helper()
		if err := store.SaveJavaRuntimePolicy(ctx, "prod", "orders", policy); err != nil {
			t.Fatal(err)
		}
	}
	policy := JavaRuntimePolicy{Enabled: true, DefaultTTLMinutes: 10, MaxActive: 1}
	save(policy)
	if err := store.CreateJavaRuntimeSession(ctx, makeSession("wrong-ttl", 15*time.Minute)); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatalf("outdated TTL allowed: %v", err)
	}
	first := makeSession("first-pod", 10*time.Minute)
	if err := store.CreateJavaRuntimeSession(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := makeSession("second-pod", 10*time.Minute)
	if err := store.CreateJavaRuntimeSession(ctx, second); !errors.Is(err, ErrJavaScopeAtCapacity) {
		t.Fatalf("namespace limit did not apply to a different pod: %v", err)
	}
	policy.Revision, policy.Enabled = 1, false
	save(policy)
	if existing, err := store.GetJavaRuntimeSession(ctx, first.ID, first.CreatedBy); err != nil || existing.State != javaruntime.StateRequested {
		t.Fatalf("policy save interrupted an existing session: %+v, %v", existing, err)
	}
	if err := store.CreateJavaRuntimeSession(ctx, second); !errors.Is(err, ErrJavaPolicyDisabled) {
		t.Fatalf("new session not blocked by disabled policy: %v", err)
	}
	policy.Revision, policy.Enabled, policy.RequireApproval = 2, true, true
	save(policy)
	if err := store.CreateJavaRuntimeSession(ctx, second); !errors.Is(err, ErrJavaApprovalUnavailable) {
		t.Fatalf("required approval not enforced at insertion: %v", err)
	}
	approved := makeSession("approved-pod", 10*time.Minute)
	approved.Target.Namespace = "tools"
	policy.Revision, policy.MaxActive = 0, 2
	if err := store.SaveJavaRuntimePolicy(ctx, "prod", "tools", policy); err != nil {
		t.Fatal(err)
	}
	approval := javaruntime.Approval{ID: "policy-approval", Target: approved.Target, Requester: approved.CreatedBy, Ticket: "TEST-1",
		DebugImage: approved.DebugImage.SessionApprovalKey(1), ExpiresAt: now.Add(time.Hour)}
	if err := store.CreateJavaApproval(ctx, approval, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReviewJavaApproval(ctx, approval.ID, "prod", "tools", "reviewer", "APPROVED", now, approval.DebugImage); err != nil {
		t.Fatal(err)
	}
	policy.Revision, policy.DefaultTTLMinutes = 1, 20
	if err := store.SaveJavaRuntimePolicy(ctx, "prod", "tools", policy); err != nil {
		t.Fatal(err)
	}
	approved.ApprovalID, approved.ExpiresAt = approval.ID, now.Add(20*time.Minute)
	if err := store.CreateJavaRuntimeSession(ctx, approved); !errors.Is(err, ErrJavaApprovalUnavailable) {
		t.Fatalf("approval survived a runtime policy revision: %v", err)
	}
}
