package javaruntime

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type fakeKubernetesRuntimeClient struct {
	verified  bool
	executed  bool
	verifyErr error
	execErr   error
}

func (f *fakeKubernetesRuntimeClient) VerifyJavaRuntimeTarget(_ context.Context, cluster, namespace, pod, podUID, container, containerID string) (int64, error) {
	f.verified = true
	if cluster != "prod" || namespace != "orders" || pod != "orders-0" ||
		podUID != "pod-uid" || container != "app" || containerID != "containerd://abc" {
		return 0, errors.New("unexpected target identity")
	}
	return 1000, f.verifyErr
}

func (f *fakeKubernetesRuntimeClient) DiscoverJVMInDebugContainer(_ context.Context, namespace, pod, debugContainer, containerID string, uid int64, stdout, stderr io.Writer) error {
	f.executed = true
	if namespace != "orders" || pod != "orders-0" || debugContainer != "arthas-session" || containerID != "containerd://abc" || uid != 1000 {
		return errors.New("unexpected debug container target")
	}
	_, _ = io.WriteString(stdout, "123\tpid:[1]\tmnt:[2]\t12345\n")
	return f.execErr
}

func TestKubernetesDiscoveryTransportVerifiesTargetBeforeExec(t *testing.T) {
	client := &fakeKubernetesRuntimeClient{}
	transport := KubernetesDiscoveryTransport{ClusterID: "prod", Client: client}
	target := Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	var stdout, stderr strings.Builder
	if err := transport.DiscoverJVM(context.Background(), target, "arthas-session", &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !client.verified || !client.executed || stdout.Len() == 0 {
		t.Fatalf("target verification/exec sequence missing: verified=%v executed=%v output=%q", client.verified, client.executed, stdout.String())
	}
}

func TestKubernetesDiscoveryTransportFailsClosed(t *testing.T) {
	target := Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	for _, tc := range []struct {
		name      string
		cluster   string
		client    *fakeKubernetesRuntimeClient
		debugName string
	}{
		{name: "no client", cluster: "prod", debugName: "arthas-session"},
		{name: "wrong cluster", cluster: "other", client: &fakeKubernetesRuntimeClient{}, debugName: "arthas-session"},
		{name: "bad debug name", cluster: "prod", client: &fakeKubernetesRuntimeClient{}, debugName: "other"},
		{name: "target changed", cluster: "prod", client: &fakeKubernetesRuntimeClient{verifyErr: errors.New("changed")}, debugName: "arthas-session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var runtimeClient KubernetesJavaRuntimeClient
			if tc.client != nil {
				runtimeClient = tc.client
			}
			transport := KubernetesDiscoveryTransport{ClusterID: tc.cluster, Client: runtimeClient}
			err := transport.DiscoverJVM(context.Background(), target, tc.debugName, &strings.Builder{}, &strings.Builder{})
			if err == nil {
				t.Fatal("unsafe target unexpectedly accepted")
			}
			if tc.client != nil && tc.client.verifyErr != nil && tc.client.executed {
				t.Fatal("exec ran after target identity verification failed")
			}
		})
	}
}
