package portal

import (
	"context"
	"encoding/json"
	"fmt"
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
	var restricted struct {
		Total int             `json:"total"`
		Items []javaOperation `json:"items"`
	}
	paged := query("/?cluster=dev&namespace=shared&page=1&limit=10", auditor, 200)
	if err := json.Unmarshal([]byte(paged), &restricted); err != nil || restricted.Total != 1 || len(restricted.Items) != 1 || restricted.Items[0].Pod != "app-stable-platform" {
		t.Fatalf("numbered audit exposed hidden totals: %s (%v)", paged, err)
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

func TestJavaOperationsNumberedPagination(t *testing.T) {
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "paging.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	a := javaSessionRoutes{store: store}
	for i := 0; i < 61; i++ {
		s := javaruntime.Session{ID: fmt.Sprintf("session-%d", i), CreatedBy: "local:tester", BusinessScope: []string{"orders"},
			Target: javaruntime.Target{Cluster: "dev", Namespace: "orders", Pod: fmt.Sprintf("pod-%02d", i), PodUID: "uid", Container: "app"}}
		result := "成功"
		if i%2 == 1 {
			result = "失败"
		}
		if _, err := a.recordOperation(t.Context(), s, "执行命令", "jvm", 1, result); err != nil {
			t.Fatal(err)
		}
	}
	admin := identity.Principal{Provider: permissions.AdminProvider, Subject: "local:admin"}
	type response struct {
		Items              []javaOperation `json:"items"`
		Next               int64           `json:"next"`
		Total, Page, Limit int
	}
	query := func(path string, status int) response {
		t.Helper()
		w := httptest.NewRecorder()
		a.operations(w, httptest.NewRequest(http.MethodGet, path, nil), admin)
		if w.Code != status {
			t.Fatalf("%s got %d: %s", path, w.Code, w.Body)
		}
		var got response
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	first := query("/?page=1&limit=10", 200)
	second := query("/?page=2&limit=10", 200)
	if first.Total != 61 || first.Page != 1 || first.Limit != 10 || len(first.Items) != 10 || first.Items[0].ID != 61 || second.Items[0].ID != 51 || second.Items[9].ID != 42 {
		t.Fatalf("unexpected paging: first=%+v second=%+v", first, second)
	}
	last := query("/?page=999999&limit=10", 200)
	if last.Page != 7 || len(last.Items) != 1 || last.Next != 0 || last.Items[0].ID != 1 {
		t.Fatalf("last page: %+v", last)
	}
	filtered := query("/?page=2&limit=5&result="+"%E5%A4%B1%E8%B4%A5"+"&q=pod-0", 200)
	if filtered.Total != 5 || filtered.Page != 1 || len(filtered.Items) != 5 {
		t.Fatalf("filters and count disagree: %+v", filtered)
	}
	empty := query("/?page=3&limit=15&q=missing", 200)
	if empty.Total != 0 || empty.Page != 1 || len(empty.Items) != 0 {
		t.Fatalf("empty page: %+v", empty)
	}
	legacy := query("/", 200)
	if len(legacy.Items) != 50 || legacy.Next != 12 {
		t.Fatalf("legacy paging changed: %+v", legacy)
	}
	older := query("/?before=12", 200)
	if len(older.Items) != 11 || older.Next != 0 || older.Items[0].ID != 11 {
		t.Fatalf("legacy continuation changed: %+v", older)
	}
	for _, raw := range []string{"page=0", "page=-1", "page=1.5", "page=1000001", "limit=0", "limit=101", "limit=abc", "page=", "page=1&before=12"} {
		query("/?"+raw, 400)
	}
}
