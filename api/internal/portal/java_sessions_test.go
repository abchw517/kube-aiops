package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/apidocs"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/security"
	"golang.org/x/net/websocket"
)

const labPodPath = "/api/v1/namespaces/orders/pods/orders-0"
const labHeapPayload = "JAVA PROFILE 1.0.2\x00fixture"
const labHeapToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type javaRuntimeLab struct {
	mu          sync.Mutex
	debug       string
	debugImage  string
	agent       bool
	exited      bool
	attachCount int
	stopCount   int
}

func (lab *javaRuntimeLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	lab.mu.Lock()
	defer lab.mu.Unlock()
	pod := map[string]any{
		"metadata": map[string]any{"name": "orders-0", "namespace": "orders", "uid": "pod-uid", "resourceVersion": "8", "labels": map[string]string{"app.kubernetes.io/name": "orders-api"}},
		"spec": map[string]any{
			"securityContext": map[string]any{"runAsUser": 1000, "runAsGroup": 1000},
			"containers":      []map[string]any{{"name": "app", "image": "temurin:21"}},
		},
		"status": map[string]any{"phase": "Running", "containerStatuses": []map[string]any{{
			"name": "app", "ready": true, "containerID": "containerd://abcd1234abcd", "state": map[string]any{"running": map[string]any{"startedAt": "2026-12-03T00:00:00Z"}},
		}}},
	}
	switch r.URL.Path {
	case "/apis/authentication.k8s.io/v1/selfsubjectreviews", "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		identity := r.Header.Get("Authorization")
		isIdentityReview := strings.Contains(r.URL.Path, "authentication")
		if r.Method != http.MethodPost || (identity != "Bearer lab-managed-runtime" &&
			identity != "Bearer lab-readonly" && !(isIdentityReview && identity == "Bearer lab-readonly-secondary")) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		header := w.Header()
		header.Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if isIdentityReview {
			account := "runtime"
			if identity != "Bearer lab-managed-runtime" {
				account = "discovery"
			}
			fmt.Fprintf(w, `{"status":{"userInfo":{"username":"system:serviceaccount:diagnostics:%s"}}}`, account)
			return
		}
		var review struct {
			Spec struct {
				Attributes map[string]string `json:"resourceAttributes"`
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&review)
		allowed := review.Spec.Attributes["namespace"] == "orders" && review.Spec.Attributes["resource"] == "pods"
		fmt.Fprintf(w, `{"status":{"allowed":%t}}`, allowed)
		return
	case "/api/v1/namespaces":
		adminhttp.WriteJSON(w, map[string]any{"items": []any{map[string]any{"metadata": map[string]string{"name": "orders"}}, map[string]any{"metadata": map[string]string{"name": "kube-system"}}}})
		return
	case labPodPath + "/ephemeralcontainers":
		var patch struct {
			Spec struct {
				EphemeralContainers []kubernetes.JavaDebugContainer `json:"ephemeralContainers"`
			} `json:"spec"`
		}
		if r.Method != http.MethodPatch || r.Header.Get("Authorization") != "Bearer lab-managed-runtime" ||
			json.NewDecoder(r.Body).Decode(&patch) != nil || len(patch.Spec.EphemeralContainers) != 1 {
			http.Error(w, "injection refused", http.StatusBadRequest)
			return
		}
		debug := patch.Spec.EphemeralContainers[0]
		lab.debug, lab.debugImage, lab.exited = debug.Name, debug.Image, false
		pod["spec"].(map[string]any)["ephemeralContainers"] = []kubernetes.JavaDebugContainer{debug}
	case labPodPath:
		if lab.debug != "" {
			pod["spec"].(map[string]any)["ephemeralContainers"] = []map[string]string{{"name": lab.debug, "targetContainerName": "app"}}
			key := "running"
			if lab.exited {
				key = "terminated"
			}
			pod["status"].(map[string]any)["ephemeralContainerStatuses"] = []map[string]any{{"name": lab.debug, "state": map[string]any{key: map[string]any{}}}}
		}
	case "/api/v1/namespaces/orders/pods":
		adminhttp.WriteJSON(w, map[string]any{"items": []any{pod}})
		return
	case labPodPath + "/exec":
		if r.URL.Query().Get("container") != lab.debug || r.Header.Get("Authorization") != "Bearer lab-managed-runtime" || lab.exited {
			http.Error(w, "exec denied", http.StatusForbidden)
			return
		}
		lab.exec(w, r)
		return
	default:
		http.NotFound(w, r)
		return
	}
	adminhttp.WriteJSON(w, pod)
}

func (lab *javaRuntimeLab) exec(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()["command"]
	out := ""
	switch {
	case slices.Contains(args, "/opt/kube-aiops/discover-jvm.sh"):
		out = "123\tpid:[1]\tmnt:[2]\t43\n456\tpid:[1]\tmnt:[2]\t89\n"
	case len(args) == 8 && args[0] == "/bin/sh" && args[4] == "attach" && args[5] == "123":
		lab.agent = true
		lab.attachCount++
	case slices.Contains(args, "session") && lab.agent:
		out = "JAVA_PID 123\n"
	case slices.Contains(args, "jvm") && lab.agent:
		out = "JVM lab sample <script>window.badOutput = true</script>\nRUNTIME\n INPUT-ARGUMENTS   -Dsample=discard-this-value\n\n\x1b[1mTHREAD\x1b[0m\n COUNT   12\n PEAK-COUNT   20\n"
	case slices.Contains(args, "thread -n 12") && lab.agent:
		out = "thread console fixture"
	case slices.Contains(args, "memory") && lab.agent:
		out = "heap console fixture"
	case slices.Contains(args, "heapdump --live /tmp/lab-test.hprof") && lab.agent:
		out = "Heap dump file created"
	case len(args) == 9 && args[3] == "heap-file" && args[5] == "123" && args[6] == "43" && args[7] == "/tmp/lab-test.hprof" && lab.agent:
		switch args[4] {
		case "prepare":
		case "stat":
			out = fmt.Sprintf("%d %s\n", len(labHeapPayload), labHeapToken)
		case "read":
			if args[8] != labHeapToken {
				http.Error(w, "unexpected heap file token", http.StatusBadRequest)
				return
			}
			out = labHeapPayload
		default:
			http.Error(w, "unexpected heap action", http.StatusBadRequest)
			return
		}
	case slices.Contains(args, "listener"):
		out = "absent\n"
		if lab.agent {
			out = "present\n"
		}
	case slices.Contains(args, "stop") && lab.agent:
		lab.agent = false
		lab.stopCount++
	case slices.Contains(args, "exit") && !lab.agent:
		lab.exited = true
	default:
		http.Error(w, "unexpected lab command", http.StatusBadRequest)
		return
	}
	server := websocket.Server{Handler: websocket.Handler(func(conn *websocket.Conn) {
		if out != "" {
			_ = websocket.Message.Send(conn, append([]byte{1}, out...))
		}
		_ = websocket.Message.Send(conn, append([]byte{3}, `{"status":"Success"}`...))
	})}
	server.ServeHTTP(w, r)
}

// The lab serves the Holmes 0.48 API contract. The Portal uses its real MCP
// client and server to fulfill the tool call before resuming the investigation.
func javaHolmesLabPause(tool string) map[string]any {
	return map[string]any{
		"pending_frontend_tool_calls": []map[string]any{{"tool_call_id": "call-1", "tool_name": tool, "arguments": map[string]any{}}},
		"pending_approvals":           []any{},
		"conversation_history":        []map[string]string{{"role": "assistant"}},
	}
}

func javaHolmesLab(t *testing.T, store *identitystore.Store) (*atomic.Int32, *atomic.Int32) {
	t.Helper()
	var mode, chats atomic.Int32
	serve := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "portal-lab-key" {
			t.Error("shared Holmes credentials missing")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/model" {
			adminhttp.WriteJSON(w, map[string]string{"model_name": `["evidence-test"]`})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/info" && r.URL.Query().Get("detail") == "full" {
			if mode.Load() == 1 {
				fmt.Fprint(w, `{"toolsets_summary":{"enabled":2},"toolsets":[{"name":"helm/core","status":"enabled"},{"name":"kubernetes/core","enabled":true},{"name":"unused/tool","enabled":false}],"mcp_servers":[],"runbooks_count":0}`)
			} else {
				fmt.Fprint(w, `{"toolsets_summary":{"enabled":0},"toolsets":[],"mcp_servers":[],"runbooks_count":0}`)
			}
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/chat" {
			t.Errorf("unexpected Holmes request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		chats.Add(1)
		var body struct {
			Ask     string
			Model   string
			Stream  bool
			Tools   []struct{ Name, Mode string } `json:"frontend_tools"`
			Results []struct {
				ID     string `json:"tool_call_id"`
				Tool   string `json:"tool_name"`
				Result string
			} `json:"frontend_tool_results"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream || body.Model != "evidence-test" ||
			len(body.Tools) != 1 || body.Tools[0].Name != holmes.JavaEvidenceTool || body.Tools[0].Mode != "pause" {
			t.Errorf("unexpected investigation contract: %+v, %v", body, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if len(body.Results) == 0 {
			if body.Ask != "请先调用 read_java_session_evidence，按照返回的 JVM 快照生成中文调查结论。" {
				t.Errorf("unexpected initialization ask: %q", body.Ask)
			}
			tool := holmes.JavaEvidenceTool
			if mode.Load() == 2 {
				tool = "kubectl"
			}
			if mode.Load() == 4 {
				if _, err := store.ExecContext(r.Context(), "UPDATE java_runtime_evidence SET expires_at=0"); err != nil {
					t.Errorf("could not expire evidence while Holmes was paused: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
			}
			data, _ := json.Marshal(javaHolmesLabPause(tool))
			fmt.Fprintf(w, "event: approval_required\ndata: %s\n\n", data)
			return
		}
		var payload struct{ Items []javaruntime.Evidence }
		if body.Ask != "" || len(body.Results) != 1 || body.Results[0].ID != "call-1" || body.Results[0].Tool != holmes.JavaEvidenceTool ||
			json.Unmarshal([]byte(body.Results[0].Result), &payload) != nil || len(payload.Items) != 1 ||
			payload.Items[0].PID != 123 || payload.Items[0].Metrics["threads"] != 12 || strings.Contains(body.Results[0].Result, "discard-this-value") {
			t.Errorf("unexpected evidence passed to Holmes: %+v", body.Results)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ref := payload.Items[0].ID
		if mode.Load() == 3 {
			ref = strings.Repeat("f", 32)
		}
		analysis, _ := json.Marshal(javaEvidenceAssessment{State: "supported", Judgment: "当前观测到 12 个线程", References: []string{ref}, Gaps: "仅一次采样", Next: "复核线程趋势"})
		data, _ := json.Marshal(map[string]string{"analysis": string(analysis)})
		fmt.Fprintf(w, "event: ai_answer_end\ndata: %s\n\n", data)
	}))
	t.Cleanup(serve.Close)
	t.Setenv("HOLMES_PILOT_ENDPOINT", serve.URL)
	t.Setenv("HOLMES_PILOT_API_KEY", "portal-lab-key")
	t.Setenv("HOLMES_BINDINGS_FILE", "")
	return &mode, &chats
}

func TestJavaRuntimeSessionPortal(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	lab := &javaRuntimeLab{}
	kubeAPI := httptest.NewTLSServer(lab)
	t.Cleanup(kubeAPI.Close)
	ca := writeJavaSessionFixture(t, "kube-ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kubeAPI.Certificate().Raw}))

	store, err := identitystore.Open(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	holmesMode, holmesChats := javaHolmesLab(t, store)
	backend := kubernetes.NewClient(kubernetes.Config{APIURL: kubeAPI.URL, CAFile: ca, Token: "lab-readonly"})
	registry := &httpapi.ClusterBackends{Backend: directoryBackend{
		spec: managedCluster{ID: "local", Mode: "local"}, Backend: backend, remote: backend,
		cluster: kubernetes.Cluster{ID: "local", Name: "Java lab", Environment: "production", Business: "orders", Status: "ready"},
	}}
	managed, err := newOnboarding(store, registry)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"JAVA_RUNTIME_CLUSTER_ID", "JAVA_RUNTIME_NAMESPACES", "JAVA_RUNTIME_API_URL",
		"JAVA_RUNTIME_CA_FILE", "JAVA_RUNTIME_TOKEN_FILE", "JAVA_RUNTIME_DEBUG_IMAGE"} {
		t.Setenv(key, "")
	}
	deploymentImage := "registry.test/arthas@sha256:" + strings.Repeat("a", 64)
	nextImage := "registry.test/arthas@sha256:" + strings.Repeat("b", 64)
	t.Setenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE", "")
	t.Setenv("JAVA_RUNTIME_LAB_SKIP_APPROVAL", "")
	t.Setenv("AUTH_BOOTSTRAP_ADMIN", "true")
	t.Setenv("DIAGNOSTIC_ALERTMANAGER_ENDPOINTS", "https://alerts.example.test")
	const metricsToken = "java-runtime-test-metrics-token-only"
	t.Setenv("JAVA_RUNTIME_METRICS_TOKEN", metricsToken)
	t.Setenv("AUTH_LDAP_CA_FILE", "")
	writeIdentityTestFile(t, "AUTH_LDAP_ENCRYPTION_KEY_FILE", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")

	var handler http.Handler
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	origin := "https://" + server.Listener.Addr().String()
	t.Setenv("AUTH_ORIGIN", origin)
	bundle := defaultProductionBundle(testLogger())
	wrap, err := configureIdentityHandler(ctx, &bundle, store, managed)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case <-managed.javaRuntimeDone:
		case <-time.After(30 * time.Second):
			t.Error("runtime worker did not shut down")
		}
	})
	api, err := buildHandler(testLogger(), registry, time.Second, security.ModeProduction, bundle)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	wrapped := wrap(api)
	mux.Handle("/api/", wrapped)
	mux.Handle("/internal/", wrapped)
	webRoot := filepath.Join("..", "..", "..", "web")
	mux.Handle("/", http.FileServer(http.Dir(filepath.Join(webRoot, "dist"))))
	managed.apiDocsEnabled = true
	handler, err = apidocs.Wrap(mux, true, docsAccess(bundle))
	if err != nil {
		t.Fatal(err)
	}
	server.StartTLS()

	jar, _ := cookiejar.New(nil)
	client := server.Client()
	client.Jar, client.Timeout = jar, 40*time.Second
	request := func(method, path, data, requestOrigin string, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", requestOrigin)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		payload, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status %d want %d (%s), error %v", method, path, res.StatusCode, want, payload, err)
		}
		return payload
	}

	request(http.MethodGet, javaSessionsPath, "", origin, http.StatusUnauthorized)
	request(http.MethodGet, "/apidox/openapi.json", "", origin, 401)
	const password = "java-runtime-lab-admin-only"
	request(http.MethodPost, "/api/v1/auth/login", `{"provider":"local","username":"admin","password":"admin123"}`, origin, http.StatusNoContent)
	request(http.MethodGet, javaSessionsPath, "", origin, http.StatusForbidden)
	request(http.MethodGet, "/apidox", "", origin, 403)
	request(http.MethodPost, "/api/v1/admin/password", `{"current":"admin123","password":"`+password+`"}`, origin, http.StatusNoContent)
	request(http.MethodPost, "/api/v1/auth/login", `{"provider":"local","username":"admin","password":"`+password+`"}`, origin, http.StatusNoContent)

	request(http.MethodGet, "/apidox", "", origin, 200)
	request(http.MethodGet, "/apidox/openapi.yaml", "", origin, 200)
	request(http.MethodPost, "/api/v1/auth/logout", "", origin, 204)
	request(http.MethodGet, "/apidox/catalog.json", "", origin, 401)
	request(http.MethodPost, "/api/v1/auth/login", `{"provider":"local","username":"admin","password":"`+password+`"}`, origin, http.StatusNoContent)
	target := javaruntime.Target{Cluster: "local", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abcd1234abcd"}
	seedJavaAlertLab(t, store, target)
	if _, err := store.ExecContext(ctx, "INSERT INTO namespace_business(cluster,namespace,business) VALUES ('local','billing','orders')"); err != nil {
		t.Fatal(err)
	}

	const executor = "/api/v1/diagnostics/java/executor?cluster=local&namespace=orders"
	const policyPath = "/api/v1/diagnostics/java/runtime-policy?cluster=local&namespace=orders"
	unconfigured := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(unconfigured, []byte(`"executionReason":"EXECUTION_NOT_CONFIGURED"`)) {
		t.Fatalf("unconfigured scope reported an incorrect blocker: %s", unconfigured)
	}
	request(http.MethodGet, "/api/v1/diagnostics/java/executor?cluster=local&namespace=unassigned", "", origin, http.StatusForbidden)
	// An inherited identity has no stored custom token, even on first save.
	request(http.MethodPost, executor, `{"revision":0,"action":"test","mode":"inherit"}`, origin, http.StatusOK)
	entry, err := managed.javaExecutorConfig(ctx, "local", "orders")
	if err != nil || entry.Revision != 0 || entry.Enabled {
		t.Fatalf("executor probe persisted configuration: revision=%d enabled=%t err=%v", entry.Revision, entry.Enabled, err)
	}
	request(http.MethodPost, executor, `{"revision":0,"action":"enable","mode":"inherit"}`, origin, http.StatusOK)
	entry, err = managed.javaExecutorConfig(ctx, "local", "orders")
	if err != nil || entry.Revision != 1 || !entry.Enabled || entry.Mode != "inherit" ||
		entry.credential != "" || managed.javaExecutorState("local", entry) != "verified" {
		t.Fatalf("first inherited executor save did not persist a verified revision: revision=%d enabled=%t mode=%s err=%v",
			entry.Revision, entry.Enabled, entry.Mode, err)
	}
	request(http.MethodPost, executor, `{"revision":1,"action":"enable","token":"lab-readonly"}`, origin, http.StatusConflict)
	request(http.MethodPost, executor, `{"revision":1,"action":"enable","token":"lab-readonly-secondary"}`, origin, http.StatusConflict)
	request(http.MethodPost, executor, `{"revision":1,"action":"test","token":"lab-managed-runtime"}`, origin, http.StatusOK)
	request(http.MethodPost, executor, `{"revision":1,"action":"enable","token":"lab-managed-runtime"}`, origin, http.StatusOK)
	conflict := request(http.MethodPost, executor, `{"revision":0,"action":"disable"}`, origin, http.StatusConflict)
	if !bytes.Contains(conflict, []byte(`"code":"EXECUTOR_REVISION_CONFLICT"`)) {
		t.Fatalf("executor revision conflict omitted the actionable code: %s", conflict)
	}
	config := request(http.MethodGet, executor, "", origin, http.StatusOK)
	if !bytes.Contains(config, []byte(`"state":"verified"`)) || !bytes.Contains(config, []byte(`"action":"enable"`)) ||
		bytes.Contains(config, []byte("lab-managed-runtime")) || bytes.Contains(config, []byte("credential")) {
		t.Fatalf("incorrect executor status, history or secret exposure: %s", config)
	}
	request(http.MethodPost, executor, `{"revision":2,"action":"disable"}`, origin, http.StatusOK)
	request(http.MethodPost, executor, `{"revision":3,"action":"test"}`, origin, http.StatusOK)
	denial := request(http.MethodPost, "/api/v1/diagnostics/java/executor?cluster=local&namespace=billing", `{"revision":0,"action":"enable","mode":"inherit"}`, origin, http.StatusConflict)
	if !bytes.Contains(denial, []byte(`"code":"EXECUTOR_RBAC_DENIED"`)) || !bytes.Contains(denial, []byte("get pods")) {
		t.Fatalf("executor denial omitted the specific permission: %s", denial)
	}
	request(http.MethodPost, executor, `{"revision":3,"action":"test","mode":"inherit","token":"lab-readonly"}`, origin, http.StatusBadRequest)
	request(http.MethodPost, executor, `{"revision":3,"action":"enable","mode":"inherit"}`, origin, http.StatusOK)
	entry, err = managed.javaExecutorConfig(ctx, "local", "orders")
	if err != nil || entry.Mode != "inherit" || entry.Subject != "system:serviceaccount:diagnostics:discovery" || entry.credential != "" {
		t.Fatalf("inherited executor did not store a credential-free connection reference: mode=%s subject=%s err=%v", entry.Mode, entry.Subject, err)
	}
	policyState := request(http.MethodGet, "/api/v1/diagnostics/java/runtime-policy?cluster=local&namespace=orders", "", origin, http.StatusOK)
	if !bytes.Contains(policyState, []byte(`"action":"executor:enable"`)) || !bytes.Contains(policyState, []byte(`"mode":"inherit"`)) {
		t.Fatalf("policy summary omitted current identity or scoped change: %s", policyState)
	}

	request(http.MethodPost, executor, `{"revision":4,"action":"enable","mode":"custom","token":"lab-managed-runtime"}`, origin, http.StatusOK)
	const imageCatalog = "/api/v1/diagnostics/java/runtime-images"
	missingImage := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(missingImage, []byte(`"executionReason":"EXECUTION_IMAGE_UNAVAILABLE"`)) {
		t.Fatalf("an absent image should report the generic image blocker: %s", missingImage)
	}
	legacyImage := "registry.test/arthas@sha256:" + strings.Repeat("c", 64)
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"register","image":%q,"arthasVersion":"4.3.4","jdk":"21","architectures":["amd64"]}`, legacyImage), origin, http.StatusNoContent)
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"publish","version":0,"image":%q,"note":"旧版镜像"}`, legacyImage), origin, http.StatusNoContent)
	var oldImages struct {
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(request(http.MethodGet, imageCatalog, "", origin, http.StatusOK), &oldImages); err != nil {
		t.Fatal(err)
	}
	publishedImage := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(publishedImage, []byte(`"executionReason":"AVAILABLE"`)) {
		t.Fatalf("published legacy catalog entry should be available: %s", publishedImage)
	}
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"register","image":%q,"arthasVersion":"4.3.4","jdk":"21","authenticated":true,"architectures":["amd64"]}`, deploymentImage), origin, http.StatusNoContent)
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"publish","version":%d,"image":%q,"note":"初始镜像"}`, oldImages.Version, deploymentImage), origin, http.StatusNoContent)
	ready := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(ready, []byte(`"executionReason":"AVAILABLE"`)) {
		t.Fatalf("saved console configuration did not enable execution: %s", ready)
	}

	var imageVersions struct {
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(request(http.MethodGet, imageCatalog, "", origin, http.StatusOK), &imageVersions); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"rollback","version":%d,"target":%d,"note":"恢复旧版镜像"}`, imageVersions.Version, oldImages.Version), origin, http.StatusNoContent)
	rolledBack := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(rolledBack, []byte(`"executionReason":"AVAILABLE"`)) {
		t.Fatalf("rollback must make the previous release available: %s", rolledBack)
	}
	if err := json.Unmarshal(request(http.MethodGet, imageCatalog, "", origin, http.StatusOK), &imageVersions); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"publish","version":%d,"image":%q,"note":"恢复鉴权镜像"}`, imageVersions.Version, deploymentImage), origin, http.StatusNoContent)

	const bindingPath = "/api/v1/admin/ai-services?action="
	holmesMode.Store(1)
	models := request(http.MethodPost, bindingPath+"discover-binding", `{"source":"java-runtime"}`, origin, http.StatusOK)
	if !bytes.Contains(models, []byte(`"evidence-test"`)) {
		t.Fatalf("model discovery blocked by unrelated tools: %s", models)
	}
	const billingBinding = `{"source":"java-runtime","sourceId":"local","clusterId":"local","namespace":"billing","model":"evidence-test"}`
	blockedBinding := request(http.MethodPost, bindingPath+"bind", billingBinding, origin, http.StatusConflict)
	if !bytes.Contains(blockedBinding, []byte("工具集启用数 2")) || !bytes.Contains(blockedBinding, []byte("helm/core、kubernetes/core")) || bytes.Contains(blockedBinding, []byte("unused/tool")) {
		t.Fatalf("binding failure omitted isolation details: %s", blockedBinding)
	}
	holmesMode.Store(0)
	request(http.MethodPost, bindingPath+"bind", `{"source":"java-runtime","sourceId":"local","clusterId":"local","model":"evidence-test"}`, origin, http.StatusBadRequest)
	request(http.MethodPost, bindingPath+"bind", billingBinding, origin, http.StatusOK)
	billingPolicy := request(http.MethodGet, "/api/v1/diagnostics/java/runtime-policy?cluster=local&namespace=billing", "", origin, http.StatusOK)
	if !bytes.Contains(billingPolicy, []byte(`"action":"保存 Java 证据调查绑定"`)) ||
		bytes.Contains(billingPolicy, []byte(`"action":"executor:enable"`)) {
		t.Fatalf("policy changes crossed namespace boundaries: %s", billingPolicy)
	}
	holmesMode.Store(1)
	request(http.MethodPost, bindingPath+"update-binding", `{"source":"java-runtime","sourceId":"local","clusterId":"local","namespace":"billing","model":"evidence-test","version":1}`, origin, http.StatusConflict)
	holmesMode.Store(0)

	discovered := request(http.MethodGet, "/api/v1/diagnostics/java/instances?cluster=local&namespace=orders", "", origin, http.StatusOK)
	if !bytes.Contains(discovered, []byte(`"sessionCreate":true`)) {
		t.Fatalf("discovery did not enable authorized session creation: %s", discovered)
	}
	const suggestionPath = "/api/v1/diagnostics/java/alerts/lab-alertmanager/jvm-alert/suggestion"
	confirm := func(target javaruntime.Target, confirmed bool) string {
		encoded, _ := json.Marshal(map[string]any{"target": target, "confirmed": confirmed})
		return string(encoded)
	}
	loaded := request(http.MethodGet, suggestionPath, "", origin, http.StatusOK)
	if !bytes.Contains(loaded, []byte(`"canCreate":true`)) || !bytes.Contains(loaded, []byte(target.ContainerID)) {
		t.Fatalf("unexpected suggestion: %s", loaded)
	}
	listed := request(http.MethodGet, "/api/v1/diagnostics/observability/alerts", "", origin, http.StatusOK)
	if !bytes.Contains(listed, []byte(`"javaSuggestion":true`)) || bytes.Contains(listed, []byte(target.ContainerID)) {
		t.Fatalf("alert list must advertise the suggestion without exposing the runtime identity: %s", listed)
	}
	request(http.MethodPost, suggestionPath, confirm(target, false), origin, http.StatusBadRequest)
	request(http.MethodPost, suggestionPath, confirm(target, true), "http://wrong.example", http.StatusForbidden)
	replaced := target
	replaced.ContainerID = "containerd://replaced"
	request(http.MethodPost, suggestionPath, confirm(replaced, true), origin, http.StatusConflict)
	if _, err := store.ExecContext(ctx, "UPDATE diagnostic_observability SET failed=1 WHERE id='lab-alertmanager'"); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, suggestionPath, confirm(target, true), origin, http.StatusConflict)
	if _, err := store.ExecContext(ctx, "UPDATE diagnostic_observability SET failed=0 WHERE id='lab-alertmanager'"); err != nil {
		t.Fatal(err)
	}
	lab.mu.Lock()
	if lab.debug != "" || lab.attachCount != 0 {
		t.Error("suggestion lookup or rejected confirmations changed the Pod")
	}
	lab.mu.Unlock()
	request(http.MethodGet, javaMetricsPath, "", origin, http.StatusUnauthorized)

	createJSON, _ := json.Marshal(map[string]any{"target": target})
	request(http.MethodPost, javaSessionsPath, string(createJSON), "http://wrong.example", http.StatusForbidden)
	readState := func(path string) javaSessionView {
		payload := request(http.MethodGet, path, "", origin, http.StatusOK)
		var s javaSessionView
		if err := json.Unmarshal(payload, &s); err != nil || s.ID == "" || bytes.Contains(payload, []byte("telnetPort")) {
			t.Fatalf("unexpected session projection: %s", payload)
		}
		return s
	}
	waitForState := func(path string, want javaruntime.State) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if readState(path).State == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("session did not reach %s, last state %+v", want, readState(path))
	}

	const ttlPath = "/api/v1/diagnostics/java/session-ttl"
	request(http.MethodPost, ttlPath, `{"rule":{"level":"global","minutes":18,"revision":0}}`, origin, http.StatusOK)
	request(http.MethodPost, ttlPath, `{"rule":{"level":"application","cluster":"local","namespace":"orders","application":"orders-api","minutes":23,"revision":0}}`, origin, http.StatusOK)
	request(http.MethodPost, ttlPath, `{"rule":{"level":"application","cluster":"unknown","namespace":"orders","application":"orders-api","minutes":23,"revision":0}}`, origin, http.StatusBadRequest)
	preview := request(http.MethodGet, ttlPath+"/preview?cluster=local&namespace=orders&application=orders-api", "", origin, http.StatusOK)
	if !bytes.Contains(preview, []byte(`"minutes":23`)) {
		t.Fatalf("TTL preview missed app: %s", preview)
	}
	created := request(http.MethodPost, suggestionPath, confirm(target, true), origin, http.StatusAccepted)
	var s javaSessionView
	if err := json.Unmarshal(created, &s); err != nil || s.State != javaruntime.StateRequested {
		t.Fatalf("unexpected creation response: %s", created)
	}
	if s.TTLPolicy == nil || s.TTLPolicy.Level != "application" || s.ExpiresAt.Sub(s.CreatedAt) != 23*time.Minute {
		t.Fatalf("alert admission must pin verified app TTL: %+v", s)
	}
	request(http.MethodPost, ttlPath, fmt.Sprintf(`{"rule":{"level":"application","cluster":"local","namespace":"orders","application":"orders-api","minutes":27,"revision":%d}}`, s.TTLPolicy.Revision), origin, http.StatusOK)
	if persisted := readState(javaSessionsPath + "/" + s.ID); persisted.TTLPolicy == nil || persisted.TTLPolicy.Minutes != 23 || !persisted.ExpiresAt.Equal(s.ExpiresAt) {
		t.Fatalf("changing TTL must not modify existing session: %+v", persisted)
	}
	var auditTarget string
	if err := store.QueryRowContext(ctx, "SELECT target FROM operation_audit WHERE action=?",
		"从 Alertmanager 确认创建 Java 运行时会话").Scan(&auditTarget); err != nil || !strings.Contains(auditTarget, "lab-alertmanager/jvm-alert · "+s.ID) {
		t.Fatalf("missing confirmation audit link: %q, %v", auditTarget, err)
	}
	path := javaSessionsPath + "/" + s.ID
	request(http.MethodPost, javaSessionsPath, string(createJSON), origin, http.StatusConflict)
	waitForState(path, javaruntime.StateDiscoveringPID)
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := request(http.MethodGet, path+"/status", "", origin, http.StatusOK)
		if bytes.Contains(status, []byte(`"pid":456`)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("discovery did not return identities: %s", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	request(http.MethodPost, path+"/select", `{"pid":999}`, origin, http.StatusConflict)
	request(http.MethodPost, path+"/select", `{"pid":123}`, origin, http.StatusNoContent)
	waitForState(path, javaruntime.StateActive)
	const imageAPI = imageCatalog + "?cluster=local&namespace=orders"
	request(http.MethodPost, imageAPI, `{"action":"publish","version":0,"image":"registry.test/arthas:latest","note":"升级"}`, origin, http.StatusUnprocessableEntity)
	request(http.MethodPost, imageAPI, fmt.Sprintf(`{"action":"publish","version":0,"image":%q,"note":"升级"}`, nextImage), origin, http.StatusUnprocessableEntity)
	request(http.MethodPost, imageCatalog, fmt.Sprintf(`{"action":"register","image":%q,"arthasVersion":"4.3.4","jdk":"21","authenticated":true,"architectures":["amd64"]}`, nextImage), origin, http.StatusNoContent)
	publish := fmt.Sprintf(`{"action":"publish","version":0,"image":%q,"note":"升级"}`, nextImage)
	request(http.MethodPost, imageAPI, publish, origin, http.StatusNoContent)
	request(http.MethodPost, imageAPI, publish, origin, http.StatusConflict)
	var images struct {
		History []javaImageRow `json:"history"`
	}
	if err := json.Unmarshal(request(http.MethodGet, imageAPI, "", origin, http.StatusOK), &images); err != nil || len(images.History) != 1 ||
		images.History[0].Note != "升级" || images.History[0].Author != "local:admin" {
		t.Fatalf("invalid published image change: %+v (%v)", images, err)
	}
	revision := images.History[0].ID
	if pinned := readState(path).DebugImage; pinned == nil || pinned.Image != deploymentImage {
		t.Fatalf("running session lost its image after publication: %+v", pinned)
	}

	request(http.MethodPost, path+"/commands", `{"template":"ognl"}`, origin, http.StatusBadRequest)
	output := request(http.MethodPost, path+"/commands", `{"template":"jvm.info"}`, origin, http.StatusOK)
	if !bytes.Contains(output, []byte("JVM lab sample")) {
		t.Fatalf("Arthas command output missing: %s", output)
	}
	var commandResult javaruntime.CommandResult
	if err := json.Unmarshal(output, &commandResult); err != nil || commandResult.EvidenceStatus != "saved" || commandResult.EvidenceID == "" {
		t.Fatalf("expected persisted evidence: %s", output)
	}
	request(http.MethodPost, path+"/commands", `{"template":"jvm.info"}`, origin, http.StatusOK)
	const heapPathAPI = "/api/v1/diagnostics/java/heap-path?cluster=local&namespace=orders"
	defaultHeap := request(http.MethodGet, heapPathAPI, "", origin, http.StatusOK)
	if !bytes.Contains(defaultHeap, []byte(`"path":"/tmp/dump.hprof"`)) || !bytes.Contains(defaultHeap, []byte(`"canEdit":true`)) {
		t.Fatalf("incorrect default heap path: %s", defaultHeap)
	}
	request(http.MethodPost, heapPathAPI, `{"path":"/tmp/new-default.hprof","revision":0}`, origin, http.StatusOK)
	request(http.MethodPost, heapPathAPI, `{"path":"/tmp/conflict.hprof","revision":0}`, origin, http.StatusConflict)
	heaps := path + "/heap-snapshots"
	request(http.MethodPost, heaps, `{"path":"/tmp/../x.hprof","live":true,"confirmed":true}`, origin, http.StatusBadRequest)
	request(http.MethodPost, heaps, `{"path":"/tmp/lab-test.hprof","live":true}`, origin, http.StatusBadRequest)
	var heap javaruntime.HeapSnapshot
	if err := json.Unmarshal(request(http.MethodPost, heaps, `{"path":"/tmp/lab-test.hprof","live":true,"confirmed":true}`, origin, http.StatusAccepted), &heap); err != nil || heap.ID == "" {
		t.Fatalf("invalid heap response: %+v, %v", heap, err)
	}
	for until := time.Now().Add(5 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		snapshots := request(http.MethodGet, heaps, "", origin, http.StatusOK)
		if bytes.Contains(snapshots, []byte(`"state":"ready"`)) {
			if bytes.Contains(snapshots, []byte(labHeapToken)) || !bytes.Contains(snapshots, []byte("/tmp/new-default.hprof")) {
				t.Fatalf("unexpected heap list: %s", snapshots)
			}
			break
		}
		if time.Now().After(until) || bytes.Contains(snapshots, []byte(`"state":"failed"`)) {
			t.Fatalf("heap did not become ready: %s", snapshots)
		}
	}
	download := heaps + "/" + heap.ID + "/download"
	if payload := request(http.MethodGet, download, "", origin, http.StatusOK); string(payload) != labHeapPayload {
		t.Fatalf("incorrect heap bytes: %q", payload)
	}
	if output := request(http.MethodPost, path+"/console", `{"command":"memory"}`, origin, http.StatusOK); !bytes.Contains(output, []byte("heap console fixture")) {
		t.Fatalf("incorrect console output: %s", output)
	}
	consolePolicy := path + "/console-policy"
	if resp := request(http.MethodGet, heaps, "", origin, 200); !bytes.Contains(resp, []byte(`"blacklist":[]`)) || !bytes.Contains(resp, []byte(`"canEditConsolePolicy":true`)) {
		t.Fatalf("default console policy: %s", resp)
	}
	request(http.MethodPost, path+"/console", `{"command":"thread -n 12"}`, origin, 200)
	request(http.MethodPost, path+"/console", `{"command":"thread -n 12; stop"}`, origin, 400)
	request(http.MethodPost, consolePolicy, `{"reason":"test","blacklist":[],"whitelist":["ALL"],"revision":0}`, origin, 400)
	request(http.MethodPost, consolePolicy, `{"reason":"test","blacklist":["ALL"],"whitelist":[],"revision":0}`, origin, 200)
	request(http.MethodPost, consolePolicy, `{"reason":"test","blacklist":[],"whitelist":[],"revision":0}`, origin, 409)
	if resp := request(http.MethodPost, path+"/console", `{"command":"memory"}`, origin, 403); !bytes.Contains(resp, []byte("CONSOLE_COMMAND_DENIED")) {
		t.Fatalf("denial: %s", resp)
	}
	request(http.MethodPost, consolePolicy, `{"reason":"test","blacklist":["ALL","THREAD"],"whitelist":["thread"],"revision":1}`, origin, 200)
	if resp := request(http.MethodPost, path+"/console", `{"command":"thread -n 12"}`, origin, 200); !bytes.Contains(resp, []byte("thread console fixture")) || !bytes.Contains(resp, []byte("whitelist")) {
		t.Fatalf("whitelist: %s", resp)
	}
	request(http.MethodPost, path+"/console", `{"command":"heapdump /tmp/disallowed.hprof"}`, origin, 403)
	request(http.MethodPost, consolePolicy, `{"revision":2,"sourceRevision":0,"reason":" "}`, origin, 400)
	request(http.MethodPost, consolePolicy, `{"revision":2,"sourceRevision":0,"reason":"恢复默认"}`, origin, 200)
	if resp := request(http.MethodGet, consolePolicy+"?search=恢复默认", "", origin, 200); !bytes.Contains(resp, []byte(`"actor":"local:admin"`)) || !bytes.Contains(resp, []byte(`"sourceRevision":0`)) || !bytes.Contains(resp, []byte(`"revision":3`)) {
		t.Fatalf("version list: %s", resp)
	}
	request(http.MethodPost, path+"/console", `{"command":"memory"}`, origin, 200)
	persisted, err := store.GetJavaRuntimeSession(ctx, s.ID, "local:admin")
	if err != nil || !persisted.Authenticated || persisted.Executor == nil || persisted.Executor.Revision != 5 || persisted.Executor.Subject != "system:serviceaccount:diagnostics:runtime" {
		t.Fatalf("expected pinned console executor: %v, %v", persisted.Executor, err)
	}
	request(http.MethodPost, executor, `{"revision":5,"action":"disable"}`, origin, http.StatusOK)
	if managed.javaRuntime.ResolveRecovery(ctx, persisted) == nil {
		t.Fatal("disabled executor must still allow recovery on the original connection")
	}
	wrongEndpoint := *persisted.Executor
	wrongEndpoint.Endpoint = "different-endpoint-fingerprint"
	persisted.Executor = &wrongEndpoint
	if managed.javaRuntime.ResolveRecovery(ctx, persisted) != nil {
		t.Fatal("recovery unexpectedly accepted a different endpoint")
	}
	blockedScope := request(http.MethodGet, policyPath, "", origin, http.StatusOK)
	if !bytes.Contains(blockedScope, []byte(`"executionReason":"EXECUTION_NOT_CONFIGURED"`)) {
		t.Fatalf("disabled executor must block new sessions: %s", blockedScope)
	}
	status := request(http.MethodGet, path+"/status", "", origin, http.StatusOK)
	if !bytes.Contains(status, []byte(`"canEnd":true`)) || bytes.Contains(status, []byte(`"executorBinding"`)) {
		t.Fatalf("active session must remain stoppable without exposing its binding: %s", status)
	}
	request(http.MethodPost, path+"/stop", "", origin, http.StatusAccepted)
	waitForState(path, javaruntime.StateStopped)
	request(http.MethodGet, download, "", origin, http.StatusConflict)
	request(http.MethodPost, executor, `{"revision":6,"action":"enable","mode":"custom"}`, origin, http.StatusOK)
	evidence := request(http.MethodGet, path+"/evidence", "", origin, http.StatusOK)
	var evidenceList struct {
		Items []javaruntime.Evidence `json:"items"`
	}
	if err := json.Unmarshal(evidence, &evidenceList); err != nil || len(evidenceList.Items) != 2 {
		t.Fatalf("unexpected evidence response: %s", evidence)
	}
	snapshot := evidenceList.Items[0]
	if snapshot.ID != commandResult.EvidenceID {
		snapshot = evidenceList.Items[1]
	}
	if snapshot.ID != commandResult.EvidenceID || snapshot.SessionID != s.ID || snapshot.Source != target ||
		snapshot.PID != 123 || snapshot.Metrics["threads"] != 12 || snapshot.Metrics["peakThreads"] != 20 ||
		len(snapshot.Digest) != 64 || bytes.Contains(evidence, []byte("discard-this-value")) {
		t.Fatalf("unexpected persisted snapshot: %s", evidence)
	}
	metricsReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+javaMetricsPath, nil)
	metricsReq.Header.Set("Authorization", "Bearer "+metricsToken)
	metricsRes, err := client.Do(metricsReq)
	if err != nil {
		t.Fatal(err)
	}
	metricsBody, readErr := io.ReadAll(metricsRes.Body)
	metricsRes.Body.Close()
	if readErr != nil || metricsRes.StatusCode != http.StatusOK ||
		!bytes.Contains(metricsBody, []byte(`kube_aiops_java_runtime_session_records{state="STOPPED"} 1`)) ||
		!bytes.Contains(metricsBody, []byte("kube_aiops_java_runtime_retained_evidence 2")) ||
		bytes.Contains(metricsBody, []byte(target.ContainerID)) {
		t.Fatalf("unexpected scrape (%d): %s", metricsRes.StatusCode, metricsBody)
	}

	investigationBody := `{"evidenceIds":["` + snapshot.ID + `"]}`
	request(http.MethodPost, path+"/investigate", investigationBody, "http://wrong.example", http.StatusForbidden)
	request(http.MethodPost, path+"/investigate", `{"evidenceIds":["`+snapshot.ID+`","`+snapshot.ID+`"]}`, origin, http.StatusBadRequest)
	request(http.MethodPost, path+"/investigate", `{"evidenceIds":["`+strings.Repeat("f", 32)+`"]}`, origin, http.StatusConflict)
	if holmesChats.Load() != 0 {
		t.Fatal("rejected requests reached Holmes")
	}
	missingBinding := request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusServiceUnavailable)
	if !bytes.Contains(missingBinding, []byte("HOLMES_SCOPE_UNCONFIGURED")) || holmesChats.Load() != 0 {
		t.Fatalf("binding for another namespace was used: %s", missingBinding)
	}
	request(http.MethodPost, bindingPath+"bind", `{"source":"java-runtime","sourceId":"local","clusterId":"local","namespace":"orders","model":"evidence-test"}`, origin, http.StatusOK)

	holmesMode.Store(1)
	blocked := request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusServiceUnavailable)
	if !bytes.Contains(blocked, []byte("HOLMES_JAVA_SERVICE_UNSAFE_CONFIGURATION")) || holmesChats.Load() != 0 {
		t.Fatalf("unsafe service was not blocked: %s", blocked)
	}
	holmesMode.Store(2)
	request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusServiceUnavailable)
	if holmesChats.Load() != 1 {
		t.Fatal("unlisted tool was allowed to resume")
	}
	holmesMode.Store(3)
	request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusBadGateway)
	holmesMode.Store(0)
	result := request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusOK)
	if !bytes.Contains(result, []byte(snapshot.ID)) || !bytes.Contains(result, []byte("当前观测到 12 个线程")) {
		t.Fatalf("unexpected investigation result: %s", result)
	}

	before := holmesChats.Load()
	holmesMode.Store(4)
	expired := request(http.MethodPost, path+"/investigate", investigationBody, origin, http.StatusConflict)
	holmesMode.Store(0)
	if !bytes.Contains(expired, []byte("EVIDENCE_UNAVAILABLE")) || holmesChats.Load() != before+1 {
		t.Fatalf("expired evidence was sent after the tool pause: %s", expired)
	}

	request(http.MethodPost, path+"/stop", "", origin, http.StatusAccepted)
	created = request(http.MethodPost, javaSessionsPath, string(createJSON), origin, http.StatusAccepted)
	if err := json.Unmarshal(created, &s); err != nil {
		t.Fatal(err)
	}
	path = javaSessionsPath + "/" + s.ID
	waitForState(path, javaruntime.StateDiscoveringPID)
	if pinned := readState(path).DebugImage; pinned == nil || pinned.Image != nextImage || pinned.Revision != revision {
		t.Fatalf("new session did not pin the published image: %+v", pinned)
	}
	lab.mu.Lock()
	injectedImage := lab.debugImage
	lab.mu.Unlock()
	if injectedImage != nextImage {
		t.Fatalf("Kubernetes received %s, want published image %s", injectedImage, nextImage)
	}

	request(http.MethodPost, path+"/cancel", "", origin, http.StatusAccepted)
	waitForState(path, javaruntime.StateCanceled)
	history := request(http.MethodGet, javaSessionsPath, "", origin, http.StatusOK)
	if !bytes.Contains(history, []byte("STOPPED")) || !bytes.Contains(history, []byte("CANCELED")) {
		t.Fatalf("terminal sessions missing from history: %s", history)
	}
	created = request(http.MethodPost, suggestionPath, confirm(target, true), origin, http.StatusAccepted)
	if err := json.Unmarshal(created, &s); err != nil {
		t.Fatal(err)
	}
	path = javaSessionsPath + "/" + s.ID
	deadline = time.Now().Add(5 * time.Second)
	for {
		status := request(http.MethodGet, path+"/status", "", origin, http.StatusOK)
		if bytes.Contains(status, []byte(`"pid":123`)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alert session never discovered a JVM: %s", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := store.ExecContext(ctx, "UPDATE diagnostic_observability SET failed=1 WHERE id='lab-alertmanager'"); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, path+"/select", `{"pid":123}`, origin, http.StatusNoContent)
	waitForState(path, javaruntime.StateFailed)
	if _, err := store.ExecContext(ctx, "UPDATE diagnostic_observability SET failed=0 WHERE id='lab-alertmanager'"); err != nil {
		t.Fatal(err)
	}

	// Verify a replaced target cannot reach injection or attach.
	stale := target
	stale.PodUID = "replaced-pod"
	staleBody, _ := json.Marshal(map[string]any{"target": stale})
	staleResult := request(http.MethodPost, javaSessionsPath, string(staleBody), origin, http.StatusConflict)
	if !bytes.Contains(staleResult, []byte("JAVA_TARGET_CHANGED")) {
		t.Fatalf("stale target was not rejected at policy admission: %s", staleResult)
	}

	other := target
	other.PodUID = "actor-isolation-fixture"
	otherSession, err := javaruntime.NewManager(store).Create(ctx, other, "local:another-user", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, javaSessionsPath+"/"+otherSession.ID, "", origin, http.StatusNotFound)
	request(http.MethodGet, javaSessionsPath+"/"+otherSession.ID+"/console-policy", "", origin, http.StatusNotFound)
	request(http.MethodPost, javaSessionsPath+"/"+otherSession.ID+"/console-policy", `{"blacklist":[],"whitelist":[],"revision":0}`, origin, http.StatusNotFound)
	request(http.MethodGet, javaSessionsPath+"/"+otherSession.ID+"/evidence", "", origin, http.StatusNotFound)
	request(http.MethodPost, javaSessionsPath+"/"+otherSession.ID+"/investigate", investigationBody, origin, http.StatusNotFound)
	request(http.MethodPost, javaSessionsPath+"/"+otherSession.ID+"/cancel", "", origin, http.StatusNotFound)
	lab.mu.Lock()
	if lab.attachCount != 1 || lab.stopCount != 1 || !lab.exited {
		t.Errorf("unexpected runtime effects: attaches=%d stops=%d exited=%t", lab.attachCount, lab.stopCount, lab.exited)
	}
	lab.mu.Unlock()

	if chrome := os.Getenv("JAVA_RUNTIME_BROWSER_BIN"); chrome != "" {
		cmd := exec.CommandContext(ctx, "node", filepath.Join(webRoot, "e2e", "java-runtime-session.mjs"), server.URL)
		cmd.Env = append(os.Environ(), "JAVA_RUNTIME_BROWSER_PASSWORD="+password)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("browser + Portal API integration failed: %v\n%s", err, output)
		}
		t.Logf("%s", output)
	}
	const operations = "/api/v1/diagnostics/java/operations?cluster=local&namespace=orders"
	var operationHistory struct {
		Items []javaOperation `json:"items"`
	}
	consoleAudit := request(http.MethodGet, operations+"&action="+url.QueryEscape("执行控制窗口命令"), "", origin, http.StatusOK)
	if !bytes.Contains(consoleAudit, []byte(`"result":"拒绝"`)) || !bytes.Contains(consoleAudit, []byte(`"command":"thread"`)) || bytes.Contains(consoleAudit, []byte("disallowed.hprof")) {
		t.Fatalf("expected redacted console audit: %s", consoleAudit)
	}
	response := request(http.MethodGet, operations+"&action="+url.QueryEscape("执行命令"), "", origin, http.StatusOK)
	if err := json.Unmarshal(response, &operationHistory); err != nil || !slices.ContainsFunc(operationHistory.Items, func(item javaOperation) bool {
		return item.Actor == "local:admin" && item.PodUID == target.PodUID && item.Container == target.Container &&
			item.PID == 123 && item.Command == "jvm" && item.Result == "成功" && item.SessionID != ""
	}) {
		t.Fatalf("missing structured JVM command audit: %s (%v)", response, err)
	}
	request(http.MethodPost, "/api/v1/diagnostics/java/approvals", "{}", origin, http.StatusNotFound)

}

func seedJavaAlertLab(t *testing.T, store *identitystore.Store, target javaruntime.Target) {
	t.Helper()
	if _, err := store.ExecContext(t.Context(), `INSERT OR IGNORE INTO resource_catalog(kind,id,name) VALUES
		('environments','production','Production'), ('business-lines','orders','Orders');
		INSERT OR IGNORE INTO resource_catalog_ids(kind,alias,id,stable_key) VALUES
		('environments','production','production','production'), ('business-lines','orders','orders','orders');
		INSERT OR IGNORE INTO namespace_business(cluster,namespace,business) VALUES ('local',?,'orders')`, target.Namespace); err != nil {
		t.Fatal(err)
	}
	scope := incident.ObservabilityScope{Environment: "production", Business: "orders", Cluster: "local"}
	spec, _ := json.Marshal(incident.ObservabilitySource{Kind: "alertmanager", Name: "Java Lab Alerts",
		Endpoint: "https://alerts.example.test", Scope: scope})
	now := time.Now().UTC()
	snapshot, _ := json.Marshal([]incident.ObservabilityAlert{{
		ID: "jvm-alert", Title: "JvmEvidenceLab", State: "active", Severity: "warning",
		Namespace: target.Namespace, Scope: scope, StartedAt: now.Format(time.RFC3339Nano), JavaTarget: &target,
	}})
	if _, err := store.ExecContext(t.Context(), `INSERT INTO diagnostic_observability
		(id,kind,environment,business,cluster,spec,credential,synced,coverage_from,snapshot)
		VALUES ('lab-alertmanager','alertmanager','production','orders','local',?,x'',?,?,?)`,
		spec, now.Unix(), now.Unix()-60, snapshot); err != nil {
		t.Fatal(err)
	}
}

func TestJavaAlertConfirmationBudget(t *testing.T) {
	var budget javaAlertBudget
	now := time.Now()
	for range 6 {
		if !budget.allowConfirmation(now) {
			t.Fatal("burst below six was denied")
		}
	}
	if budget.allowConfirmation(now.Add(59*time.Second)) ||
		!budget.allowConfirmation(now.Add(time.Minute)) {
		t.Fatal("rolling confirmation budget was not enforced")
	}
}

func writeJavaSessionFixture(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
