package identitystore

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

func TestJavaRuntimeEvidenceOwnershipRetentionAndCap(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "runtime.db")
	store, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	now := time.Now().UTC()
	manager := javaruntime.NewManager(store)
	target := javaruntime.Target{Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "orders-uid", Container: "app", ContainerID: "containerd://abc"}
	session, err := manager.Create(ctx, target, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []javaruntime.State{
		javaruntime.StateAuthorizing, javaruntime.StateInjecting, javaruntime.StateDiscoveringPID,
		javaruntime.StateAttaching, javaruntime.StateReady, javaruntime.StateActive,
	} {
		session, err = manager.Transition(ctx, session.ID, "alice", session.State, next, "", "")
		if err != nil {
			t.Fatal(err)
		}
	}
	evidence := javaruntime.Evidence{
		ID: "other-actor", SessionID: session.ID, Template: javaruntime.JVMInfoTemplate,
		Source: target, PID: 1, Metrics: map[string]int64{"threads": 12}, CollectedAt: now,
	}
	if err := store.SaveJavaRuntimeEvidence(ctx, "bob", evidence); !errors.Is(err, ErrJavaRuntimeSessionConflict) {
		t.Fatalf("cross-owner write was not rejected: %v", err)
	}
	for i := 0; i <= maxEvidencePerSession; i++ {
		evidence.ID = fmt.Sprintf("snapshot-%03d", i)
		evidence.CollectedAt = now.Add(time.Duration(i) * time.Millisecond)
		evidence.ExpiresAt = evidence.CollectedAt.Add(javaruntime.EvidenceRetention)
		if err := store.SaveJavaRuntimeEvidence(ctx, "alice", evidence); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := manager.Transition(ctx, session.ID, "alice", session.State, javaruntime.StateStopping, "", ""); err != nil {
		t.Fatal(err)
	}
	evidence.ID = "late"
	if err := store.SaveJavaRuntimeEvidence(ctx, "alice", evidence); !errors.Is(err, ErrJavaRuntimeSessionConflict) {
		t.Fatalf("late write was not rejected: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListJavaRuntimeEvidence(ctx, session.ID, "alice", now)
	if err != nil || len(items) != maxEvidencePerSession || items[0].ID != "snapshot-100" || items[99].ID != "snapshot-001" {
		t.Fatalf("cap and ordering after restart: %d snapshots, error %v", len(items), err)
	}
	items, err = store.ListJavaRuntimeEvidence(ctx, session.ID, "bob", now)
	if err != nil || len(items) != 0 {
		t.Fatalf("cross-owner read: %d snapshots, error %v", len(items), err)
	}
	afterRetention := now.Add(javaruntime.EvidenceRetention + time.Second)
	items, err = store.ListJavaRuntimeEvidence(ctx, session.ID, "alice", afterRetention)
	if err != nil || len(items) != 0 {
		t.Fatalf("expired snapshots remained visible: %d, error %v", len(items), err)
	}
	if err := store.PruneJavaRuntimeEvidence(ctx, afterRetention); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := store.QueryRowContext(ctx, "SELECT COUNT(*) FROM java_runtime_evidence").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expiry rows remaining: %d, error %v", count, err)
	}
}
