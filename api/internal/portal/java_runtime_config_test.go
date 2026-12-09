package portal

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

func TestJavaRuntimeNamedClusterRequiresMatchingDirectConnection(t *testing.T) {
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	registry := &httpapi.ClusterBackends{Backend: testBackend{}}
	managed, err := newOnboarding(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://dev-kubernetes.example.test:6443"
	managed.javaRuntimeClientConfig = kubernetes.Config{APIURL: "https://local.example.test", TokenFile: "/local/readonly-token"}
	for key, value := range map[string]string{
		"JAVA_RUNTIME_CLUSTER_ID": "dev", "JAVA_RUNTIME_API_URL": endpoint,
		"JAVA_RUNTIME_CA_FILE": "/dedicated/dev-ca.pem", "JAVA_RUNTIME_TOKEN_FILE": "/dedicated/dev-token",
		"JAVA_RUNTIME_NAMESPACES": "dev-base", "JAVA_RUNTIME_DEBUG_IMAGE": "",
	} {
		t.Setenv(key, value)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		if managed.javaRuntimeDone == nil {
			return
		}
		select {
		case <-managed.javaRuntimeDone:
		case <-time.After(3 * time.Second):
			t.Error("Java runtime worker did not stop")
		}
	}()
	if err := managed.configureJavaRuntime(ctx, nil); err != nil {
		t.Fatal(err)
	}
	orchestrator := managed.javaRuntime
	legacy, legacyBlocker, err := managed.legacyJavaRuntime()
	if err != nil || legacy == nil || legacyBlocker == nil {
		t.Fatal("expected legacy recovery configuration")
	}
	target := javaruntime.Target{Cluster: "dev", Namespace: "dev-base"}
	register := func(url, mode string) {
		t.Helper()
		registry.SetManaged("dev", httpapi.ClusterTarget{Backend: directoryBackend{
			remote: kubernetes.NewClient(kubernetes.Config{APIURL: url}),
			spec:   managedCluster{ID: "dev", Mode: mode, APIURL: url},
		}})
	}
	if orchestrator.Available(target) || legacyBlocker(target) != "EXECUTION_CLUSTER_ENDPOINT_MISMATCH" {
		t.Fatal("unregistered target must not be admitted")
	}
	register(endpoint+"/", "pull")
	if orchestrator.Available(target) || orchestrator.ScopeBlocker(target) != "EXECUTION_SAFETY_GATE" {
		t.Fatal("legacy execution should be reserved for recovery")
	}
	if got := legacyBlocker(javaruntime.Target{Cluster: "local", Namespace: "dev-base"}); got != "EXECUTION_CLUSTER_UNBOUND" {
		t.Fatalf("unexpected other cluster result: %s", got)
	}
	if got := legacyBlocker(javaruntime.Target{Cluster: "dev", Namespace: "prod"}); got != "EXECUTION_NAMESPACE_NOT_ALLOWED" {
		t.Fatalf("unexpected namespace result: %s", got)
	}
	register("https://different.example.test", "pull")
	if orchestrator.Available(target) || legacyBlocker(target) != "EXECUTION_CLUSTER_ENDPOINT_MISMATCH" {
		t.Fatal("retargeted cluster was admitted")
	}
	register(endpoint, "report")
	if orchestrator.Available(target) {
		t.Fatal("report-only cluster was admitted")
	}
	if legacy(target) == nil {
		t.Fatal("cleanup should retain the original dedicated executor")
	}
}

func TestJavaExecutorCredentialRevokedWhenNamespaceLosesOwnership(t *testing.T) {
	ctx := t.Context()
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "executor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	managed, err := newOnboarding(store, &httpapi.ClusterBackends{})
	if err != nil {
		t.Fatal(err)
	}
	if err := managed.saveJavaExecutor(ctx, "dev", "orders", "local:admin", "enable", javaExecutorConfig{
		Enabled: true, Subject: "diagnostic-account", credential: "fixture-ciphertext",
	}); err != nil {
		t.Fatal(err)
	}
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := invalidateUnassignedJavaExecutors(ctx, tx, "dev"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	config, err := managed.javaExecutorConfig(ctx, "dev", "orders")
	if err != nil || config.Enabled || config.credential != "" || config.Revision != 2 {
		t.Fatalf("unexpected revoked executor revision %d with error %v", config.Revision, err)
	}
	changes, err := managed.javaExecutorHistory(ctx, "dev", "orders")
	if err != nil || len(changes) != 2 || changes[0].Action != "unassign" {
		t.Fatalf("unexpected executor changes: %+v, %v", changes, err)
	}
}

func TestJavaExecutorUsesDeploymentRegisteredDirectCluster(t *testing.T) {
	client := kubernetes.NewClient(kubernetes.Config{ClusterID: "dev", APIURL: "https://dev.example.test"})
	managed := onboarding{registry: &httpapi.ClusterBackends{Targets: map[string]httpapi.ClusterTarget{
		"dev":         {Backend: client},
		"report-only": {Backend: directoryBackend{spec: managedCluster{Mode: "push"}, remote: client}},
	}}}
	if managed.javaExecutorSource("dev") != client {
		t.Fatal("deployment-registered direct client was not available to the Java executor")
	}
	if managed.javaExecutorSource("report-only") != nil || managed.javaExecutorSource("missing") != nil {
		t.Fatal("a non-direct or unknown cluster became a Java executor source")
	}
}
