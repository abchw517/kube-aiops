package portal

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestJavaMetricsReportsStuckCleanup(t *testing.T) {
	ctx := t.Context()
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target := javaruntime.Target{Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "uid", Container: "app", ContainerID: "containerd://abc"}
	now := time.Now()
	manager := javaruntime.NewManager(store)
	session, err := manager.Create(ctx, target, "metrics-lab", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExecContext(ctx, "UPDATE java_runtime_sessions SET state=?,updated_at=?,expires_at=? WHERE id=?",
		javaruntime.StateStopping, now.Add(-3*time.Minute).UnixMilli(), now.Add(-time.Minute).UnixMilli(), session.ID); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := collectJavaMetrics(ctx, store, now, &out); err != nil {
		t.Fatal(err)
	}
	for _, metric := range []string{
		"kube_aiops_java_runtime_cleanup_oldest_seconds 180",
		"kube_aiops_java_runtime_expired_unfinished_sessions 1",
		`kube_aiops_java_runtime_session_records{state="STOPPING"} 1`,
	} {
		if !strings.Contains(out.String(), metric+"\n") {
			t.Errorf("missing %q in\n%s", metric, out.String())
		}
	}
	if strings.Contains(out.String(), session.ID) || strings.Contains(out.String(), "metrics-lab") {
		t.Fatal("scrape leaked the session actor or identity")
	}
}
