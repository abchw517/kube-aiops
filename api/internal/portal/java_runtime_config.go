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

func (o *onboarding) configureJavaRuntime(ctx context.Context, admin *permissions.Admin) error {
	if o.javaRuntime != nil {
		return nil
	}
	cfg := o.javaRuntimeClientConfig
	debug := kubernetes.JavaDebugConfig{Image: strings.TrimSpace(os.Getenv("JAVA_RUNTIME_DEBUG_IMAGE"))}
	namespaces := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_NAMESPACES"))
	token := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_TOKEN_FILE"))
	clusterID := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_CLUSTER_ID"))
	endpoint := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_API_URL"))
	caFile := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_CA_FILE"))
	if debug.Image == "" && namespaces == "" && token == "" && clusterID == "" && endpoint == "" && caFile == "" {
		return nil
	}
	if clusterID == "" {
		clusterID = "local"
	}
	if !javaImageCluster.MatchString(clusterID) {
		return errors.New("invalid JAVA_RUNTIME_CLUSTER_ID")
	}
	if clusterID != "local" {
		if !remoteHTTPS(endpoint) || !filepath.IsAbs(caFile) {
			return errors.New("named Java runtime requires JAVA_RUNTIME_API_URL and an absolute JAVA_RUNTIME_CA_FILE")
		}
	} else if endpoint != "" || caFile != "" {
		return errors.New("JAVA_RUNTIME_API_URL and JAVA_RUNTIME_CA_FILE require a named runtime cluster")
	}
	discoveryToken := cfg.TokenFile
	if clusterID != "local" {
		cfg = kubernetes.Config{APIURL: endpoint, CAFile: caFile}
	}
	if (debug.Image != "" && !debug.Valid()) || !remoteHTTPS(cfg.APIURL) || !filepath.IsAbs(token) || token == discoveryToken || namespaces == "" {
		return errors.New("Java runtime requires a distinct absolute token file, HTTPS Kubernetes API, namespace allowlist and a digest for any deployment image")
	}
	allowed := make(map[string]bool)
	for _, ns := range strings.Split(namespaces, ",") {
		ns = strings.TrimSpace(ns)
		target := javaruntime.Target{Cluster: "local", Namespace: ns, Pod: "probe", PodUID: "probe", Container: "probe", ContainerID: "containerd://probe"}
		if javaruntime.ValidateTarget(target) != nil {
			return errors.New("invalid Java runtime namespace allowlist")
		}
		allowed[ns] = true
	}
	cfg.ClusterID, cfg.TokenFile = clusterID, token
	cfg.Token, cfg.ClientCertificate = "", nil
	client := kubernetes.NewClient(cfg)
	runtime := javaruntime.KubernetesRuntime{ClusterID: clusterID, Client: client, Debug: debug}

	lock, err := os.OpenFile(o.store.Path()+".java-runtime.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = lock.Close()
		return errors.New("another Java runtime worker owns this identity database")
	}
	o.javaRuntime = javaruntime.NewOrchestrator(ctx, o.store, func(t javaruntime.Target) javaruntime.Runtime {
		if t.Cluster == clusterID && allowed[t.Namespace] {
			return runtime
		}
		return nil
	}, func(ctx context.Context, session javaruntime.Session) {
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
	o.javaRuntime.AdmissionBlocker = func(target javaruntime.Target) string {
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

	o.javaRuntime.ResolveImage = func(ctx context.Context, target javaruntime.Target) (*javaruntime.ImageSelection, error) {
		effective, err := resolveJavaImage(ctx, o.store, target.Cluster, target.Namespace)
		if err != nil {
			return nil, err
		}
		if !(kubernetes.JavaDebugConfig{Image: effective.Image}).Valid() {
			return nil, javaruntime.ErrRuntimeUnavailable
		}
		if effective.Revision != 0 {
			registered, err := javaImageCatalogEntry(ctx, o.store, effective.Image)
			if err != nil || !registered {
				return nil, javaruntime.ErrRuntimeUnavailable
			}
		}
		return &effective.ImageSelection, nil
	}
	o.javaRuntime.RecoveryOnly = strings.TrimSpace(os.Getenv("JAVA_RUNTIME_ALLOW_UNAUTHENTICATED_LAB")) != "true"
	o.javaRuntimeDone = make(chan struct{})
	go func() {
		defer close(o.javaRuntimeDone)
		defer lock.Close()
		o.javaRuntime.Run()
	}()
	return nil
}
