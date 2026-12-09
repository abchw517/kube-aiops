package kubernetes

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInjectJavaDebugContainer(t *testing.T) {
	image := "registry.example/arthas@sha256:" + strings.Repeat("a", 64)
	target := JavaTargetIdentity{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "uid-1", Container: "app", ContainerID: "containerd://abc"}
	for _, scenario := range []string{"success", "existing", "conflict", "invalid-image", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			reads, writes := 0, 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					reads++
					rv, uid, existing := "42", "uid-1", "[]"
					if scenario == "existing" {
						existing = `[{"name":"arthas-test"}]`
					}
					if scenario == "conflict" && reads == 2 {
						rv = "43"
					}
					if scenario == "stale" {
						uid = "uid-2"
					}
					fmt.Fprintf(w, `{"metadata":{"name":"orders-0","namespace":"orders","uid":%q,"resourceVersion":%q},"spec":{"securityContext":{"runAsUser":1000,"runAsGroup":1000},"containers":[{"name":"app"}],"ephemeralContainers":%s},"status":{"phase":"Running","containerStatuses":[{"name":"app","containerID":"containerd://abc","state":{"running":{}}}]}}`, uid, rv, existing)
					return
				}
				writes++
				if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/namespaces/orders/pods/orders-0/ephemeralcontainers" || r.Header.Get("Content-Type") != "application/strategic-merge-patch+json" {
					t.Errorf("unexpected mutation request")
				}
				var patch struct {
					Metadata map[string]string `json:"metadata"`
					Spec     struct {
						Containers []map[string]any `json:"ephemeralContainers"`
					} `json:"spec"`
				}
				if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
					t.Error(err)
					return
				}
				if patch.Metadata["resourceVersion"] != "42" || patch.Metadata["uid"] != "uid-1" || len(patch.Spec.Containers) != 1 {
					t.Errorf("unexpected preconditions or patch")
					return
				}
				item := patch.Spec.Containers[0]
				security, ok := item["securityContext"].(map[string]any)
				if item["image"] != image || item["targetContainerName"] != "app" || !ok || security["privileged"] != false || security["allowPrivilegeEscalation"] != false || security["runAsUser"] != float64(1000) || security["runAsGroup"] != float64(1000) || security["runAsNonRoot"] != true {
					t.Errorf("unexpected debug container policy")
				}
				fmt.Fprintf(w, `{"metadata":{"uid":"uid-1"},"spec":{"ephemeralContainers":[{"name":"arthas-test","image":%q,"targetContainerName":"app"}]}}`, image)
			}))
			defer server.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			client := NewClient(Config{ClusterID: "prod", APIURL: server.URL, Token: "test-token", CAData: ca})
			cfg := JavaDebugConfig{Image: image}
			if scenario == "invalid-image" {
				cfg.Image = "registry.example/arthas:latest"
			}
			got, err := client.InjectJavaDebugContainer(context.Background(), target, cfg, "arthas-test")
			if scenario == "success" {
				if err != nil || writes != 1 || got.Name != "arthas-test" {
					t.Fatalf("unexpected result: %+v %v writes=%d", got, err, writes)
				}
				return
			}
			want := ErrJavaDebugConflict
			if scenario == "invalid-image" {
				want = ErrJavaDebugImage
			} else if scenario == "stale" {
				want = ErrJavaTargetChanged
			}
			if !errors.Is(err, want) || writes != 0 {
				t.Fatalf("expected refusal without mutation: %v writes=%d", err, writes)
			}
		})
	}
}

func TestJavaDebugImagePullFailurePreservesPendingCleanupState(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"metadata":{"uid":"uid-1"},"spec":{"ephemeralContainers":[{"name":"arthas-test","targetContainerName":"app"}]},"status":{"ephemeralContainerStatuses":[{"name":"arthas-test","state":{"waiting":{"reason":"ImagePullBackOff"}}}]}}`)
	}))
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	client := NewClient(Config{ClusterID: "prod", APIURL: server.URL, Token: "test-token", CAData: ca})
	target := JavaTargetIdentity{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "uid-1", Container: "app"}
	if err := client.WaitJavaDebugRunning(t.Context(), target, "arthas-test"); !errors.Is(err, ErrJavaDebugImagePull) {
		t.Fatalf("expected image pull error, got %v", err)
	}
	if state, err := client.JavaDebugStatus(t.Context(), target, "arthas-test"); err != nil || state != JavaDebugPending {
		t.Fatalf("cleanup should still see a pending container: %s %v", state, err)
	}
}
