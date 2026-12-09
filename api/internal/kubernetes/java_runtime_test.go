package kubernetes

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestIsJavaRuntimeCandidate(t *testing.T) {
	tests := []struct {
		name               string
		image              string
		command, args, env []string
		want               bool
		reason             string
	}{
		{name: "JDK image", image: "registry.example/app-temurin:21", want: true, reason: "image"},
		{name: "java command", image: "registry.example/app:1.0", command: []string{"/usr/bin/java"}, want: true, reason: "command"},
		{name: "java env name", image: "registry.example/app:1.0", env: []string{"JAVA_HOME"}, want: true, reason: "environment-name"},
		{name: "non Java", image: "nginx:1.27", command: []string{"nginx"}, env: []string{"PATH"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := isJavaRuntimeCandidate(tt.image, tt.command, tt.args, tt.env)
			if got != tt.want || reason != tt.reason {
				t.Fatalf("got (%v,%q), want (%v,%q)", got, reason, tt.want, tt.reason)
			}
		})
	}
}

func TestListJavaRuntimeCandidatesIsReadOnlyAndNamespaceScoped(t *testing.T) {
	var gotPath string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing bearer token")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"metadata":{"continue":"next-page"},"items":[
			{"metadata":{"name":"orders-7d8f","namespace":"orders","uid":"pod-uid","ownerReferences":[{"kind":"ReplicaSet","name":"orders-7d8f"}]},
			 "spec":{"nodeName":"worker-1","containers":[
			   {"name":"app","image":"registry.example/app:1","command":["/usr/bin/java"],"env":[{"name":"JAVA_HOME","value":"MUST_NOT_BE_RETURNED"}]},
			   {"name":"proxy","image":"nginx:1.27","command":["nginx"]}]},
			 "status":{"phase":"Running","containerStatuses":[{"name":"app","containerID":"containerd://abc123","ready":true,"restartCount":2,"state":{"running":{"startedAt":"2026-12-03T08:00:00Z"}}}]}}
		]}`)
	}))
	defer server.Close()
	cert := server.Certificate()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	client := NewClient(Config{ClusterID: "test-cluster", APIURL: server.URL, Token: "test-token", CAData: ca})
	page, err := client.ListJavaRuntimeCandidates(context.Background(), "orders", 25, "")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/namespaces/orders/pods" {
		t.Fatalf("unexpected API path: %s", gotPath)
	}
	if len(page.Items) != 1 {
		t.Fatalf("expected one Java candidate, got %d", len(page.Items))
	}
	item := page.Items[0]
	if item.PodUID != "pod-uid" || item.ContainerID != "containerd://abc123" || item.Cluster != "test-cluster" || item.Namespace != "orders" {
		t.Fatalf("unexpected candidate identity: %+v", item)
	}
	if page.ContinueToken != "next-page" || page.Limit != 25 {
		t.Fatalf("pagination metadata lost: %+v", page)
	}
	encoded := fmt.Sprintf("%+v", item)
	if strings.Contains(encoded, "MUST_NOT_BE_RETURNED") {
		t.Fatal("environment variable value leaked into candidate")
	}
}

func TestListJavaRuntimeCandidatesWithLanguageLabel(t *testing.T) {
	const app = `{"name":"app","image":"registry.example/orders:1","command":["/entrypoint.sh"]}`
	const sidecar = `{"name":"sidecar","image":"registry.example/temurin:21","command":["java"]}`
	const worker = `{"name":"worker","image":"registry.example/worker:1"}`
	tests := []struct {
		name, annotations, containers string
		want                          []string
	}{
		{name: "single ordinary container alongside init and ephemeral", annotations: `{}`, containers: app, want: []string{"app"}},
		{name: "ambiguity does not promote a Java sidecar", annotations: `{}`, containers: sidecar + "," + app},
		{name: "default application after sidecar", annotations: `{"kubectl.kubernetes.io/default-container":"app"}`, containers: sidecar + "," + app, want: []string{"app"}},
		{name: "explicit business containers take precedence", annotations: `{"kube-aiops.io/java-containers":"app, worker, app","kubectl.kubernetes.io/default-container":"sidecar"}`, containers: sidecar + "," + app + "," + worker, want: []string{"app", "worker"}},
		{name: "ignore explicitly named init and ephemeral containers", annotations: `{"kube-aiops.io/java-containers":"init, native-sidecar, debug"}`, containers: app},
		{name: "typo does not fall back to a different container", annotations: `{"kube-aiops.io/java-containers":"typo"}`, containers: app},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"items":[{
					"metadata":{"name":"orders-0","namespace":"orders","uid":"uid","labels":{"language_type":"java"},"annotations":%s},
					"spec":{"containers":[%s],
						"initContainers":[{"name":"init","image":"temurin:21"},{"name":"native-sidecar","image":"temurin:21","restartPolicy":"Always"}],
						"ephemeralContainers":[{"name":"debug","image":"temurin:21"}]},
					"status":{"phase":"Running","containerStatuses":[
						{"name":"app","containerID":"containerd://app","state":{"running":{"startedAt":"2026-12-05T00:00:00Z"}}},
						{"name":"sidecar","containerID":"containerd://sidecar","state":{"running":{"startedAt":"2026-12-05T00:00:00Z"}}}
					]}
				}]}`, tt.annotations, tt.containers)
			}))
			defer server.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			client := NewClient(Config{ClusterID: "dev", APIURL: server.URL, Token: "test-token", CAData: ca})
			page, err := client.ListJavaRuntimeCandidates(t.Context(), "orders", 50, "")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, item := range page.Items {
				if item.Detection != "label" {
					t.Errorf("container %q has detection %q, want label", item.Container, item.Detection)
				}
				got = append(got, item.Container)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("candidate containers = %q, want %q", got, tt.want)
			}
			for _, name := range []string{"app", "sidecar"} {
				matched, err := client.MatchJavaRuntimeCandidate(t.Context(), "orders", "orders-0", "uid", name, "containerd://"+name)
				if want := slices.Contains(tt.want, name); err != nil || matched != want {
					t.Errorf("target %s matched = %t, err = %v, want %t", name, matched, err, want)
				}
			}
		})
	}
}

