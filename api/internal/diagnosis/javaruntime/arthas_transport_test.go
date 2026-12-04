package javaruntime

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type fakeKubernetesArthasClient struct {
	verified      int
	discovered    int
	attached      int
	commandCalls  int
	stopped       int
	discovery     string
	commandOutput string
	command       string
	port          int
	pid           int
	verifyErr     error
	discoveryErr  error
	attachErr     error
	commandErr    error
	stopErr       error
}

func (f *fakeKubernetesArthasClient) VerifyJavaRuntimeTarget(_ context.Context, cluster, namespace, pod, podUID, container, containerID string) (int64, error) {
	f.verified++
	if cluster != "prod" || namespace != "orders" || pod != "orders-0" || podUID != "pod-uid" || container != "app" || containerID != "containerd://abc" {
		return 0, errors.New("unexpected target")
	}
	return 1000, f.verifyErr
}

func (f *fakeKubernetesArthasClient) DiscoverJVMInDebugContainer(_ context.Context, namespace, pod, debugContainer, containerID string, uid int64, stdout, stderr io.Writer) error {
	f.discovered++
	if namespace != "orders" || pod != "orders-0" || debugContainer != "arthas-session" || containerID != "containerd://abc" || uid != 1000 {
		return errors.New("unexpected discovery target")
	}
	_, _ = io.WriteString(stdout, f.discovery)
	return f.discoveryErr
}

func (f *fakeKubernetesArthasClient) AttachArthasInDebugContainer(_ context.Context, namespace, pod, debugContainer string, pid, port, ttl int, stdout, stderr io.Writer) error {
	f.attached++
	f.pid, f.port = pid, port
	if namespace != "orders" || pod != "orders-0" || debugContainer != "arthas-session" || ttl < 60 || ttl > 1800 {
		return errors.New("unexpected attach parameters")
	}
	return f.attachErr
}

func (f *fakeKubernetesArthasClient) RunArthasCommandInDebugContainer(_ context.Context, namespace, pod, debugContainer string, port int, command string, timeout int, stdout, stderr io.Writer) error {
	f.commandCalls++
	f.port, f.command = port, command
	if namespace != "orders" || pod != "orders-0" || debugContainer != "arthas-session" || timeout < 1 || timeout > 30 {
		return errors.New("unexpected command parameters")
	}
	_, _ = io.WriteString(stdout, f.commandOutput)
	return f.commandErr
}

func (f *fakeKubernetesArthasClient) StopArthasInDebugContainer(_ context.Context, namespace, pod, debugContainer string, port int, stdout, stderr io.Writer) error {
	f.stopped++
	f.port = port
	return f.stopErr
}

func testArthasSession(state State) Session {
	now := time.Now().UTC()
	return Session{
		ID: "session", Target: Target{
			Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
			Container: "app", ContainerID: "containerd://abc",
		},
		State: state, TelnetPort: 32123, CreatedBy: "alice",
		CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
	}
}

func testJVMCandidate() JVMCandidate {
	return JVMCandidate{PID: 123, PIDNamespace: "pid:[1]", MountNamespace: "mnt:[2]", StartTimeTicks: 12345}
}

func TestKubernetesArthasTransportAttachesOnlyAfterProcessIdentityRecheck(t *testing.T) {
	candidate := testJVMCandidate()
	client := &fakeKubernetesArthasClient{discovery: "123\tpid:[1]\tmnt:[2]\t12345\n", commandOutput: "JAVA_PID 123\n"}
	transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
	now := time.Date(2026, 12, 3, 10, 1, 0, 0, time.UTC)
	if err := transport.AttachCandidate(context.Background(), testArthasSession(StateAttaching), "arthas-session", candidate, now); err != nil {
		t.Fatal(err)
	}
	if client.verified != 1 || client.discovered != 1 || client.attached != 1 || client.commandCalls != 1 ||
		client.pid != candidate.PID || client.port != 32123 || client.command != "session" {
		t.Fatalf("unexpected attach flow: %+v", client)
	}
}

func TestKubernetesArthasTransportRejectsReusedPIDBeforeAttach(t *testing.T) {
	client := &fakeKubernetesArthasClient{discovery: "123\tpid:[1]\tmnt:[2]\t99999\n"}
	transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
	err := transport.AttachCandidate(context.Background(), testArthasSession(StateAttaching), "arthas-session", testJVMCandidate(), time.Date(2026, 12, 3, 10, 1, 0, 0, time.UTC))
	if !errors.Is(err, ErrJVMCandidateChanged) || client.attached != 0 {
		t.Fatalf("reused PID must not attach: err=%v attached=%d", err, client.attached)
	}
}

