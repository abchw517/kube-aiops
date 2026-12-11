package identitystore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

func TestJavaSessionTTLPrecedenceAndPinnedAdmission(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "ttl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target := javaruntime.Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", Container: "app", PodUID: "pod-uid", ContainerID: "containerd://abc"}
	scope := javaruntime.SessionTTLScope{Environment: "production", Application: "orders-api"}
	resolve := func(target javaruntime.Target, scope javaruntime.SessionTTLScope) javaruntime.SessionTTLRule {
		t.Helper()
		rules, err := store.ResolveJavaTTL(ctx, target, scope)
		if err != nil || len(rules) == 0 {
			t.Fatalf("resolve %v: %v", target, err)
		}
		return rules[0]
	}
	save := func(r javaruntime.SessionTTLRule, remove bool) {
		t.Helper()
		if err := store.SaveJavaTTLRule(ctx, r, remove, "local:admin"); err != nil {
			t.Fatal(err)
		}
	}
	if got := resolve(target, scope); got.Level != "default" || got.Minutes != 15 {
		t.Fatal(got)
	}
	if err := store.SaveJavaRuntimePolicy(ctx, target.Cluster, target.Namespace, JavaRuntimePolicy{Enabled: true, DefaultTTLMinutes: 12, MaxActive: 3}); err != nil {
		t.Fatal(err)
	}
	if got := resolve(target, scope); got.Level != "namespace" || got.Minutes != 12 {
		t.Fatal(got)
	}
	for _, rule := range []javaruntime.SessionTTLRule{
		{Level: "global", Minutes: 16},
		{Level: "environment", Environment: "production", Minutes: 18},
		{Level: "cluster", Cluster: "prod", Minutes: 22},
		{Level: "application", Cluster: "prod", Namespace: "orders", Application: "orders-api", Minutes: 29},
	} {
		save(rule, false)
		if got := resolve(target, scope); got.Level != rule.Level || got.Minutes != rule.Minutes {
			t.Fatalf("rule %s got %+v", rule.Level, got)
		}
	}
	other := target
	other.Namespace = "billing"
	if got := resolve(other, scope); got.Level != "cluster" || got.Minutes != 22 {
		t.Fatal(got)
	}
	other.Cluster = "other"
	if got := resolve(other, scope); got.Level != "environment" || got.Minutes != 18 {
		t.Fatal(got)
	}
	if got := resolve(other, javaruntime.SessionTTLScope{}); got.Level != "global" || got.Minutes != 16 {
		t.Fatal(got)
	}
	match := resolve(target, scope)
	now := time.Now().UTC()
	session := javaruntime.Session{ID: "session-ttl-1", Target: target, State: javaruntime.StateRequested, TelnetPort: 32123,
		CreatedBy: "local:admin", CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(29 * time.Minute), TTLPolicy: &match}
	admission := javaruntime.WithSessionTTL(ctx, scope, match)
	if err := store.CreateJavaRuntimeSession(admission, session); err != nil {
		t.Fatal(err)
	}
	save(match, true)
	if got := resolve(target, scope); got.Level != "cluster" || got.Minutes != 22 {
		t.Fatal(got)
	}
	if got, err := store.GetJavaRuntimeSession(ctx, session.ID, session.CreatedBy); err != nil || got.TTLPolicy == nil || *got.TTLPolicy != match || !got.ExpiresAt.Equal(session.ExpiresAt) {
		t.Fatalf("stored TTL changed: %+v, %v", got, err)
	}
	session.ID = "session-ttl-2"
	if err := store.CreateJavaRuntimeSession(admission, session); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatalf("obsolete admission: %v", err)
	}
	recreated := match
	recreated.Revision = 0
	save(recreated, false)
	if err := store.SaveJavaTTLRule(ctx, match, true, "local:admin"); !errors.Is(err, ErrJavaPolicyChanged) {
		t.Fatalf("old revision deleted recreated policy: %v", err)
	}
}
