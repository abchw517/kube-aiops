package portal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func TestJavaAuditRestrictsHistoricalBusinessRecords(t *testing.T) {
	ctx := t.Context()
	t.Setenv("AUTH_BOOTSTRAP_ADMIN", "true")
	t.Setenv("AUTH_ORIGIN", "https://portal.example")
	t.Setenv("AUTH_LDAP_CA_FILE", "")
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "operations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	admin, err := permissions.New(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	admin.SetScopeResolvers(func(context.Context, string) (string, error) { return "development", nil }, nil)
	if _, err := store.ExecContext(ctx, `INSERT INTO resource_catalog_ids(kind,alias,id,stable_key)
		VALUES('business-lines','platform','platform','stable-platform'),('business-lines','previous','previous','stable-previous');
		INSERT INTO namespace_business VALUES('dev','shared','stable-platform');
		UPDATE platform_identity SET document='{"accounts":{"ldap:auditor":{"id":"ldap:auditor","kind":"ldap","generation":"fixture","roles":["audit"]}},
		"roles":{"audit":{"id":"audit","grants":[
			{"code":"diagnosis.java-runtime.read","scope":{"environment":"development","cluster":"dev","namespace":"shared","business":"platform"}},
			{"code":"diagnosis.java-runtime.operation.read","scope":{"environment":"development","cluster":"dev","namespace":"shared","business":"platform"}}
		]}}}'`); err != nil {
		t.Fatal(err)
	}
	a := javaSessionRoutes{admin: admin, store: store}
	for _, binding := range []string{"stable-platform", "stable-previous"} {
		session := javaruntime.Session{ID: "audit-" + binding, CreatedBy: "local:operator", BusinessScope: []string{binding},
			Target: javaruntime.Target{Cluster: "dev", Namespace: "shared", Pod: "app-" + binding, PodUID: "fixture-uid", Container: "app"}}
		if _, err := a.recordOperation(ctx, session, "执行命令", "thread 42", 123, "成功"); err != nil {
			t.Fatal(err)
		}
	}
	auditor := identity.Principal{Provider: "platform-ldap", Subject: "ldap:auditor", SessionVersion: "fixture"}
	query := func(path string, p identity.Principal, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		a.operations(w, httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx), p)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	got := query("/?cluster=dev&namespace=shared", auditor, 200)
	if !strings.Contains(got, "app-stable-platform") || strings.Contains(got, "app-stable-previous") {
		t.Fatalf("audit crossed historical business binding: %s", got)
	}
	query("/?cluster=other&namespace=shared", auditor, 403)
	if _, err := store.ExecContext(ctx, "DELETE FROM namespace_business WHERE cluster='dev' AND namespace='shared'"); err != nil {
		t.Fatal(err)
	}
	query("/?cluster=dev&namespace=shared", auditor, 403)
	got = query("/", identity.Principal{Provider: permissions.AdminProvider, Subject: "local:admin"}, 200)
	if !strings.Contains(got, "app-stable-platform") || !strings.Contains(got, "app-stable-previous") {
		t.Fatalf("administrator could not retrieve prior audit: %s", got)
	}
}
