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
