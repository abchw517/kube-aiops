package javaruntime

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

var (
	ErrJVMCandidateChanged = errors.New("selected JVM process identity changed")
	ErrArthasNotReady      = errors.New("Arthas agent did not become ready")
	javaPIDLine            = regexp.MustCompile(`JAVA_PID\s+([1-9][0-9]{0,9})`)
)

type KubernetesArthasClient interface {
	KubernetesJavaRuntimeClient
	AttachArthasInDebugContainer(context.Context, string, string, string, int, int, int, io.Writer, io.Writer) error
	RunArthasCommandInDebugContainer(context.Context, string, string, string, int, string, int, io.Writer, io.Writer) error
	StopArthasInDebugContainer(context.Context, string, string, string, int, io.Writer, io.Writer) error
}

type KubernetesArthasTransport struct {
	ClusterID string
	Client    KubernetesArthasClient
}

// AttachCandidate re-discovers the process immediately before attach and binds
// the operation to PID namespace, mount namespace and /proc start-time ticks.
// The caller transitions the session to ARTHAS_READY only after this returns nil.
func (t KubernetesArthasTransport) AttachCandidate(
	ctx context.Context,
	session Session,
	debugContainer string,
	selected JVMCandidate,
	now time.Time,
) error {
	if t.Client == nil {
		return ErrRuntimeUnavailable
	}
	if !validSessionDebugContainer(t.ClusterID, session, debugContainer) {
		return ErrInvalidTarget
	}
	if session.State != StateAttaching || session.TelnetPort < 30000 || session.TelnetPort > 39999 {
		return ErrInvalidTransition
	}
	if !session.ExpiresAt.After(now) {
		return ErrSessionExpired
	}
	if err := t.verifyCandidate(ctx, session, debugContainer, selected, now); err != nil {
		return err
	}
	remaining := int(session.ExpiresAt.Sub(now).Seconds())
	if remaining < 60 {
		return ErrSessionExpired
	}
	if remaining > 1800 {
		remaining = 1800
	}
	attachOut := &boundedDiscoveryWriter{limit: 4096}
	attachErr := &boundedDiscoveryWriter{limit: 4096}
	if err := t.Client.AttachArthasInDebugContainer(
		ctx, session.Target.Namespace, session.Target.Pod, debugContainer,
		selected.PID, session.TelnetPort, remaining, attachOut, attachErr,
	); err != nil {
		_ = t.Client.StopArthasInDebugContainer(
			context.Background(), session.Target.Namespace, session.Target.Pod,
			debugContainer, session.TelnetPort, io.Discard, io.Discard,
		)
		return ErrArthasNotReady
	}

	readyOut := &boundedDiscoveryWriter{limit: 8192}
	readyErr := &boundedDiscoveryWriter{limit: 4096}
	if err := t.Client.RunArthasCommandInDebugContainer(
		ctx, session.Target.Namespace, session.Target.Pod, debugContainer,
		session.TelnetPort, "session", 5, readyOut, readyErr,
	); err != nil {
		_ = t.Client.StopArthasInDebugContainer(
			context.Background(), session.Target.Namespace, session.Target.Pod,
			debugContainer, session.TelnetPort, io.Discard, io.Discard,
		)
		return ErrArthasNotReady
	}
	match := javaPIDLine.FindStringSubmatch(readyOut.buffer.String())
	if len(match) != 2 {
		_ = t.Client.StopArthasInDebugContainer(
			context.Background(), session.Target.Namespace, session.Target.Pod,
			debugContainer, session.TelnetPort, io.Discard, io.Discard,
		)
		return ErrArthasNotReady
	}
	readyPID, err := strconv.Atoi(match[1])
	if err != nil || readyPID != selected.PID {
		_ = t.Client.StopArthasInDebugContainer(
			context.Background(), session.Target.Namespace, session.Target.Pod,
			debugContainer, session.TelnetPort, io.Discard, io.Discard,
		)
		return ErrArthasNotReady
	}
	return nil
}

