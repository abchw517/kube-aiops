package javaruntime

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type discoveryTransportFunc func(context.Context, Target, string, io.Writer, io.Writer) error

func (f discoveryTransportFunc) DiscoverJVM(ctx context.Context, target Target, debug string, stdout, stderr io.Writer) error {
	return f(ctx, target, debug, stdout, stderr)
}

func TestDiscoverCandidates(t *testing.T) {
	now := time.Now()
	session := Session{
		ID: "abc", CreatedBy: "alice", State: StateDiscoveringPID, ExpiresAt: now.Add(time.Minute),
		Target: Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "uid", Container: "app", ContainerID: "containerd://abc"},
	}
	const row = "1\tpid:[1]\tmnt:[2]\t12345\n"
	calls := 0
	transport := discoveryTransportFunc(func(ctx context.Context, target Target, debug string, stdout, stderr io.Writer) error {
		calls++
		if target != session.Target || debug != "arthas-abc" {
			t.Fatal("unexpected execution target")
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 15*time.Second {
			t.Fatal("missing bounded execution deadline")
		}
		_, err := io.WriteString(stdout, row)
		return err
	})
	items, err := DiscoverCandidates(context.Background(), transport, session, "arthas-abc", now)
	if err != nil || len(items) != 1 || items[0].PID != 1 {
		t.Fatalf("unexpected result: %+v %v", items, err)
	}
	for _, invalid := range []Session{
		{ID: "abc", CreatedBy: "alice", State: StateActive, Target: session.Target, ExpiresAt: session.ExpiresAt},
		{ID: "abc", CreatedBy: "alice", State: StateDiscoveringPID, Target: session.Target, ExpiresAt: now},
	} {
		if _, err := DiscoverCandidates(context.Background(), transport, invalid, "arthas-abc", now); err == nil {
			t.Fatal("invalid session accepted")
		}
	}
	if _, err := DiscoverCandidates(context.Background(), transport, session, "other", now); err == nil {
		t.Fatal("unbound debug container accepted")
	}
	if calls != 1 {
		t.Fatalf("unexpected transport call count: %d", calls)
	}
	if _, err := DiscoverCandidates(context.Background(), nil, session, "arthas-abc", now); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("missing transport did not fail closed: %v", err)
	}
	for _, stream := range []string{"stdout", "stderr"} {
		overflow := discoveryTransportFunc(func(_ context.Context, _ Target, _ string, stdout, stderr io.Writer) error {
			if stream == "stdout" {
				_, _ = io.WriteString(stdout, strings.Repeat("x", MaxDiscoveryBytes+1))
			} else {
				_, _ = io.WriteString(stderr, strings.Repeat("x", 4097))
			}
			return nil
		})
		if _, err := DiscoverCandidates(context.Background(), overflow, session, "arthas-abc", now); !errors.Is(err, ErrDiscoveryOutputLimit) {
			t.Fatalf("overflow accepted: %v", err)
		}
	}
	failed := discoveryTransportFunc(func(_ context.Context, _ Target, _ string, stdout, stderr io.Writer) error {
		_, _ = io.WriteString(stdout, row)
		return errors.New("remote exit 3")
	})
	if _, err := DiscoverCandidates(context.Background(), failed, session, "arthas-abc", now); !errors.Is(err, ErrDiscoveryFailed) {
		t.Fatalf("partial failed discovery accepted: %v", err)
	}
}
