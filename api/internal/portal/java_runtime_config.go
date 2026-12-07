package portal

import (
	"context"
	"errors"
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
	if debug.Image == "" && namespaces == "" && token == "" {
		return nil
	}
	if (debug.Image != "" && !debug.Valid()) || !remoteHTTPS(cfg.APIURL) || !filepath.IsAbs(token) || token == cfg.TokenFile || namespaces == "" {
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
	cfg.TokenFile = token
	client := kubernetes.NewClient(cfg)
	runtime := javaruntime.KubernetesRuntime{ClusterID: "local", Client: client, Debug: debug}

	lock, err := os.OpenFile(o.store.Path()+".java-runtime.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = lock.Close()
		return errors.New("another Java runtime worker owns this identity database")
	}
	o.javaRuntime = javaruntime.NewOrchestrator(ctx, o.store, func(t javaruntime.Target) javaruntime.Runtime {
		if t.Cluster == "local" && allowed[t.Namespace] {
			return runtime
		}
		return nil
	}, func(ctx context.Context, session javaruntime.Session) {
		javaSessionRoutes{admin: admin}.audit(ctx, session, "Java 运行时会话结束 "+string(session.State))
	})
	o.javaRuntime.ResolveImage = func(ctx context.Context, target javaruntime.Target) (*javaruntime.ImageSelection, error) {
		effective, err := resolveJavaImage(ctx, o.store, target.Cluster, target.Namespace)
		if err != nil {
			return nil, err
		}
		if !(kubernetes.JavaDebugConfig{Image: effective.Image}).Valid() {
			return nil, javaruntime.ErrRuntimeUnavailable
		}
		if effective.Revision != 0 {
			entries, err := approvedJavaImages()
			if err != nil || !knownJavaImage(entries, effective.Image) {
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
