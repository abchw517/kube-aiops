package portal

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/security"
)

func TestManagedIdentityBootstrap(t *testing.T) {
	t.Setenv("AUTH_BOOTSTRAP_ADMIN", "true")
	t.Setenv("AUTH_LDAP_CA_FILE", "")
	writeIdentityTestFile(t, "AUTH_LDAP_ENCRYPTION_KEY_FILE", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("AUTH_ORIGIN", "https://portal.example.com")
	store, err := identitystore.Open(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := defaultProductionBundle(testLogger())
	managed, err := newOnboarding(store, &httpapi.ClusterBackends{Backend: testBackend{}})
	if err != nil {
		t.Fatal(err)
	}
	wrap, err := configureIdentityHandler(t.Context(), &bundle, store, managed)
	if err != nil {
		t.Fatal(err)
	}
	api, err := buildHandler(testLogger(), testBackend{}, 0, security.ModeProduction, bundle)
	if err != nil {
		t.Fatal(err)
	}
	handler := wrap(api)
	request := func(method, path, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://portal.example.com")
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	const login = "/api/v1/auth/login"
	initial := request("POST", login, `{"provider":"local","username":"admin","password":"admin123"}`, nil, 204).Result().Cookies()[0]
	status := request("GET", "/api/v1/admin/status", "", initial, 200)
	if !strings.Contains(status.Body.String(), `"mustChangePassword":true`) || !strings.Contains(status.Body.String(), `"admin":false`) {
		t.Fatalf("initial administrator must change password before gaining access: %s", status.Body.String())
	}
	request("GET", "/api/v1/clusters", "", initial, 403)
	request("GET", "/api/v1/admin/users", "", initial, 403)
	request("GET", "/api/v1/admin/environments", "", initial, 403)
	request("POST", "/api/v1/admin/password", `{"current":"admin123","password":"admin123"}`, initial, 400)
	request("GET", "/api/v1/clusters", "", initial, 403)
	request("POST", "/api/v1/admin/password", `{"current":"admin123","password":"fixture-changed-password"}`, initial, 204)
	request("GET", "/api/v1/admin/status", "", initial, 401)
	request("POST", login, `{"provider":"local","username":"admin","password":"admin123"}`, nil, 401)
	admin := request("POST", login, `{"provider":"local","username":"admin","password":"fixture-changed-password"}`, nil, 204).Result().Cookies()[0]
	status = request("GET", "/api/v1/admin/status", "", admin, 200)
	if !strings.Contains(status.Body.String(), `"mustChangePassword":false`) || !strings.Contains(status.Body.String(), `"admin":true`) {
		t.Fatalf("changed password must grant administrator access: %s", status.Body.String())
	}
	request("POST", "/api/v1/admin/users", `{"username":"alice","password":"fixture-alice-password","groups":["ops"]}`, admin, 204)
	alice := request("POST", login, `{"provider":"local","username":"alice","password":"fixture-alice-password"}`, nil, 204).Result().Cookies()[0]
	const timeoutURL = "/api/v1/admin/ai-services?action=timeout-policy"
	const proposed = `{"version":0,"config":{"syncSeconds":90,"rcaModelSeconds":180,"rcaTaskSeconds":215,"rcaLeaseSeconds":250,"slotWaitSeconds":15,"concurrency":6}}`
	request("GET", timeoutURL, "", nil, 401)
	request("GET", timeoutURL, "", alice, 403)
	request("POST", timeoutURL, proposed, alice, 403)
	request("GET", timeoutURL, "", admin, 200)
	defaults := request("GET", timeoutURL, "", admin, 200).Body.String()
	if !strings.Contains(defaults, `"syncSeconds":45`) || !strings.Contains(defaults, `"version":0`) {
		t.Fatal(defaults)
	}
	request("POST", timeoutURL, strings.Replace(proposed, `"rcaTaskSeconds":215`, `"rcaTaskSeconds":190`, 1), admin, 400)
	request("POST", timeoutURL, strings.Replace(proposed, `"rcaLeaseSeconds":250`, `"rcaLeaseSeconds":215`, 1), admin, 400)
	request("POST", timeoutURL, strings.Replace(proposed, `"slotWaitSeconds":15,`, "", 1), admin, 400)
	foreign := httptest.NewRequest("POST", timeoutURL, strings.NewReader(proposed))
	foreign.Header.Set("Origin", "https://foreign.example.org")
	foreign.AddCookie(admin)
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, foreign)
	if denied.Code != 403 {
		t.Fatal("cross origin", denied.Code)
	}
	saved := request("POST", timeoutURL, proposed, admin, 200).Body.String()
	if !strings.Contains(saved, `"version":1`) || !strings.Contains(saved, `"syncSeconds":90`) {
		t.Fatal(saved)
	}
	request("POST", timeoutURL, proposed, admin, 409)
	request("POST", timeoutURL, strings.Replace(proposed, `"version":0`, `"version":1`, 1), admin, 200)
	readback := request("GET", timeoutURL, "", admin, 200).Body.String()
	if !strings.Contains(readback, `"version":1`) || !strings.Contains(readback, `"rcaModelSeconds":180`) {
		t.Fatal(readback)
	}
	var count int
	if err := store.QueryRow("SELECT count(*) FROM operation_audit WHERE action='维护 Holmes 调查超时策略' AND target LIKE '%45/120/150/180/10/4 → 90/180/215/250/15/6%'").Scan(&count); err != nil || count != 1 {
		t.Fatal("missing audit", count, err)
	}
	const resetPolicy = `{"version":1,"config":{"syncSeconds":45,"rcaModelSeconds":120,"rcaTaskSeconds":150,"rcaLeaseSeconds":180,"slotWaitSeconds":10,"concurrency":4}}`
	reset := request("POST", timeoutURL, resetPolicy, admin, 200).Body.String()
	if !strings.Contains(reset, `"version":2`) || !strings.Contains(reset, `"syncSeconds":45`) {
		t.Fatal(reset)
	}
	const archiveURL = "/api/v1/history/diagnoses?cluster=local&id=old-pod"
	if _, err := store.Exec(`INSERT INTO diagnostic_archive VALUES('local','old-pod','old-key','{"id":"old-pod","cluster":"local","namespace":"dev"}');
 INSERT INTO finding_reviews VALUES('old-key',2,'review text')`); err != nil {
		t.Fatal(err)
	}
	request("GET", archiveURL, "", nil, 401)
	request("GET", archiveURL, "", alice, 404)
	archived := request("GET", archiveURL, "", admin, 200)
	if !strings.Contains(archived.Body.String(), "review text") || archived.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("review unavailable or cacheable")
	}
	request("GET", "/api/v1/history/diagnoses?cluster=other&id=old-pod", "", admin, 404)
	if _, err := store.Exec(`INSERT INTO diagnostic_archive VALUES('local','old-pod','recreated','{"id":"old-pod","cluster":"local","namespace":"dev"}')`); err != nil {
		t.Fatal(err)
	}
	request("GET", archiveURL, "", admin, 404)

	request("GET", "/api/v1/admin/users", "", alice, 403)
	request("GET", "/api/v1/admin/environments", "", alice, 403)
	request("GET", "/api/v1/admin/environments", "", admin, 200)
	request("GET", "/api/v1/clusters", "", alice, 403)
	request("PUT", "/api/v1/admin/policy", `{"version":"v1","rules":[{"effect":"allow","groups":["local:ops"],"capabilities":["clusters:list","environments:manage"],"scopes":[{"cluster":"*"}]}]}`, admin, 204)
	request("GET", "/api/v1/clusters", "", alice, 200)
	request("GET", "/api/v1/admin/environments", "", alice, 403)
	request("POST", "/api/v1/admin/environments", `{"id":"integration","name":"联调"}`, alice, 403)
	request("POST", "/api/v1/admin/environments", `{"id":"integration","name":"联调"}`, admin, 200)
	request("GET", "/api/v1/admin/business-lines", "", alice, 403)
	t.Setenv("AUTH_LDAP_BIND_PASSWORD_FILE", "")
	const rolesPath = "/api/v1/admin/roles"
	const role = `{"name":"观察员","groups":["local:ops"],"modules":["findings:list","findings:summary"],"cluster":"local","namespaces":["dev"]}`
	request("GET", rolesPath, "", alice, 403)
	request("POST", rolesPath, role, alice, 403)
	request("POST", rolesPath, strings.Replace(role, "findings:list", "secrets:read", 1), admin, 400)
	request("POST", rolesPath, role, admin, 204)
	request("POST", rolesPath, role, admin, 409)
	request("GET", "/api/v1/findings", "", alice, 410)
	request("GET", "/api/v1/findings?namespace=dev", "", alice, 410)
	request("GET", "/api/v1/findings?namespace=prod", "", alice, 403)
	request("GET", "/api/v1/findings/summary?namespace=dev", "", alice, 410)
	request("GET", "/api/v1/findings/summary?namespace=prod", "", alice, 403)
	var config struct {
		Roles       []authorization.Role `json:"roles"`
		LegacyRules []authorization.Rule `json:"legacyRules"`
	}
	rolesResponse := request("GET", rolesPath, "", admin, 200)
	if err := json.Unmarshal(rolesResponse.Body.Bytes(), &config); err != nil || len(config.Roles) != 1 || len(config.LegacyRules) != 1 {
		t.Fatalf("expected the new role and the existing rule: %s, %v", rolesResponse.Body.String(), err)
	}
	query := url.Values{"id": {config.Roles[0].ID}, "revision": {strconv.Itoa(config.Roles[0].Revision)}}
	request("PUT", rolesPath+"?"+query.Encode(), strings.Replace(role, "dev", "prod", 1), admin, 204)
	request("PUT", rolesPath+"?"+query.Encode(), role, admin, 409)
	request("DELETE", rolesPath+"?"+query.Encode(), "", admin, 409)
	request("GET", "/api/v1/findings?namespace=dev", "", alice, 403)
	request("GET", "/api/v1/findings?namespace=prod", "", alice, 410)
	restored, err := permissions.New(t.Context(), store)
	if err != nil {
		t.Fatalf("edited role not persisted: %v", err)
	}
	restoredRoles := httptest.NewRecorder()
	restored.Handle(restoredRoles, httptest.NewRequest("GET", rolesPath, nil), "roles", nil)
	if err := json.Unmarshal(restoredRoles.Body.Bytes(), &config); restoredRoles.Code != 200 || err != nil ||
		len(config.Roles) != 1 || len(config.Roles[0].Namespaces) != 1 || config.Roles[0].Namespaces[0] != "prod" {
		t.Fatalf("edited role not persisted: %s", restoredRoles.Body.String())
	}
	query.Set("revision", strconv.Itoa(config.Roles[0].Revision))
	request("DELETE", rolesPath+"?"+query.Encode(), "", admin, 204)
	request("GET", "/api/v1/findings?namespace=prod", "", alice, 403)
	request("GET", "/api/v1/clusters", "", alice, 200)

	const ldapPath = "/api/v1/admin/ldap"
	const settings = `{"url":"ldaps://directory.example.com","baseDN":"dc=example,dc=com","bindDN":"cn=reader,dc=example,dc=com","userFilter":"(uid=%s)","groupAttribute":"memberOf","bindPassword":"test-bind-password"}`
	request("PUT", ldapPath, settings, alice, 403)
	request("PUT", ldapPath, settings, admin, 409)
	w := request("GET", ldapPath, "", admin, 200)
	if strings.Contains(w.Body.String(), "bindPassword") || !strings.Contains(w.Body.String(), `"passwordConfigured":false`) {
		t.Fatalf("unverified configuration became active: %s", w.Body.String())
	}
	reloaded, err := permissions.New(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reloaded.Local(t.Context(), "admin", "admin123"); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("bootstrap must not reset the administrator password after restart: %v", err)
	}
	if p, err := reloaded.Local(t.Context(), "admin", "fixture-changed-password"); err != nil || p.Provider != permissions.AdminProvider {
		t.Fatalf("administrator password must survive restart: %v", err)
	}
	request("POST", "/api/v1/admin/ldap-test", `{}`, admin, 400)
}

func writeIdentityTestFile(t *testing.T, variable, contents string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(variable, path)
}
