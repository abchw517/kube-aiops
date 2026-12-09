package javaruntime

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

type KubernetesRuntime struct {
	ClusterID string
	Client    *kubernetes.Client
	Debug     kubernetes.JavaDebugConfig
}

func runtimeTarget(target Target) kubernetes.JavaTargetIdentity {
	return kubernetes.JavaTargetIdentity{
		Cluster: target.Cluster, Namespace: target.Namespace, Pod: target.Pod,
		PodUID: target.PodUID, Container: target.Container, ContainerID: target.ContainerID,
	}
}

func (r KubernetesRuntime) Verify(ctx context.Context, session Session) error {
	_, err := r.Client.VerifyJavaTarget(ctx, runtimeTarget(session.Target))
	return err
}

func (r KubernetesRuntime) Inject(ctx context.Context, session Session) error {
	debug := r.Debug
	if session.DebugImage != nil {
		debug.Image = session.DebugImage.Image
	}
	_, err := r.Client.InjectJavaDebugContainer(ctx, runtimeTarget(session.Target), debug, "arthas-"+session.ID)
	return err
}

func (r KubernetesRuntime) Discover(ctx context.Context, session Session) ([]JVMCandidate, error) {
	readyCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	name := "arthas-" + session.ID
	if err := r.Client.WaitJavaDebugRunning(readyCtx, runtimeTarget(session.Target), name); err != nil {
		return nil, err
	}
	if session.Authenticated {
		if err := r.Client.CheckSecureArthas(ctx, session.Target.Namespace, session.Target.Pod, name); err != nil {
			return nil, err
		}
	}
	return DiscoverCandidates(ctx, KubernetesDiscoveryTransport{ClusterID: r.ClusterID, Client: r.Client}, session, name, time.Now())
}

func (r KubernetesRuntime) Attach(ctx context.Context, session Session, selected JVMCandidate) error {
	name := "arthas-" + session.ID
	present, err := r.Client.JavaArthasListenerPresent(ctx, session.Target.Namespace, session.Target.Pod, name, session.TelnetPort)
	if err != nil {
		return err
	}
	if present {
		return errors.New("diagnostic port was occupied before attach")
	}
	transport := r.arthasTransport(session)
	return transport.AttachCandidate(ctx, session, name, selected, time.Now())
}

func (r KubernetesRuntime) Execute(ctx context.Context, session Session, selected JVMCandidate, request CommandRequest) (string, error) {
	transport := r.arthasTransport(session)
	return transport.ExecuteCommand(ctx, session, "arthas-"+session.ID, selected, request, false, time.Now())
}

func (r KubernetesRuntime) CleanupAgent(ctx context.Context, session Session) error {
	if session.CleanupFrom == StateInjecting || session.CleanupFrom == StateDiscoveringPID {
		return nil
	}
	name := "arthas-" + session.ID
	t := session.Target
	state, err := r.Client.JavaDebugStatus(ctx, runtimeTarget(t), name)
	if err != nil || state == kubernetes.JavaDebugTargetGone {
		return err
	}
	if state != kubernetes.JavaDebugRunning {
		return errors.New("Arthas shutdown could not be confirmed without the debug container")
	}
	present, err := r.Client.JavaArthasListenerPresent(ctx, t.Namespace, t.Pod, name, session.TelnetPort)
	if err != nil || !present {
		return err
	}

	transport := r.arthasTransport(session)
	if session.SelectedJVM == nil || transport.verifyCandidate(ctx, session, name, *session.SelectedJVM) != nil {
		return errors.New("Arthas owner could not be verified during cleanup")
	}
	ready := &boundedDiscoveryWriter{limit: 8192}
	diagnostics := &boundedDiscoveryWriter{limit: 4096}
	err = transport.Client.RunArthasCommandInDebugContainer(ctx, t.Namespace, t.Pod, name, session.TelnetPort, "session", 5, ready, diagnostics)
	if err != nil || !arthasReadyPID(ready.buffer.String(), session.SelectedJVM.PID) {
		return errors.New("Arthas owner could not be verified during cleanup")
	}

	_ = transport.Stop(ctx, session, name)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		present, err = r.Client.JavaArthasListenerPresent(ctx, t.Namespace, t.Pod, name, session.TelnetPort)
		if err != nil || !present {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r KubernetesRuntime) ExitDebugContainer(ctx context.Context, session Session) error {
	name := "arthas-" + session.ID
	target := runtimeTarget(session.Target)
	state, err := r.Client.JavaDebugStatus(ctx, target, name)
	if err != nil || state == kubernetes.JavaDebugAbsent || state == kubernetes.JavaDebugTerminated || state == kubernetes.JavaDebugTargetGone {
		return err
	}
	if state != kubernetes.JavaDebugRunning {
		return errors.New("waiting for the session debug container to start or terminate")
	}
	if err := r.Client.ExitJavaDebugContainer(ctx, target.Namespace, target.Pod, name); err != nil {
		return err
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		state, err := r.Client.JavaDebugStatus(ctx, target, name)
		if err != nil || state == kubernetes.JavaDebugAbsent || state == kubernetes.JavaDebugTerminated || state == kubernetes.JavaDebugTargetGone {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r KubernetesRuntime) arthasTransport(session Session) KubernetesArthasTransport {
	var client KubernetesArthasClient = r.Client
	if session.Authenticated {
		client = authenticatedArthasClient{Client: r.Client, deadlineMillis: session.ExpiresAt.UnixMilli()}
	}
	return KubernetesArthasTransport{ClusterID: r.ClusterID, Client: client}
}

type authenticatedArthasClient struct {
	*kubernetes.Client
	deadlineMillis int64
}

func (c authenticatedArthasClient) AttachArthasInDebugContainer(ctx context.Context, namespace, pod, container string,
	pid, port, _ int, stdout, stderr io.Writer) error {
	return c.AttachSecureArthas(ctx, namespace, pod, container, pid, port, c.deadlineMillis, stdout, stderr)
}

func (c authenticatedArthasClient) RunArthasCommandInDebugContainer(ctx context.Context, namespace, pod, container string,
	port int, command string, timeout int, stdout, stderr io.Writer) error {
	return c.RunSecureArthas(ctx, namespace, pod, container, port, command, timeout, stdout, stderr)
}

func (c authenticatedArthasClient) StopArthasInDebugContainer(ctx context.Context, namespace, pod, container string,
	port int, stdout, stderr io.Writer) error {
	return c.RunSecureArthas(ctx, namespace, pod, container, port, "stop", 5, stdout, stderr)
}
