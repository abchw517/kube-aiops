package javaruntime_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

type cleanupRuntime struct {
	javaruntime.Runtime
	agentCalls chan javaruntime.Session
	exitCalls  chan javaruntime.Session
	agentErr   error
	exitErr    error
}

func (r cleanupRuntime) CleanupAgent(_ context.Context, s javaruntime.Session) error {
	r.agentCalls <- s
	return r.agentErr
}

func (r cleanupRuntime) ExitDebugContainer(_ context.Context, s javaruntime.Session) error {
	r.exitCalls <- s
	return r.exitErr
}

func TestOrchestratorRecoveryRetainsLockUntilCleanupSucceeds(t *testing.T) {
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	manager := javaruntime.NewManager(store)
	target := javaruntime.Target{Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "orphaned-pod", Container: "app", ContainerID: "containerd://abc"}
	session, err := manager.Create(ctx, target, "alice", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	candidate := javaruntime.JVMCandidate{PID: 123, PIDNamespace: "pid:[1]", MountNamespace: "mnt:[2]", StartTimeTicks: 12}
	for _, state := range []javaruntime.State{
		javaruntime.StateAuthorizing, javaruntime.StateInjecting, javaruntime.StateDiscoveringPID,
		javaruntime.StateAttaching, javaruntime.StateReady, javaruntime.StateActive,
	} {
		session, err = manager.Transition(ctx, session.ID, "alice", session.State, state, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if state == javaruntime.StateAttaching {
			if err := store.RecordJavaRuntimeSelection(ctx, session.ID, "alice", candidate); err != nil {
				t.Fatal(err)
			}
		}
	}

	restart := func(agentErr, exitErr error, skipAgent bool, want javaruntime.State) {
		r := cleanupRuntime{agentCalls: make(chan javaruntime.Session, 1), exitCalls: make(chan javaruntime.Session, 1), agentErr: agentErr, exitErr: exitErr}
		t.Helper()
		workerCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		defer func() {
			cancel()
			<-done
		}()
		orchestrator := javaruntime.NewOrchestrator(workerCtx, store, func(javaruntime.Target) javaruntime.Runtime { return r }, nil)
		go func() { defer close(done); orchestrator.Run() }()
		if !skipAgent {
			select {
			case cleanup := <-r.agentCalls:
				if cleanup.State != javaruntime.StateStopping || cleanup.CleanupFrom != javaruntime.StateActive ||
					cleanup.SelectedJVM == nil || *cleanup.SelectedJVM != candidate {
					t.Fatalf("cleanup lost its original identity: %+v", cleanup)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("recovery did not call agent cleanup")
			}
		}
		if agentErr == nil {
			select {
			case exit := <-r.exitCalls:
				if !exit.AgentCleaned {
					t.Fatal("debug container exit must follow the agent cleanup checkpoint")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("recovery did not call debug container exit")
			}
		}
		if skipAgent && len(r.agentCalls) != 0 {
			t.Fatal("recovery repeated already checkpointed agent cleanup")
		}

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			current, err := manager.Get(ctx, session.ID, "alice")
			if err == nil && current.State == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("recovery did not reach %s", want)
	}
	restart(errors.New("exec unavailable"), nil, false, javaruntime.StateStopping)
	if _, err := manager.Create(ctx, target, "bob", time.Minute); !errors.Is(err, identitystore.ErrJavaRuntimeSessionConflict) {
		t.Fatalf("target lock released before cleanup: %v", err)
	}
	restart(nil, errors.New("debug exit not confirmed"), false, javaruntime.StateStopping)
	if _, err := manager.Create(ctx, target, "bob", time.Minute); !errors.Is(err, identitystore.ErrJavaRuntimeSessionConflict) {
		t.Fatalf("target lock released before the debug container exited: %v", err)
	}
	restart(nil, nil, true, javaruntime.StateStale)
	if _, err := manager.Create(ctx, target, "bob", time.Minute); err != nil {
		t.Fatalf("target lock retained after cleanup: %v", err)
	}
}

func TestRecoveryOnlyBlocksNewSessionBeforeStorage(t *testing.T) {
	orchestrator := javaruntime.NewOrchestrator(context.Background(), nil, func(javaruntime.Target) javaruntime.Runtime { return javaruntime.KubernetesRuntime{} }, nil)
	orchestrator.RecoveryOnly = true
	if !orchestrator.Configured(javaruntime.Target{}) || orchestrator.Available(javaruntime.Target{}) {
		t.Fatal("configured recovery worker unexpectedly accepts new sessions")
	}
	if _, err := orchestrator.Create(context.Background(), javaruntime.Target{}, "operator", time.Minute, nil); err != javaruntime.ErrRuntimeUnavailable {
		t.Fatalf("unexpected create result: %v", err)
	}
}
