package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

type javaRuntimePortalBackend struct {
	testBackend
	page kubernetes.JavaRuntimePage
	err  error
}

func (b javaRuntimePortalBackend) ListJavaRuntimeCandidates(_ context.Context, namespace string, limit int, token string) (kubernetes.JavaRuntimePage, error) {
	if namespace != "orders" || limit != 25 || token != "cursor" {
		return kubernetes.JavaRuntimePage{}, errors.New("unexpected discovery arguments")
	}
	return b.page, b.err
}

func TestDirectoryBackendForwardsJavaRuntimeDiscovery(t *testing.T) {
	want := kubernetes.JavaRuntimePage{Limit: 25, Items: []kubernetes.JavaRuntimeCandidate{{Cluster: "remote", Namespace: "orders", Pod: "orders-0", Container: "app", Detection: "image"}}}
	backend := javaRuntimePortalBackend{page: want}
	wrapped := directoryBackend{Backend: backend}
	got, err := wrapped.ListJavaRuntimeCandidates(t.Context(), "orders", 25, "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Pod != "orders-0" || got.Limit != 25 {
		t.Fatalf("unexpected discovery page: %+v", got)
	}

	wantErr := errors.New("backend unavailable")
	wrapped = directoryBackend{Backend: javaRuntimePortalBackend{err: wantErr}}
	if _, err := wrapped.ListJavaRuntimeCandidates(t.Context(), "orders", 25, "cursor"); !errors.Is(err, wantErr) {
		t.Fatalf("backend error not forwarded: %v", err)
	}
}
