package javaruntime

import (
	"context"
	"errors"
	"io"
)

// KubernetesJavaRuntimeClient is the narrow Kubernetes adapter required by
// JVM discovery. Implementations must use the authenticated cluster client,
// verify Pod UID and application ContainerID, and execute only the fixed
// read-only discovery helper inside the session-owned ephemeral container.
type KubernetesJavaRuntimeClient interface {
	VerifyJavaRuntimeTarget(context.Context, string, string, string, string, string, string) error
	DiscoverJVMInDebugContainer(context.Context, string, string, string, io.Writer, io.Writer) error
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
	if debugContainer != "arthas-"+targetSessionSuffix(debugContainer) {
		return ErrDiscoveryFailed
	}
	if err := ValidateTarget(target); err != nil {
		return err
	}
	if err := t.Client.VerifyJavaRuntimeTarget(
		ctx, target.Cluster, target.Namespace, target.Pod, target.PodUID,
		target.Container, target.ContainerID,
	); err != nil {
		return ErrDiscoveryFailed
	}
	return t.Client.DiscoverJVMInDebugContainer(
		ctx, target.Namespace, target.Pod, debugContainer, stdout, stderr,
	)
}

// targetSessionSuffix rejects malformed debug-container names. Session ownership
// is checked by DiscoverCandidates before this transport is invoked.
func targetSessionSuffix(name string) string {
	const prefix = "arthas-"
	if len(name) <= len(prefix) || name[:len(prefix)] != prefix {
		return ""
	}
	return name[len(prefix):]
}
