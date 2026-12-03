package kubernetes

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIsJavaRuntimeCandidate(t *testing.T) {
	tests := []struct {
		name string
		image string
		command, args, env []string
		want bool
		reason string
	}{
		{name:"JDK image", image:"registry.example/app-temurin:21", want:true, reason:"image"},
		{name:"java command", image:"registry.example/app:1.0", command:[]string{"/usr/bin/java"}, want:true, reason:"command"},
		{name:"java env name", image:"registry.example/app:1.0", env:[]string{"JAVA_HOME"}, want:true, reason:"environment-name"},
		{name:"non Java", image:"nginx:1.27", command:[]string{"nginx"}, env:[]string{"PATH"}, want:false},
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
	ca := pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE", Bytes:cert.Raw})
	if _, err := x509.SystemCertPool(); err != nil {
		t.Fatalf("system cert pool: %v", err)
	}
	client := NewClient(Config{ClusterID:"test-cluster", APIURL:server.URL, Token:"test-token", CAData:ca})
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
	_ = time.Second
}