func TestListJavaRuntimeCandidatesRejectsInvalidNamespaceAndPagination(t *testing.T) {
	client := NewClient(Config{})
	if _, err := client.ListJavaRuntimeCandidates(context.Background(), "../secret", 10, ""); err == nil {
		t.Fatal("invalid namespace accepted")
	}
	if _, err := client.ListJavaRuntimeCandidates(context.Background(), "orders", MaxJavaRuntimePageSize+1, ""); err == nil {
		t.Fatal("excessive page size accepted")
	}
	if _, err := client.ListJavaRuntimeCandidates(context.Background(), "orders", 10, "bad\ncontinue"); err == nil {
		t.Fatal("invalid continuation token accepted")
	}
	if err := client.Ready(context.Background()); err == nil {
		t.Fatal("unconfigured client unexpectedly ready")
	}
}

func TestJavaRuntimePodLabelSelectorPrecedesPagination(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("labelSelector") != "language_type=java" || query.Get("limit") != "20" || query.Get("continue") != "next" {
			t.Errorf("unexpected query: %v", query)
		}
		fmt.Fprint(w, `{"items":[{"metadata":{"name":"orders-0","namespace":"dev-bae","uid":"orders-uid","labels":{"language_type":"java","app.kubernetes.io/name":"orders"}},"spec":{"containers":[{"name":"orders","image":"registry/orders:1"},{"name":"proxy","image":"temurin:21"}]}},{"metadata":{"name":"ambiguous-0","namespace":"dev-bae","uid":"ambiguous-uid","labels":{"language_type":"java"}},"spec":{"nodeName":"dev-node","containers":[{"name":"primary","image":"registry/app:1"},{"name":"secondary","image":"registry/app:1"}]}}]}`)
	}))
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	client := NewClient(Config{ClusterID: "dev", APIURL: server.URL, Token: "test-token", CAData: ca})
	rules := DefaultJavaRules()
	ctx := WithJavaDiscoverySettings(t.Context(), JavaDiscoverySettings{PodLabel: "language_type=java", Rules: &rules, Preview: &rules})
	page, err := client.ListJavaRuntimeCandidates(ctx, "dev-bae", 20, "next")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Container != "orders" || page.Items[0].Detection != "label" || len(page.Preview) != 4 {
		t.Fatalf("unexpected results: %+v", page)
	}
	want := []JavaUnresolvedContainer{
		{Pod: "ambiguous-0", Container: "primary", Node: "dev-node"},
		{Pod: "ambiguous-0", Container: "secondary", Node: "dev-node"},
	}
	if page.Unresolved != len(want) || !reflect.DeepEqual(page.UnresolvedItems, want) {
		t.Fatalf("unexpected pending identities: %+v", page)
	}
}
