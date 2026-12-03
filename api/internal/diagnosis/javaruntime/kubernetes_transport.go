package javaruntime

import (
	"context"
	"io"
	"strings"
)

// KubernetesJavaRuntimeClient is the narrow Kubernetes adapter required by
// JVM discovery. Implementations must use the authenticated cluster client,
// verify Pod UID and application ContainerID, and execute only the fixed
// read-only discovery helper inside the session-owned ephemeral container.
type KubernetesJavaRuntimeClient interface {
	VerifyJavaRuntimeTarget(context.Context, string, string, string, string, string, string) (int64, error)
	DiscoverJVMInDebugContainer(context.Context, string, string, string, string, int64, io.Writer, io.Writer) error
}

type KubernetesDiscoveryTransport struct {
	ClusterID string
	Client    KubernetesJavaRuntimeClient
}

func (t KubernetesDiscoveryTransport) DiscoverJVM(
	ctx context.Context,
	target Target,
	debugContainer string,
	stdout, stderr io.Writer,
) error {
	if t.Client == nil || t.ClusterID == "" || target.Cluster != t.ClusterID {
		return ErrRuntimeUnavailable
	}
	if !validSessionDebugContainer(t.ClusterID, Session{ID: strings.TrimPrefix(debugContainer, "arthas-"), Target: target}, debugContainer) {
		return ErrDiscoveryFailed
	}
	if err := ValidateTarget(target); err != nil {
		return err
	}
	targetUID, err := t.Client.VerifyJavaRuntimeTarget(
		ctx, target.Cluster, target.Namespace, target.Pod, target.PodUID,
		target.Container, target.ContainerID,
	)
	if err != nil {
		return ErrDiscoveryFailed
	}
	return t.Client.DiscoverJVMInDebugContainer(
		ctx, target.Namespace, target.Pod, debugContainer, target.ContainerID, targetUID, stdout, stderr,
	)
}