// ExecuteCommand accepts only the structured template policy and revalidates
// the selected process identity before every Arthas command.
func (t KubernetesArthasTransport) ExecuteCommand(
	ctx context.Context,
	session Session,
	debugContainer string,
	selected JVMCandidate,
	request CommandRequest,
	allowDynamicObservation bool,
	now time.Time,
) (string, error) {
	if t.Client == nil {
		return "", ErrRuntimeUnavailable
	}
	if !validSessionDebugContainer(t.ClusterID, session, debugContainer) {
		return "", ErrInvalidTarget
	}
	if session.State != StateActive || !session.ExpiresAt.After(now) {
		return "", ErrSessionExpired
	}
	if err := t.verifyCandidate(ctx, session, debugContainer, selected, now); err != nil {
		return "", err
	}
	command, err := BuildArthasCommand(request, allowDynamicObservation)
	if err != nil {
		return "", err
	}
	timeout := request.DurationSeconds
	if timeout < 1 {
		timeout = 10
	}
	if timeout > 30 {
		timeout = 30
	}
	stdout := &boundedDiscoveryWriter{limit: MaxDiscoveryBytes}
	stderr := &boundedDiscoveryWriter{limit: 4096}
	if err := t.Client.RunArthasCommandInDebugContainer(
		ctx, session.Target.Namespace, session.Target.Pod, debugContainer,
		session.TelnetPort, command, timeout, stdout, stderr,
	); err != nil {
		return "", err
	}
	if stdout.failed || stderr.failed {
		return "", ErrDiscoveryOutputLimit
	}
	return sanitizer.WikiText(stdout.buffer.String(), MaxDiscoveryBytes), nil
}

func (t KubernetesArthasTransport) Stop(
	ctx context.Context,
	session Session,
	debugContainer string,
) error {
	if t.Client == nil {
		return ErrRuntimeUnavailable
	}
	if !validSessionDebugContainer(t.ClusterID, session, debugContainer) {
		return ErrInvalidTarget
	}
	if session.State != StateStopping || session.TelnetPort < 30000 || session.TelnetPort > 39999 {
		return ErrInvalidTransition
	}
	return t.Client.StopArthasInDebugContainer(
		ctx, session.Target.Namespace, session.Target.Pod, debugContainer,
		session.TelnetPort, io.Discard, io.Discard,
	)
}

func (t KubernetesArthasTransport) verifyCandidate(
	ctx context.Context,
	session Session,
	debugContainer string,
	selected JVMCandidate,
	now time.Time,
) error {
	if selected.PID <= 0 || selected.StartTimeTicks == 0 ||
		selected.PIDNamespace == "" || selected.MountNamespace == "" {
		return ErrJVMCandidateChanged
	}
	uid, err := t.Client.VerifyJavaRuntimeTarget(
		ctx, session.Target.Cluster, session.Target.Namespace, session.Target.Pod,
		session.Target.PodUID, session.Target.Container, session.Target.ContainerID,
	)
	if err != nil {
		return ErrJVMCandidateChanged
	}
	stdout := &boundedDiscoveryWriter{limit: MaxDiscoveryBytes}
	stderr := &boundedDiscoveryWriter{limit: 4096}
	if err := t.Client.DiscoverJVMInDebugContainer(
		ctx, session.Target.Namespace, session.Target.Pod, debugContainer,
		session.Target.ContainerID, uid, stdout, stderr,
	); err != nil {
		return ErrJVMCandidateChanged
	}
	if stdout.failed || stderr.failed {
		return ErrDiscoveryOutputLimit
	}
	candidates, err := ParseJVMDiscovery(stdout.buffer.String())
	if err != nil {
		return err
	}
	for _, current := range candidates {
		if current == selected {
			if !session.ExpiresAt.After(now) {
				return ErrSessionExpired
			}
			return nil
		}
	}
	return ErrJVMCandidateChanged
}

// validSessionDebugContainer binds every runtime operation to the debug container
// created for this exact session and cluster. Prefix-only checks allow one
// session to accidentally or maliciously operate on another session's agent.
func validSessionDebugContainer(clusterID string, session Session, debugContainer string) bool {
	return clusterID != "" && session.Target.Cluster == clusterID &&
		session.ID != "" && debugContainer == "arthas-"+session.ID
}
