package kubernetes

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func newJavaExecTestClient(t *testing.T, handler func(http.ResponseWriter, *http.Request)) (*Client, func()) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(handler))
	cert := server.Certificate()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if !x509.NewCertPool().AppendCertsFromPEM(ca) {
		t.Fatal("test CA could not be parsed")
	}
	client := NewClient(Config{ClusterID: "test", APIURL: server.URL, Token: "test-token", CAData: ca})
	return client, server.Close
}

func TestDiscoverJVMInDebugContainerUsesWebSocketExecAndStreamsChannels(t *testing.T) {
	client, closeServer := newJavaExecTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/orders/pods/orders-0/exec" {
			t.Errorf("unexpected exec path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing bearer authentication")
		}
		if got := r.URL.Query()["command"]; len(got) != 3 || got[0] != "/opt/kube-aiops/discover-jvm.sh" || got[1] != "containerd://abc123" || got[2] != "1000" {
			t.Errorf("unexpected command arguments: %v", got)
		}
		if r.URL.Query().Get("container") != "arthas-session" ||
			r.URL.Query().Get("stdin") != "false" ||
			r.URL.Query().Get("tty") != "false" {
			t.Errorf("unsafe exec stream options: %v", r.URL.Query())
		}
		server := websocket.Server{
			Handler: websocket.Handler(func(conn *websocket.Conn) {
				if err := websocket.Message.Send(conn, append([]byte{javaExecStdout}, []byte("123\tpid:[1]\tmnt:[2]\n")...)); err != nil {
					t.Error(err)
					return
				}
				_ = websocket.Message.Send(conn, append([]byte{javaExecStderr}, []byte("read-only discovery\n")...))
				_ = websocket.Message.Send(conn, append([]byte{javaExecError}, `{"status":"Success"}`...))
			}),
		}
		server.ServeHTTP(w, r)
	})
	defer closeServer()

	var stdout, stderr strings.Builder
	err := client.DiscoverJVMInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", "containerd://abc123", 1000, &stdout, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "123\tpid:[1]\tmnt:[2]\n" || stderr.String() != "read-only discovery\n" {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestDiscoverJVMInDebugContainerRejectsInvalidTargetsBeforeDial(t *testing.T) {
	client := NewClient(Config{})
	for _, target := range [][3]string{
		{"../orders", "orders-0", "arthas-session"},
		{"orders", "../pod", "arthas-session"},
		{"orders", "orders-0", "other"},
	} {
		err := client.DiscoverJVMInDebugContainer(context.Background(), target[0], target[1], target[2], "containerd://abc123", 1000, &strings.Builder{}, &strings.Builder{})
		if err == nil {
			t.Fatalf("invalid target accepted: %v", target)
		}
	}
}

func TestDiscoverJVMInDebugContainerPropagatesContextCancellation(t *testing.T) {
	ready := make(chan struct{})
	client, closeServer := newJavaExecTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		server := websocket.Server{
			Handler: websocket.Handler(func(conn *websocket.Conn) {
				close(ready)
				var frame []byte
				_ = websocket.Message.Receive(conn, &frame)
			}),
		}
		server.ServeHTTP(w, r)
	})
	defer closeServer()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- client.DiscoverJVMInDebugContainer(ctx, "orders", "orders-0", "arthas-session", "containerd://abc123", 1000, &strings.Builder{}, &strings.Builder{})
	}()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("WebSocket exec handler was not reached")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("exec stream did not stop after context cancellation")
	}
}

func TestExecWebSocketRejectsPlainHTTPAPIEndpoint(t *testing.T) {
	client := NewClient(Config{APIURL: "http://kubernetes.default.svc"})
	err := client.execWebSocket(context.Background(), "orders", "orders-0", "arthas-session",
		[]string{"/opt/kube-aiops/discover-jvm.sh"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("expected HTTPS requirement, got %v", err)
	}
}

func TestJavaExecRequiresExplicitRemoteExitStatus(t *testing.T) {
	for _, tt := range []struct {
		name   string
		frames [][]byte
		want   error
	}{
		{"success at Kubernetes status channel", [][]byte{append([]byte{javaExecError}, `{"status":"Success","code":200}`...)}, nil},
		{"failure after stdout stream closes", [][]byte{{javaExecClose, javaExecStdout}, append([]byte{javaExecError}, `{"status":"Failure","reason":"NonZeroExitCode"}`...)}, ErrJavaExecRemote},
		{"truncated stream without exit status", [][]byte{append([]byte{javaExecStdout}, "123\n"...)}, ErrJavaExecRemote},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, closeServer := newJavaExecTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				server := websocket.Server{Handler: websocket.Handler(func(conn *websocket.Conn) {
					for _, frame := range tt.frames {
						if err := websocket.Message.Send(conn, frame); err != nil {
							t.Error(err)
						}
					}
				})}
				server.ServeHTTP(w, r)
			})
			defer closeServer()
			err := client.DiscoverJVMInDebugContainer(t.Context(), "orders", "orders-0", "arthas-session", "containerd://abc123", 1000, &strings.Builder{}, &strings.Builder{})
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}
