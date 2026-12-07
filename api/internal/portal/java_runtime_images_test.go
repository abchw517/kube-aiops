package portal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestJavaImageRevisionSelection(t *testing.T) {
	const repo = "registry.example.test/kube-aiops/arthas@sha256:"
	deployment, global, scoped := repo+strings.Repeat("1", 64), repo+strings.Repeat("2", 64), repo+strings.Repeat("3", 64)
	t.Setenv("JAVA_RUNTIME_DEBUG_IMAGE", deployment)
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "images.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entries := []javaApprovedImage{{Image: global, ArthasVersion: "4.3.4", JDK: "21", Architectures: []string{"amd64"}},
		{Image: scoped, ArthasVersion: "4.3.4", JDK: "21", Architectures: []string{"amd64", "arm64"}}}
	file := filepath.Join(t.TempDir(), "approved.json")
	payload, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, payload, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE", file)
	verified, err := approvedJavaImages()
	if err != nil || len(verified) != 2 {
		t.Fatalf("failed to load approved digests: %v (%v)", verified, err)
	}

	ctx := t.Context()
	pending := func(cluster, ns, image string, base int64) int64 {
		t.Helper()
		res, err := store.ExecContext(ctx, `INSERT INTO java_runtime_image_revisions(cluster,namespace,image,base_version,author,state,created_at)
			VALUES(?,?,?,?,'local:author','PENDING',1)`, cluster, ns, image, base)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	review := func(cluster, ns, reviewer string, id int64, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx)
		accepted := reviewJavaImage(response, request, store, cluster, ns, reviewer, id, "publish", verified)
		if response.Code != want || accepted != (want == http.StatusOK) {
			t.Fatalf("review %d: accepted=%v status=%d want=%d body=%s", id, accepted, response.Code, want, response.Body)
		}
	}
	current := func(cluster, ns, wantImage, wantSource string) javaEffectiveImage {
		t.Helper()
		image, err := resolveJavaImage(ctx, store, cluster, ns)
		if err != nil || image.Image != wantImage || image.Source != wantSource {
			t.Fatalf("scope %s/%s: got %+v (%v), want %s / %s", cluster, ns, image, err, wantImage, wantSource)
		}
		return image
	}
	current("local", "orders", deployment, "deployment")
	globalID := pending("", "", global, 0)
	review("", "", "local:author", globalID, http.StatusConflict)
	current("local", "orders", deployment, "deployment")
	review("", "", "local:reviewer", globalID, http.StatusOK)
	current("local", "orders", global, "global")
	review("local", "orders", "local:reviewer", pending("local", "orders", deployment, 0), http.StatusUnprocessableEntity)
	clusterID := pending("local", "", scoped, 0)
	review("local", "", "local:reviewer", clusterID, http.StatusOK)
	current("local", "tools", scoped, "cluster")
	id, concurrentlySubmitted := pending("local", "orders", global, 0), pending("local", "orders", scoped, 0)
	review("local", "orders", "local:reviewer", id, http.StatusOK)
	review("local", "orders", "local:reviewer", concurrentlySubmitted, http.StatusConflict)
	before := current("local", "orders", global, "namespace")

	target := javaruntime.Target{Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "orders-uid", Container: "app", ContainerID: "containerd://abc"}
	now := time.Now()
	approval := javaruntime.Approval{ID: "first", Requester: "local:author", Target: target, Ticket: "OPS-1", DebugImage: before.ApprovalKey(), ExpiresAt: now.Add(time.Hour)}
	if err := store.CreateJavaApproval(ctx, approval, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ReviewJavaApproval(ctx, approval.ID, target.Cluster, target.Namespace, "local:reviewer", "APPROVED", now, before.ApprovalKey()); err != nil {
		t.Fatal(err)
	}

	inherit := pending("local", "orders", "", id)
	review("local", "orders", "local:reviewer", inherit, http.StatusOK)
	current("local", "orders", scoped, "cluster")
	rollback := pending("local", "orders", global, inherit)
	review("local", "orders", "local:reviewer", rollback, http.StatusOK)
	after := current("local", "orders", global, "namespace")
	items, err := store.ListJavaApprovals(ctx, target.Cluster, target.Namespace, approval.Requester, false, now, after.ApprovalKey())
	if err != nil || len(items) != 1 || items[0].Status != "EXPIRED" {
		t.Fatalf("old approval remained usable after rollback: %+v (%v)", items, err)
	}
	approval.ID, approval.DebugImage = "second", after.ApprovalKey()
	if err := store.CreateJavaApproval(ctx, approval, now); err != nil {
		t.Fatalf("obsolete approval blocked new request: %v", err)
	}
}
