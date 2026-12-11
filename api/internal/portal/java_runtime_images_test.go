package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type javaImageWriterBeforeExec struct {
	javaImageWriter
	beforeExec func()
}

func (store javaImageWriterBeforeExec) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	store.beforeExec()
	return store.javaImageWriter.ExecContext(ctx, query, args...)
}

func TestJavaImageRevisionSelection(t *testing.T) {
	const repo = "registry.example.test/kube-aiops/arthas@sha256:"
	deployment, global, scoped := repo+strings.Repeat("1", 64), repo+strings.Repeat("2", 64), repo+strings.Repeat("3", 64)
	t.Setenv("JAVA_RUNTIME_DEBUG_IMAGE", deployment)
	path := filepath.Join(t.TempDir(), "images.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE java_runtime_image_revisions (
		id INTEGER PRIMARY KEY AUTOINCREMENT, cluster TEXT NOT NULL, namespace TEXT NOT NULL, image TEXT NOT NULL,
		base_version INTEGER NOT NULL, author TEXT NOT NULL, reviewer TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL CHECK(state IN ('PENDING','PUBLISHED','REJECTED')), created_at INTEGER NOT NULL);
		INSERT INTO java_runtime_image_revisions(cluster,namespace,image,base_version,author,reviewer,state,created_at)
		VALUES('','',?,0,'local:author','local:reviewer','PUBLISHED',1),
			('local','orders',?,0,'local:author','','PENDING',2)`, global, scoped)
	legacy.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err := identitystore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entries := []javaCatalogImage{{Image: global, ArthasVersion: "4.3.4", JDK: "21", Architectures: []string{"amd64"}},
		{Image: scoped, ArthasVersion: "4.3.4", JDK: "21", Architectures: []string{"amd64", "arm64"}}}
	file := filepath.Join(t.TempDir(), "legacy.json")
	payload, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, payload, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE", file)

	ctx := t.Context()
	for range 2 {
		if err := importLegacyJavaImages(ctx, store); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE", "")
	if entries, err := listJavaCatalogImages(ctx, store); err != nil || len(entries) != 2 {
		t.Fatalf("legacy catalog not persisted: %+v (%v)", entries, err)
	}
	history := func(cluster, ns string) []javaImageRow {
		t.Helper()
		rows, err := listJavaImageHistory(ctx, store, cluster, ns)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	change := func(cluster, ns, action, image string, version, target int64, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		accepted := publishJavaImage(response, ctx, store, cluster, ns, "local:publisher", javaImageChange{
			Action: action, Image: image, Version: &version, Note: "OPS-2", Target: target,
		})
		if response.Code != want || accepted != (want == http.StatusOK) {
			t.Fatalf("%s: accepted=%v status=%d want=%d body=%s", action, accepted, response.Code, want, response.Body)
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
	current("local", "orders", global, "global")
	if rows := history("local", "orders"); len(rows) != 0 {
		t.Fatalf("legacy pending revision appeared in history: %+v", rows)
	}
	change("local", "orders", "publish", deployment, 0, 0, http.StatusUnprocessableEntity)
	change("local", "", "publish", scoped, 0, 0, http.StatusOK)
	clusterID := history("local", "")[0].ID
	current("local", "tools", scoped, "cluster")
	change("local", "orders", "publish", global, 0, 0, http.StatusOK)
	change("local", "orders", "publish", scoped, 0, 0, http.StatusConflict)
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

	change("local", "orders", "inherit", "", before.Revision, 0, http.StatusOK)
	current("local", "orders", scoped, "cluster")
	inherit := history("local", "orders")[0].ID
	change("local", "orders", "rollback", "", inherit, clusterID, http.StatusConflict)
	change("local", "orders", "rollback", "", inherit, 2, http.StatusConflict)
	change("local", "orders", "rollback", "", inherit, before.Revision, http.StatusOK)
	after := current("local", "orders", global, "namespace")
	rows := history("local", "orders")
	if len(rows) != 3 || rows[0].ID == before.Revision || rows[0].RollbackFrom != before.Revision || rows[0].Note != "OPS-2" ||
		rows[0].Author != "local:publisher" || rows[0].CreatedAt <= 0 {
		t.Fatalf("rollback did not append traceable history: %+v", rows)
	}
	items, err := store.ListJavaApprovals(ctx, target.Cluster, target.Namespace, approval.Requester, false, now, after.ApprovalKey())
	if err != nil || len(items) != 1 || items[0].Status != "EXPIRED" {
		t.Fatalf("old diagnostic approval remained usable after rollback: %+v (%v)", items, err)
	}
	approval.ID, approval.DebugImage = "second", after.ApprovalKey()
	if err := store.CreateJavaApproval(ctx, approval, now); err != nil {
		t.Fatalf("obsolete approval blocked new request: %v", err)
	}

	// Simulate a concurrent delete after rollback has read its target, but before it inserts the new revision.
	racingStore := javaImageWriterBeforeExec{javaImageWriter: store, beforeExec: func() {
		response := httptest.NewRecorder()
		if !deleteJavaImageVersion(response, ctx, store, "local", "orders", "local:deleter",
			javaImageChange{Version: &after.Revision, Target: inherit}) {
			t.Fatalf("competing delete failed: %s", response.Body)
		}
	}}
	response := httptest.NewRecorder()
	if publishJavaImage(response, ctx, racingStore, "local", "orders", "local:publisher",
		javaImageChange{Action: "rollback", Version: &after.Revision, Target: inherit, Note: "OPS-6"}) ||
		response.Code != http.StatusConflict {
		t.Fatalf("rollback used a target deleted during its write: %d %s", response.Code, response.Body)
	}
	if effective := current("local", "orders", global, "namespace"); effective.Revision != after.Revision {
		t.Fatalf("competing delete changed the current revision: %+v", effective)
	}
}

func TestJavaImageRoutesRequireActionAndScopeGrants(t *testing.T) {
	const origin = "https://portal.example"
	const path = "/api/v1/diagnostics/java/runtime-images"
	const scope = path + "?cluster=dev&namespace=orders"
	const cluster = path + "?cluster=dev"
	t.Setenv("AUTH_ORIGIN", origin)
	t.Setenv("AUTH_BOOTSTRAP_ADMIN", "true")
	t.Setenv("AUTH_LDAP_CA_FILE", "")
	ctx := t.Context()
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "images.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	admin, err := permissions.New(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	admin.SetScopeResolvers(func(_ context.Context, cluster string) (string, error) {
		if cluster == "dev" {
			return "development", nil
		}
		return "", nil
	}, nil)

	const grants = `{
		"accounts": {
			"ldap:reader":{"id":"ldap:reader","kind":"ldap","generation":"fixture","roles":["read"]},
			"ldap:registrar":{"id":"ldap:registrar","kind":"ldap","generation":"fixture","roles":["register"]},
			"ldap:combined":{"id":"ldap:combined","kind":"ldap","generation":"fixture","roles":["read","register","publish"]},
			"ldap:publisher":{"id":"ldap:publisher","kind":"ldap","generation":"fixture","roles":["read","publish"]},
			"ldap:rollback":{"id":"ldap:rollback","kind":"ldap","generation":"fixture","roles":["read","rollback"]},
			"ldap:deleter":{"id":"ldap:deleter","kind":"ldap","generation":"fixture","roles":["read","delete"]}
		},
		"roles": {
			"read":{"id":"read","grants":[{"code":"diagnosis.java-runtime.read","scope":{"environment":"development","cluster":"dev","namespace":"orders"}}]},
			"register":{"id":"register","grants":[{"code":"diagnosis.java-runtime.image.register","scope":{}}]},
			"delete":{"id":"delete","grants":[{"code":"diagnosis.java-runtime.image.delete","scope":{"environment":"development","cluster":"dev","namespace":"orders"}}]},
			"publish":{"id":"publish","grants":[
				{"code":"diagnosis.java-runtime.image.publish","scope":{"environment":"development","cluster":"dev","namespace":"orders"}},
				{"code":"diagnosis.java-runtime.image.cluster.publish","scope":{"environment":"development","cluster":"dev"}}
			]},
			"rollback":{"id":"rollback","grants":[
				{"code":"diagnosis.java-runtime.image.rollback","scope":{"environment":"development","cluster":"dev","namespace":"orders"}},
				{"code":"diagnosis.java-runtime.image.global.publish","scope":{}}
			]}
		}
	}`
	if _, err := store.ExecContext(ctx, "UPDATE platform_identity SET document=? WHERE id=1", grants); err != nil {
		t.Fatal(err)
	}
	sessions, err := identity.NewSessions(origin, map[string]identity.PasswordVerifier{
		"ldap": func(_ context.Context, name, _ string) (identity.Principal, error) {
			return identity.Principal{Provider: "platform-ldap", Subject: "ldap:" + name, SessionVersion: "fixture"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerJavaImageRoutes(mux, admin, sessions, store)
	handler := sessions.Wrap(mux)
	request := func(method, url, data string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(data)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, url, w.Code, want, w.Body)
		}
		return w
	}
	login := func(name string) *http.Cookie {
		return request(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"provider":"ldap","username":%q,"password":"fixture"}`, name),
			nil, http.StatusNoContent).Result().Cookies()[0]
	}
	reader, registrar, publisher, rollback := login("reader"), login("registrar"), login("publisher"), login("rollback")
	imageA := "registry.example/arthas@sha256:" + strings.Repeat("a", 64)
	imageB := "registry.example/arthas@sha256:" + strings.Repeat("b", 64)
	registration := func(image string) string {
		return fmt.Sprintf(`{"action":"register","image":%q,"arthasVersion":"4.3.4","jdk":"21","architectures":["amd64","arm64"]}`, image)
	}
	publish := func(image string, version int64) string {
		return fmt.Sprintf(`{"action":"publish","image":%q,"version":%d,"note":"OPS-1"}`, image, version)
	}
	request(http.MethodGet, path, "", nil, http.StatusUnauthorized)
	request(http.MethodPost, path, registration(imageA), reader, http.StatusForbidden)
	request(http.MethodPost, path, registration(imageA), publisher, http.StatusForbidden)
	request(http.MethodPost, path, registration(imageA), registrar, http.StatusNoContent)
	request(http.MethodPost, path, registration(imageA), registrar, http.StatusConflict)
	request(http.MethodPost, path, registration(imageB), registrar, http.StatusNoContent)
	request(http.MethodPost, scope, publish(imageA, 0), registrar, http.StatusForbidden)
	request(http.MethodPost, scope, publish(imageA, 0), reader, http.StatusForbidden)
	request(http.MethodPost, path+"?cluster=dev&namespace=other", publish(imageA, 0), publisher, http.StatusForbidden)
	request(http.MethodPost, path, publish(imageA, 0), publisher, http.StatusForbidden)
	request(http.MethodPost, cluster, publish(imageA, 0), publisher, http.StatusNoContent)
	request(http.MethodPost, path, publish(imageB, 0), rollback, http.StatusNoContent)
	request(http.MethodPost, scope, publish(imageA, 0), publisher, http.StatusNoContent)

	type imageView struct {
		Effective      *javaEffectiveImage `json:"effective"`
		History        []javaImageRow      `json:"history"`
		Version        int64               `json:"version"`
		CanRegister    bool                `json:"canRegister"`
		CanPublish     bool                `json:"canPublish"`
		CanRollback    bool                `json:"canRollback"`
		CanDelete      bool                `json:"canDelete"`
		DeletedHistory []javaImageRow      `json:"deletedHistory"`
		Inherited      *javaEffectiveImage `json:"inherited"`
	}
	read := func(url string, actor *http.Cookie) imageView {
		t.Helper()
		var view imageView
		if err := json.Unmarshal(request(http.MethodGet, url, "", actor, http.StatusOK).Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	if view := read(path, registrar); view.Effective != nil || !view.CanRegister || view.CanPublish || view.CanRollback || len(view.History) > 0 {
		t.Fatalf("registrar received global scope access: %+v", view)
	}
	previous := read(scope, reader)
	if previous.Effective == nil || previous.Effective.Image != imageA || previous.CanPublish || previous.CanRollback || previous.CanDelete ||
		previous.CanRegister || len(previous.History) != 1 {
		t.Fatalf("read-only scope view failed: %+v", previous)
	}
	request(http.MethodPost, scope, publish(imageA, previous.Version), publisher, http.StatusConflict)
	request(http.MethodPost, scope, publish(imageB, previous.Version), publisher, http.StatusNoContent)
	newVersion := read(scope, reader).Version
	rollbackBody := fmt.Sprintf(`{"action":"rollback","version":%d,"target":%d,"note":"OPS-2"}`, newVersion, previous.Version)
	request(http.MethodPost, scope, rollbackBody, publisher, http.StatusForbidden)
	request(http.MethodPost, scope, rollbackBody, rollback, http.StatusNoContent)
	if view := read(scope, reader); view.Effective == nil || view.Effective.Image != imageA || len(view.History) != 3 ||
		view.Version <= newVersion || view.History[0].RollbackFrom != previous.Version {
		t.Fatalf("rollback did not restore scope and append history: %+v", view)
	}

	combined := login("combined")
	imageC := "registry.example/arthas@sha256:" + strings.Repeat("c", 64)
	combinedBody := func(version int64) string {
		return fmt.Sprintf(`{"action":"register-publish","name":"标准镜像","image":%q,"version":%d,"note":"OPS-3","arthasVersion":"4.3.4","jdk":"21","architectures":["amd64"]}`, imageC, version)
	}
	current := read(scope, reader)
	request(http.MethodPost, scope, combinedBody(current.Version), registrar, http.StatusForbidden)
	request(http.MethodPost, scope, combinedBody(current.Version), publisher, http.StatusForbidden)
	request(http.MethodPost, scope, combinedBody(previous.Version), combined, http.StatusConflict)
	if registered, err := javaImageCatalogEntry(ctx, store, imageC); err != nil || registered {
		t.Fatalf("failed publication left a partial catalog entry: registered=%t error=%v", registered, err)
	}
	request(http.MethodPost, scope, combinedBody(current.Version), combined, http.StatusNoContent)
	view := read(scope, reader)
	if view.Effective.Image != imageC || view.History[0].Operation != "register-publish" {
		t.Fatalf("atomic registration and publication did not go live: %+v", view)
	}
	request(http.MethodPost, scope, combinedBody(view.Version), combined, http.StatusConflict)
	deleter := login("deleter")
	if scoped := read(scope, deleter); !scoped.CanDelete || scoped.CanRollback || scoped.CanPublish {
		t.Fatalf("delete grant should be independent: %+v", scoped)
	}
	deleteBody := func(version, target int64) string {
		return fmt.Sprintf(`{"action":"delete","version":%d,"target":%d}`, version, target)
	}
	request(http.MethodPost, scope, deleteBody(view.Version, newVersion), rollback, http.StatusForbidden)
	request(http.MethodPost, scope, deleteBody(view.Version, newVersion), publisher, http.StatusForbidden)
	request(http.MethodPost, cluster, deleteBody(view.Version, newVersion), deleter, http.StatusForbidden)
	request(http.MethodPost, scope, deleteBody(view.Version, view.Version), deleter, http.StatusConflict)
	request(http.MethodPost, scope, deleteBody(newVersion, previous.Version), deleter, http.StatusConflict)
	clusterTarget := read(cluster, publisher).Version
	request(http.MethodPost, scope, deleteBody(view.Version, clusterTarget), deleter, http.StatusConflict)
	request(http.MethodPost, scope, deleteBody(view.Version, newVersion), deleter, http.StatusNoContent)
	request(http.MethodPost, scope, deleteBody(view.Version, newVersion), deleter, http.StatusConflict)
	request(http.MethodPost, scope, fmt.Sprintf(`{"action":"rollback","version":%d,"target":%d,"note":"OPS-4"}`, view.Version, newVersion), rollback, http.StatusConflict)
	deleted := read(scope, reader)
	if deleted.Version != view.Version || deleted.Effective.Image != imageC || len(deleted.History) != len(view.History)-1 ||
		len(deleted.DeletedHistory) != 1 || deleted.DeletedHistory[0].ID != newVersion || deleted.DeletedHistory[0].DeletedBy != "ldap:deleter" ||
		deleted.DeletedHistory[0].DeletedAt <= 0 || deleted.DeletedHistory[0].Image != imageB || deleted.DeletedHistory[0].Author != "ldap:publisher" {
		t.Fatalf("unexpected deleted history or effective selection: %+v", deleted)
	}
	if registered, err := javaImageCatalogEntry(ctx, store, imageB); err != nil || !registered {
		t.Fatalf("deletion altered the shared catalog: registered=%t error=%v", registered, err)
	}
	request(http.MethodPost, scope, fmt.Sprintf(`{"action":"inherit","version":%d,"note":"OPS-5"}`, view.Version), publisher, http.StatusNoContent)
	if inherited := read(scope, reader); inherited.Inherited == nil || inherited.Inherited.Source != "cluster" ||
		inherited.Inherited.Image != imageA || inherited.Effective.Image != inherited.Inherited.Image {
		t.Fatalf("missing inherited scope preview: %+v", inherited)
	}

}
