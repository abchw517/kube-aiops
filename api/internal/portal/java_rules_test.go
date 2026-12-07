package portal

import (
	"path/filepath"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

func TestJavaRuleRevisionsInheritanceAndConcurrentWrites(t *testing.T) {
	ctx := t.Context()
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := kubernetes.DefaultJavaRules()
	publish := func(cluster, namespace string, input javaRulesRequest) int64 {
		t.Helper()
		version, err := saveJavaRuleRevision(ctx, store, cluster, namespace, "local:admin", input)
		if err != nil {
			t.Fatal(err)
		}
		return version
	}
	resolve := func(cluster, namespace string) javaRuleSnapshot {
		t.Helper()
		snapshot, err := loadJavaRuleSnapshot(ctx, store, cluster, namespace)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	global := publish("", "", javaRulesRequest{Config: &config})
	snapshot := resolve("dev", "dev-bae")
	if snapshot.Version != global || snapshot.ScopeVersion != 0 || !snapshot.Inherited {
		t.Fatalf("inherited: %+v", snapshot)
	}
	scoped := publish("dev", "dev-bae", javaRulesRequest{Version: global, Config: &config})
	if scoped <= global {
		t.Fatalf("scoped version %d", scoped)
	}
	if stale := publish("dev", "dev-bae", javaRulesRequest{Version: global, Config: &config}); stale != 0 {
		t.Fatalf("accepted stale version %d", stale)
	}
	next := publish("", "", javaRulesRequest{Version: global, ScopeVersion: global, Config: &config})
	if current := resolve("dev", "dev-bae"); current.Version != scoped || current.Inherited {
		t.Fatalf("override: %+v", current)
	}
	inherited := publish("dev", "dev-bae", javaRulesRequest{Version: scoped, ScopeVersion: scoped, Inherit: true})
	if current := resolve("dev", "dev-bae"); current.Version != next || current.ScopeVersion != inherited || !current.Inherited {
		t.Fatalf("reverted: %+v", current)
	}
}
