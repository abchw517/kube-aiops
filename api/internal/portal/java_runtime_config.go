package portal

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"golang.org/x/sys/unix"
)

var errJavaImageAuthenticationRequired = errors.New("Java debug image lacks registered session authentication and expiry support")

func (o *onboarding) configureJavaRuntime(ctx context.Context, admin *permissions.Admin) error {
	if o.javaRuntime != nil {
		return nil
	}
	requireAuthenticated := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_ALLOW_UNAUTHENTICATED_LAB")) != "true"
	legacy, legacyBlocker, err := o.legacyJavaRuntime()
	if err != nil {
		return err
	}
	if legacy == nil {
		legacy = func(javaruntime.Target) javaruntime.Runtime { return nil }
	}
	lock, err := os.OpenFile(o.store.Path()+".java-runtime.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = lock.Close()
		return errors.New("another Java runtime worker owns this identity database")
	}
	o.javaRuntime = javaruntime.NewOrchestrator(ctx, o.store, legacy, func(ctx context.Context, session javaruntime.Session) {
		a := javaSessionRoutes{admin: admin, store: o.store}
		a.audit(ctx, session, "Java 运行时会话结束 "+string(session.State))
		result := "成功"
		if session.ErrorCode != "" {
			result = "失败"
		}
		session.CreatedBy = "system"
		if _, err := a.recordOperation(ctx, session, "会话结束", "", 0, result); err != nil {
			slog.Error("could not record Java diagnostic cleanup", "error", err)
		}
	})
	o.javaRuntime.ResolveAdmission = func(ctx context.Context, target javaruntime.Target) (javaruntime.Runtime, *javaruntime.ExecutorBinding) {
		entry, err := o.javaExecutorConfig(ctx, target.Cluster, target.Namespace)
		if err != nil {
			return nil, nil
		}
		if entry.Revision == 0 {
			return legacy(target), nil
		}
		if !entry.Enabled || !o.assignedJavaNamespace(ctx, target.Cluster, target.Namespace) {
			return nil, nil
		}
		return o.managedJavaRuntime(ctx, target, entry)
	}
	o.javaRuntime.AdmissionBlocker = func(target javaruntime.Target) string {
		if legacyBlocker == nil {
			return ""
		}
		entry, err := o.javaExecutorConfig(ctx, target.Cluster, target.Namespace)
		if err != nil || entry.Revision != 0 {
			return ""
		}
		if blocker := legacyBlocker(target); blocker != "" {
			return blocker
		}
		if requireAuthenticated {
			return "EXECUTION_SAFETY_GATE"
		}
		return ""
	}
	o.javaRuntime.ResolveRecovery = func(ctx context.Context, s javaruntime.Session) javaruntime.Runtime {
		entry, err := o.javaExecutorConfig(ctx, s.Target.Cluster, s.Target.Namespace)
		if err != nil || s.Executor == nil || entry.Subject != s.Executor.Subject {
			return nil
		}
		runtime, binding := o.managedJavaRuntime(ctx, s.Target, entry)
		if binding == nil || binding.Endpoint != s.Executor.Endpoint {
			return nil
		}
		return runtime
	}

	o.javaRuntime.ResolveImage = func(ctx context.Context, target javaruntime.Target) (*javaruntime.ImageSelection, error) {
		effective, err := resolveJavaImage(ctx, o.store, target.Cluster, target.Namespace)
		if err != nil {
			return nil, err
		}
		if !(kubernetes.JavaDebugConfig{Image: effective.Image}).Valid() {
			return nil, javaruntime.ErrRuntimeUnavailable
		}
		if requireAuthenticated && effective.Revision == 0 {
			return nil, javaruntime.ErrRuntimeUnavailable
		}
		if effective.Revision != 0 {
			var authenticated bool
			err := o.store.QueryRowContext(ctx, "SELECT authenticated FROM java_runtime_image_catalog WHERE image=?", effective.Image).Scan(&authenticated)
			if err != nil {
				return nil, javaruntime.ErrRuntimeUnavailable
			}
			if requireAuthenticated && !authenticated {
				return nil, errJavaImageAuthenticationRequired
			}
		}
		return &effective.ImageSelection, nil
	}
	o.javaRuntime.RequireAuthenticated = requireAuthenticated
	o.javaRuntimeDone = make(chan struct{})
	go func() {
		defer close(o.javaRuntimeDone)
		defer lock.Close()
		o.javaRuntime.Run()
	}()
	return nil
}

