package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/security"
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

func TestJavaRuntimeDiscoveryRouteRequiresAuthenticationAndUsesSession(t *testing.T) {
	t.Setenv("AUTH_BOOTSTRAP_ADMIN", "true")
	t.Setenv("AUTH_LDAP_CA_FILE", "")
	t.Setenv("AUTH_ORIGIN", "https://portal.example.com")
	writeIdentityTestFile(t, "AUTH_LDAP_ENCRYPTION_KEY_FILE", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")

	store, err := identitystore.Open(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	managed, err := newOnboarding(store, &httpapi.ClusterBackends{Backend: testBackend{}})
	if err != nil {
		t.Fatal(err)
	}
	managed.registry.SetLocal(httpapi.ClusterTarget{Backend: javaRuntimePortalBackend{
		page: kubernetes.JavaRuntimePage{Limit: 25, Items: []kubernetes.JavaRuntimeCandidate{{
			Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid",
			Container: "app", ContainerID: "containerd://abc", Detection: "image",
		}}},
	}})

	bundle := defaultProductionBundle(testLogger())
	wrap, err := configureIdentityHandler(t.Context(), &bundle, store, nil, managed)
	if err != nil {
		t.Fatal(err)
	}
	api, err := buildHandler(testLogger(), testBackend{}, 0, security.ModeProduction, bundle)
	if err != nil {
		t.Fatal(err)
	}
	handler := wrap(api)

	request := func(method, path, body string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", "https://portal.example.com")
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}

	request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local&namespace=orders", "", nil, http.StatusUnauthorized)
	login := request(http.MethodPost, "/api/v1/auth/login", `{"provider":"local","username":"admin","password":"admin123"}`, nil, http.StatusNoContent).Result().Cookies()[0]
	newPassword := strings.Repeat("j", 24)
	request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local&namespace=orders", "", login, http.StatusForbidden)
	request(http.MethodPost, "/api/v1/admin/password", fmt.Sprintf(`{"current":"admin123","password":%q}`, newPassword), login, http.StatusNoContent)
	admin := request(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"provider":"local","username":"admin","password":%q}`, newPassword), nil, http.StatusNoContent).Result().Cookies()[0]
	const rulesPath = "/api/v1/diagnostics/java/discovery-rules"
	request(http.MethodGet, rulesPath, "", nil, http.StatusUnauthorized)
	scope := rulesPath + "?cluster=local&namespace=orders"
	request(http.MethodGet, scope, "", admin, http.StatusOK)
	request(http.MethodPost, scope, `{"version":0,"scopeVersion":0}`, admin, http.StatusBadRequest)
	const published = `{"version":0,"scopeVersion":0,"config":{"rules":[]}}`
	request(http.MethodPost, rulesPath+"?cluster=local&namespace=elsewhere", published, admin, http.StatusOK)
	request(http.MethodPost, rulesPath+"?cluster=local&namespace=elsewhere", published, admin, http.StatusConflict)
	request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local", "", admin, http.StatusBadRequest)
	response := request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local&namespace=orders&limit=25&continue=cursor", "", admin, http.StatusOK)

	var result struct {
		Cluster   string                            `json:"cluster"`
		Namespace string                            `json:"namespace"`
		Items     []kubernetes.JavaRuntimeCandidate `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Cluster != "local" || result.Namespace != "orders" || len(result.Items) != 1 ||
		result.Items[0].PodUID != "pod-uid" || result.Items[0].ContainerID != "containerd://abc" {
		t.Fatalf("unexpected Java runtime discovery response: %+v", result)
	}
}
