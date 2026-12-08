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
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"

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

func (b javaRuntimePortalBackend) ListNamespaces(context.Context) ([]kubernetes.Namespace, error) {
	return []kubernetes.Namespace{{Name: "orders"}, {Name: "unassigned"}, {Name: "history"}}, nil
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
	if _, err := store.ExecContext(t.Context(), `INSERT INTO resource_catalog_ids(kind,alias,id,stable_key)
	    VALUES('business-lines','orders','orders','fixture-orders');
	    INSERT INTO namespace_business VALUES('local','orders','fixture-orders'),('local','history','fixture-orders'),('local','removed','fixture-orders');`); err != nil {
		t.Fatal(err)
	}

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
	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		if managed.javaRuntimeDone != nil {
			<-managed.javaRuntimeDone
		}
	}()
	t.Setenv("JAVA_RUNTIME_ALLOW_UNAUTHENTICATED_LAB", "")
	wrap, err := configureIdentityHandler(ctx, &bundle, store, nil, managed)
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
	jvmClusters := request(http.MethodGet, "/api/v1/diagnostics/java/clusters", "", admin, http.StatusOK)
	if !strings.Contains(jvmClusters.Body.String(), `"id":"local"`) {
		t.Fatalf("assigned JVM cluster missing: %s", jvmClusters.Body)
	}
	visible := request(http.MethodGet, "/api/v1/diagnostics/java/namespaces?cluster=local", "", admin, http.StatusOK)
	if !strings.Contains(visible.Body.String(), `"orders"`) || strings.Contains(visible.Body.String(), `"unassigned"`) || strings.Contains(visible.Body.String(), `"removed"`) {
		t.Fatalf("scope list exposed unassigned or missing namespaces: %s", visible.Body)
	}
	request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local&namespace=unassigned", "", admin, http.StatusForbidden)
	t.Run("policy and image configuration independent of Pod discovery", func(t *testing.T) {
		const route = "/api/v1/diagnostics/java/runtime-policy?cluster=local&namespace=orders"
		request(http.MethodGet, route, "", nil, http.StatusUnauthorized)
		request(http.MethodGet, "/api/v1/diagnostics/java/runtime-policy?cluster=local", "", admin, http.StatusBadRequest)
		baseline := request(http.MethodGet, route, "", admin, http.StatusOK)
		if !strings.Contains(baseline.Body.String(), `"discoveryConfigured":true`) {
			t.Fatalf("configured discovery adapter missing: %s", baseline.Body)
		}
		const input = `{"revision":0,"enabled":false,"defaultTTLMinutes":10,"maxActive":2}`
		request(http.MethodPost, route, input, admin, http.StatusNoContent)
		request(http.MethodPost, route, input, admin, http.StatusConflict)
		saved := request(http.MethodGet, route, "", admin, http.StatusOK)
		if !strings.Contains(saved.Body.String(), `"executionReason":"EXECUTION_POLICY_DISABLED"`) ||
			!strings.Contains(saved.Body.String(), `"defaultTTLMinutes":10`) {
			t.Fatalf("unexpected policy after save: %s", saved.Body)
		}
		request(http.MethodGet, "/api/v1/diagnostics/java/runtime-images?cluster=local&namespace=orders", "", admin, http.StatusOK)
		request(http.MethodGet, "/api/v1/diagnostics/java/runtime-images", "", admin, http.StatusOK)
	})

	t.Run("session history without a scoped executor", func(t *testing.T) {
		if managed.javaRuntime.Configured(javaruntime.Target{Cluster: "local", Namespace: "orders"}) {
			t.Fatal("fixture unexpectedly configured a scoped executor")
		}
		request(http.MethodGet, javaSessionsPath, "", nil, http.StatusUnauthorized)
		reply := request(http.MethodGet, javaSessionsPath, "", admin, http.StatusOK)
		if !strings.Contains(reply.Body.String(), `"items":[]`) || !strings.Contains(reply.Body.String(), `"executionMode":"RECOVERY_ONLY"`) {
			t.Fatalf("expected empty history and execution mode: %s", reply.Body.String())
		}

		manager := javaruntime.NewManager(store)
		target := javaruntime.Target{Cluster: "local", Namespace: "history", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
		own, err := manager.Create(t.Context(), target, "local:admin", 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, next := range []javaruntime.State{javaruntime.StateAuthorizing, javaruntime.StateInjecting,
			javaruntime.StateDiscoveringPID, javaruntime.StateAttaching, javaruntime.StateReady, javaruntime.StateActive} {
			own, err = manager.Transition(t.Context(), own.ID, own.CreatedBy, own.State, next, "", "")
			if err != nil {
				t.Fatal(err)
			}
		}
		now := time.Now().UTC()
		if err := store.SaveJavaRuntimeEvidence(t.Context(), own.CreatedBy, javaruntime.Evidence{
			ID: "history-evidence", SessionID: own.ID, CollectedAt: now, ExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		target.Pod, target.PodUID = "orders-1", "other-pod"
		other, err := manager.Create(t.Context(), target, "local:someone-else", 0)
		if err != nil {
			t.Fatal(err)
		}
		reply = request(http.MethodGet, javaSessionsPath, "", admin, http.StatusOK)
		if strings.Contains(reply.Body.String(), other.ID) || !strings.Contains(reply.Body.String(), own.ID) {
			t.Fatalf("expected only own session: %s", reply.Body.String())
		}
		request(http.MethodGet, javaSessionsPath+"/"+other.ID, "", admin, http.StatusNotFound)
		request(http.MethodGet, javaSessionsPath+"/"+own.ID, "", admin, http.StatusOK)
		reply = request(http.MethodGet, javaSessionsPath+"/"+own.ID+"/status", "", admin, http.StatusOK)
		for _, field := range []string{`"candidates":[]`, `"canEnd":false`, `"canSelect":false`, `"canInvestigate":false`, `"canCommand":false`} {
			if !strings.Contains(reply.Body.String(), field) {
				t.Fatalf("read-only status missing %s: %s", field, reply.Body.String())
			}
		}
		reply = request(http.MethodGet, javaSessionsPath+"/"+own.ID+"/evidence", "", admin, http.StatusOK)
		if !strings.Contains(reply.Body.String(), "history-evidence") {
			t.Fatalf("expected stored evidence: %s", reply.Body.String())
		}
		request(http.MethodPost, javaSessionsPath, "{}", admin, http.StatusBadRequest)
	})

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
