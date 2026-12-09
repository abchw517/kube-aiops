package kubernetes

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/net/websocket"
)

func TestArthasRuntimeCommandsUseFixedWebSocketExec(t *testing.T) {
	tests := []struct {
		name string
		run  func(*Client, *strings.Builder, *strings.Builder) error
		want []string
	}{
		{
			name: "attach only",
			run: func(c *Client, stdout, stderr *strings.Builder) error {
				return c.AttachArthasInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 123, 32123, 900, stdout, stderr)
			},
			want: []string{"java", "-jar", "/opt/arthas/arthas-boot.jar", "--attach-only", "--arthas-home", "/opt/arthas", "--disabled-commands", "ognl,redefine,retransform,mc,heapdump,dump,vmtool,profiler,watch,tt,trace,monitor,sysprop,sysenv,options", "--target-ip", "127.0.0.1", "--telnet-port", "32123", "--http-port", "-1", "--session-timeout", "900", "123"},
		},
		{
			name: "batch command",
			run: func(c *Client, stdout, stderr *strings.Builder) error {
				return c.RunArthasCommandInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 32123, "dashboard -n 1", 10, stdout, stderr)
			},
			want: []string{"java", "-Xint", "-jar", "/opt/arthas/arthas-client.jar", "-c", "dashboard -n 1", "--execution-timeout", "10000", "127.0.0.1", "32123"},
		},
		{
			name: "stop owned server",
			run: func(c *Client, stdout, stderr *strings.Builder) error {
				return c.StopArthasInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 32123, stdout, stderr)
			},
			want: []string{"java", "-Xint", "-jar", "/opt/arthas/arthas-client.jar", "-c", "stop", "--execution-timeout", "5000", "127.0.0.1", "32123"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, closeServer := newJavaExecTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/namespaces/orders/pods/orders-0/exec" || r.URL.Query().Get("container") != "arthas-session" {
					t.Errorf("unexpected exec target: %s %v", r.URL.Path, r.URL.Query())
				}
				if got := r.URL.Query()["command"]; len(got) != len(tt.want) {
					t.Errorf("command length mismatch: got=%v want=%v", got, tt.want)
				} else {
					for i := range got {
						if got[i] != tt.want[i] {
							t.Errorf("command[%d]=%q want %q", i, got[i], tt.want[i])
						}
					}
				}
				server := websocket.Server{
					Handler: websocket.Handler(func(conn *websocket.Conn) {
						_ = websocket.Message.Send(conn, append([]byte{javaExecStdout}, []byte("operation complete\n")...))
						_ = websocket.Message.Send(conn, append([]byte{javaExecError}, `{"status":"Success"}`...))
					}),
				}
				server.ServeHTTP(w, r)
			})
			defer closeServer()
			var stdout, stderr strings.Builder
			if err := tt.run(client, &stdout, &stderr); err != nil {
				t.Fatal(err)
			}
			if stdout.String() != "operation complete\n" {
				t.Fatalf("unexpected command output: %q", stdout.String())
			}
		})
	}
}

func TestArthasRuntimeCommandsRejectUnsafeParametersBeforeDial(t *testing.T) {
	client := NewClient(Config{})
	if err := client.AttachArthasInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 0, 32123, 900, &strings.Builder{}, &strings.Builder{}); err == nil {
		t.Fatal("zero PID accepted")
	}
	if err := client.AttachArthasInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 123, 3658, 900, &strings.Builder{}, &strings.Builder{}); err == nil {
		t.Fatal("shared default port accepted")
	}
	for _, command := range []string{"", "dashboard\nstop", "ognl #x", strings.Repeat("x", 2049)} {
		if err := client.RunArthasCommandInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 32123, command, 10, &strings.Builder{}, &strings.Builder{}); err == nil {
			t.Fatalf("unsafe command accepted: %q", command)
		}
	}
	if err := client.RunArthasCommandInDebugContainer(context.Background(), "orders", "orders-0", "arthas-session", 32123, "dashboard -n 1", 31, &strings.Builder{}, &strings.Builder{}); err == nil {
		t.Fatal("command timeout above 30 seconds accepted")
	}
}

func TestSecureArthasAttachReportsMissingRunner(t *testing.T) {
	client, closeServer := newJavaExecTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		args := r.URL.Query()["command"]
		if len(args) != 8 || args[0] != "/bin/sh" || args[4] != "attach" || args[5] != "123" {
			t.Errorf("unexpected attach invocation: %v", args)
		}
		server := websocket.Server{Handler: websocket.Handler(func(conn *websocket.Conn) {
			_ = websocket.Message.Send(conn, append([]byte{javaExecError},
				`{"status":"Failure","reason":"NonZeroExitCode","details":{"causes":[{"reason":"ExitCode","message":"78"}]}}`...))
		})}
		server.ServeHTTP(w, r)
	})
	defer closeServer()
	err := client.AttachSecureArthas(t.Context(), "orders", "orders-0", "arthas-session", 123, 32123, 123456789, &strings.Builder{}, &strings.Builder{})
	if !errors.Is(err, ErrJavaArthasRunnerMissing) {
		t.Fatalf("expected missing runner error, got %v", err)
	}
}
