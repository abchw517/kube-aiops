package kubernetes

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyJavaTarget(t *testing.T) {
	const running = `{"metadata":{"name":"orders-0","namespace":"orders","uid":"pod-uid","resourceVersion":"42"},"spec":{"securityContext":{"runAsUser":1000},"containers":[{"name":"app"}]},"status":{"phase":"Running","containerStatuses":[{"name":"app","containerID":"containerd://abc","state":{"running":{"startedAt":"2026-12-03T08:00:00Z"}}}]}}`
	tests := []struct {
		name   string
		body   string
		change func(*JavaTargetIdentity)
		want   error
	}{
		{name: "matching", body: running},
		{name: "missing explicit runtime UID", body: strings.Replace(running, `,"securityContext":{"runAsUser":1000}`, "", 1), want: ErrJavaTargetUserUnknown},
		{name: "recreated Pod", body: running, change: func(x *JavaTargetIdentity) { x.PodUID = "old" }, want: ErrJavaTargetChanged},
		{name: "restarted container", body: running, change: func(x *JavaTargetIdentity) { x.ContainerID = "containerd://old" }, want: ErrJavaTargetChanged},
		{name: "wrong cluster", body: running, change: func(x *JavaTargetIdentity) { x.Cluster = "other" }, want: ErrJavaTargetChanged},
		{name: "invalid Pod name", body: running, change: func(x *JavaTargetIdentity) { x.Pod = "../secret" }, want: ErrJavaTargetChanged},
		{name: "terminated container", body: `{"metadata":{"name":"orders-0","namespace":"orders","uid":"pod-uid","resourceVersion":"42"},"spec":{"securityContext":{"runAsUser":1000},"containers":[{"name":"app"}]},"status":{"phase":"Running","containerStatuses":[{"name":"app","containerID":"containerd://abc","state":{"terminated":{}}}]}}`, want: ErrJavaTargetNotRunning},
		{name: "deleting Pod", body: `{"metadata":{"name":"orders-0","namespace":"orders","uid":"pod-uid","resourceVersion":"42","deletionTimestamp":"2026-12-03T08:00:00Z"},"status":{"phase":"Running"}}`, want: ErrJavaTargetNotRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/namespaces/orders/pods/orders-0" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			client := NewClient(Config{ClusterID: "prod", APIURL: server.URL, Token: "test-token", CAData: ca})
			target := JavaTargetIdentity{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
			if tt.change != nil {
				tt.change(&target)
			}
			got, err := client.VerifyJavaTarget(context.Background(), target)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got error %v, want %v", err, tt.want)
			}
			if tt.want == nil && got.ResourceVersion != "42" {
				t.Fatalf("missing resource version: %+v", got)
			}
		})
	}
}

func TestVerifyJavaTargetPrefersContainerRunAsUserOverPodDefault(t *testing.T) {
	body := `{"metadata":{"name":"orders-0","namespace":"orders","uid":"pod-uid","resourceVersion":"42"},"spec":{"securityContext":{"runAsUser":1000,"runAsGroup":1000},"containers":[{"name":"app","securityContext":{"runAsUser":2000,"runAsGroup":3000}}]},"status":{"phase":"Running","containerStatuses":[{"name":"app","containerID":"containerd://abc","state":{"running":{}}}]}}`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	client := NewClient(Config{ClusterID: "prod", APIURL: server.URL, Token: "test-token", CAData: ca})
	target := JavaTargetIdentity{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	got, err := client.VerifyJavaTarget(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunAsUser == nil || *got.RunAsUser != 2000 || got.RunAsGroup == nil || *got.RunAsGroup != 3000 {
		t.Fatalf("container-level runtime identity must override Pod defaults: %+v", got)
	}
}