func TestKubernetesArthasTransportExecutesOnlyValidatedTemplates(t *testing.T) {
	client := &fakeKubernetesArthasClient{discovery: "123\tpid:[1]\tmnt:[2]\t12345\n", commandOutput: "dashboard output token=supersecret-value"}
	transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
	session := testArthasSession(StateActive)
	output, err := transport.ExecuteCommand(context.Background(), session, "arthas-session", testJVMCandidate(),
		CommandRequest{Template: "jvm.dashboard"}, false, time.Date(2026, 12, 3, 10, 1, 0, 0, time.UTC))
	if err != nil || output != "dashboard output token=[REDACTED:credential]" || client.command != "dashboard -n 1" || client.commandCalls != 1 {
		t.Fatalf("unexpected command execution: output=%q err=%v client=%+v", output, err, client)
	}
	if _, err := transport.ExecuteCommand(context.Background(), session, "arthas-session", testJVMCandidate(),
		CommandRequest{Template: "raw", ClassName: "java.lang.Runtime"}, false, time.Now()); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("raw command must be denied: %v", err)
	}
	if client.commandCalls != 1 {
		t.Fatal("rejected raw command reached Kubernetes exec")
	}
}

func TestKubernetesArthasTransportStopUsesSessionPort(t *testing.T) {
	client := &fakeKubernetesArthasClient{}
	transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
	if err := transport.Stop(context.Background(), testArthasSession(StateStopping), "arthas-session"); err != nil {
		t.Fatal(err)
	}
	if client.stopped != 1 || client.port != 32123 {
		t.Fatalf("session-owned Arthas port was not stopped: %+v", client)
	}
	if err := transport.Stop(context.Background(), testArthasSession(StateActive), "arthas-session"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("non-stopping session must not stop agent: %v", err)
	}
}

func TestKubernetesArthasTransportBindsOperationsToExactSessionAndCluster(t *testing.T) {
	client := &fakeKubernetesArthasClient{discovery: "123\\tpid:[1]\\tmnt:[2]\\t12345\\n", commandOutput: "JAVA_PID 123"}
	transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
	session := testArthasSession(StateActive)

	if _, err := transport.ExecuteCommand(context.Background(), session, "arthas-other-session", testJVMCandidate(),
		CommandRequest{Template: "jvm.dashboard"}, false, time.Now()); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("command must reject another session's debug container: %v", err)
	}
	transport.ClusterID = "other"
	if _, err := transport.ExecuteCommand(context.Background(), session, "arthas-session", testJVMCandidate(),
		CommandRequest{Template: "jvm.dashboard"}, false, time.Now()); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("command must reject a mismatched cluster: %v", err)
	}
	if client.commandCalls != 0 || client.discovered != 0 {
		t.Fatalf("invalid session reached Kubernetes runtime: %+v", client)
	}

	transport.ClusterID = "prod"
	stopping := testArthasSession(StateStopping)
	if err := transport.Stop(context.Background(), stopping, "arthas-other-session"); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("stop must reject another session's debug container: %v", err)
	}
	transport.ClusterID = "other"
	if err := transport.Stop(context.Background(), stopping, "arthas-session"); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("stop must reject a mismatched cluster: %v", err)
	}
	if client.stopped != 0 {
		t.Fatalf("invalid stop request reached Kubernetes runtime: %+v", client)
	}

	attaching := testArthasSession(StateAttaching)
	transport.ClusterID = "prod"
	if err := transport.AttachCandidate(context.Background(), attaching, "arthas-other-session", testJVMCandidate(), time.Now()); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("attach must reject another session's debug container: %v", err)
	}
	if client.attached != 0 {
		t.Fatalf("invalid attach request reached Kubernetes runtime: %+v", client)
	}
}

func TestKubernetesArthasTransportRequiresMatchingClusterAndUnexpiredSession(t *testing.T) {
	client := &fakeKubernetesArthasClient{discovery: "123\tpid:[1]\tmnt:[2]\t12345\n", commandOutput: "JAVA_PID 123"}
	transport := KubernetesArthasTransport{ClusterID: "other", Client: client}
	if err := transport.AttachCandidate(context.Background(), testArthasSession(StateAttaching), "arthas-session", testJVMCandidate(), time.Now()); !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("wrong cluster must fail closed: %v", err)
	}
	expired := testArthasSession(StateAttaching)
	expired.ExpiresAt = time.Now().Add(-time.Second)
	transport.ClusterID = "prod"
	if err := transport.AttachCandidate(context.Background(), expired, "arthas-session", testJVMCandidate(), time.Now()); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expired session must not attach: %v", err)
	}
	if client.attached != 0 || strings.TrimSpace(client.command) != "" {
		t.Fatal("invalid session reached runtime executor")
	}
}

func TestAttachRequiresLivePIDProofAfterLauncherError(t *testing.T) {
	for _, tt := range []struct {
		name   string
		output string
		want   error
	}{
		{"agent already loaded into the selected JVM", "JAVA_PID 123\n", nil},
		{"listener returned another process", "JAVA_PID 456\n", ErrArthasNotReady},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeKubernetesArthasClient{
				discovery:     "123\tpid:[1]\tmnt:[2]\t12345\n",
				attachErr:     errors.New("attaching JVM reported a load error"),
				commandOutput: tt.output,
			}
			transport := KubernetesArthasTransport{ClusterID: "prod", Client: client}
			err := transport.AttachCandidate(t.Context(), testArthasSession(StateAttaching), "arthas-session", testJVMCandidate(), time.Now())
			if !errors.Is(err, tt.want) || client.commandCalls != 1 {
				t.Fatalf("unexpected readiness after attach error: %v, probes=%d", err, client.commandCalls)
			}
		})
	}
}
