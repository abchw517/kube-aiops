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
		State:  javaruntime.StateRequested, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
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
	first := javaruntime.Session{ID: "one", Target: target, State: javaruntime.StateRequested, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(time.Minute)}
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
