package kubernetes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestReadyWithoutCustomResources(t *testing.T) {
	client := NewClient(Config{APIURL: "https://offline.invalid"})
	if err := client.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}
func TestKubernetesRequestTimesOutWhenUpstreamStalls(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client := newEventTestClient(t, server, "test-token")

	ctx, cancel := context.WithTimeout(t.Context(), kubernetesRequestTimeout+3*time.Second)
	defer cancel()
	_, err := client.ListNamespaces(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("expected the backend client deadline to expire first, got client=%v caller=%v", err, ctx.Err())
	}
}