// legacyJavaRuntime preserves existing clients and recovery during deployment migration.
func (o *onboarding) legacyJavaRuntime() (func(javaruntime.Target) javaruntime.Runtime, func(javaruntime.Target) string, error) {
	cfg := o.javaRuntimeClientConfig
	debug := kubernetes.JavaDebugConfig{Image: strings.TrimSpace(os.Getenv("JAVA_RUNTIME_DEBUG_IMAGE"))}
	namespaces := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_NAMESPACES"))
	token := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_TOKEN_FILE"))
	clusterID := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_CLUSTER_ID"))
	endpoint := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_API_URL"))
	caFile := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_CA_FILE"))
	if namespaces == "" && token == "" && clusterID == "" && endpoint == "" && caFile == "" {
		return nil, nil, nil
	}
	if clusterID == "" {
		clusterID = "local"
	}
	if !javaImageCluster.MatchString(clusterID) {
		return nil, nil, errors.New("invalid JAVA_RUNTIME_CLUSTER_ID")
	}
	if clusterID != "local" {
		if !remoteHTTPS(endpoint) || !filepath.IsAbs(caFile) {
			return nil, nil, errors.New("named Java runtime requires JAVA_RUNTIME_API_URL and an absolute JAVA_RUNTIME_CA_FILE")
		}
	} else if endpoint != "" || caFile != "" {
		return nil, nil, errors.New("JAVA_RUNTIME_API_URL and JAVA_RUNTIME_CA_FILE require a named runtime cluster")
	}
	discoveryToken := cfg.TokenFile
	if clusterID != "local" {
		cfg = kubernetes.Config{APIURL: endpoint, CAFile: caFile}
	}
	if (debug.Image != "" && !debug.Valid()) || !remoteHTTPS(cfg.APIURL) || !filepath.IsAbs(token) || token == discoveryToken || namespaces == "" {
		return nil, nil, errors.New("Java runtime requires a distinct absolute token file, HTTPS Kubernetes API, namespace allowlist and a digest for any deployment image")
	}
	allowed := make(map[string]bool)
	for _, ns := range strings.Split(namespaces, ",") {
		ns = strings.TrimSpace(ns)
		target := javaruntime.Target{Cluster: "local", Namespace: ns, Pod: "probe", PodUID: "probe", Container: "probe", ContainerID: "containerd://probe"}
		if javaruntime.ValidateTarget(target) != nil {
			return nil, nil, errors.New("invalid Java runtime namespace allowlist")
		}
		allowed[ns] = true
	}
	cfg.ClusterID, cfg.TokenFile = clusterID, token
	cfg.Token, cfg.ClientCertificate = "", nil
	client := kubernetes.NewClient(cfg)
	runtime := javaruntime.KubernetesRuntime{ClusterID: clusterID, Client: client, Debug: debug}

	runtimeForScope := func(target javaruntime.Target) javaruntime.Runtime {
		if target.Cluster == clusterID && allowed[target.Namespace] {
			return runtime
		}
		return nil
	}
	blocker := func(target javaruntime.Target) string {
		if target.Cluster != clusterID {
			return "EXECUTION_CLUSTER_UNBOUND"
		}
		if !allowed[target.Namespace] {
			return "EXECUTION_NAMESPACE_NOT_ALLOWED"
		}
		if clusterID != "local" {
			if o.registry == nil {
				return "EXECUTION_CLUSTER_ENDPOINT_MISMATCH"
			}
			targetCluster, ok := o.registry.Lookup(clusterID)
			backend, direct := targetCluster.Backend.(directoryBackend)
			if !ok || !direct || backend.remote == nil || backend.spec.Mode != "pull" ||
				strings.TrimRight(backend.spec.APIURL, "/") != strings.TrimRight(endpoint, "/") {
				return "EXECUTION_CLUSTER_ENDPOINT_MISMATCH"
			}
		}
		return ""
	}

	return runtimeForScope, blocker, nil
}

func (o *onboarding) managedJavaRuntime(ctx context.Context, target javaruntime.Target, entry javaExecutorConfig) (javaruntime.Runtime, *javaruntime.ExecutorBinding) {
	source := o.javaExecutorSource(target.Cluster)
	if source == nil || entry.Subject == "" || entry.VerifiedAt == 0 {
		return nil, nil
	}
	fingerprint, err := javaExecutorFingerprint(source, entry.Mode)
	if err != nil || fingerprint != entry.fingerprint {
		return nil, nil
	}
	client := source
	endpoint := fingerprint
	switch entry.Mode {
	case "custom":
		token, err := o.javaExecutorToken(ctx, target.Cluster, target.Namespace, entry)
		if err != nil || token == "" {
			return nil, nil
		}
		client, endpoint, err = source.JavaExecutor(token)
		if err != nil || endpoint != fingerprint {
			return nil, nil
		}
	case "inherit":
		_, endpoint, err = source.JavaExecutor("")
		if err != nil {
			return nil, nil
		}
	default:
		return nil, nil
	}
	return javaruntime.KubernetesRuntime{ClusterID: target.Cluster, Client: client},
		&javaruntime.ExecutorBinding{Revision: entry.Revision, Endpoint: endpoint, Subject: entry.Subject}
}
