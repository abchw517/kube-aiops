package portal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type javaRuntimeCandidateLister interface {
	ListJavaRuntimeCandidates(context.Context, string, int, string) (kubernetes.JavaRuntimePage, error)
}

func registerJavaRuntimeRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, managed *onboarding) {
	if managed == nil || managed.registry == nil {
		return
	}
	mux.HandleFunc("GET /api/v1/diagnostics/java/instances", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		principal, err := sessions.Authenticate(r.Context(), r)
		if err != nil {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		cluster := strings.TrimSpace(r.URL.Query().Get("cluster"))
		if cluster == "" {
			cluster = "local"
		}
		namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
		if namespace == "" {
			http.Error(w, "namespace is required", http.StatusBadRequest)
			return
		}
		podLabel := strings.TrimSpace(r.URL.Query().Get("podLabel"))
		if podLabel != "" && !kubernetes.ValidJavaPodLabel(podLabel) {
			http.Error(w, "invalid Pod label; use key=value", http.StatusBadRequest)
			return
		}

		limit := kubernetes.DefaultJavaRuntimePageSize
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, parseErr := strconv.Atoi(raw)
			if parseErr != nil || parsed < 1 || parsed > kubernetes.MaxJavaRuntimePageSize {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		continueToken := r.URL.Query().Get("continue")
		if len(continueToken) > 4096 || strings.ContainsAny(continueToken, "\r\n\x00") {
			http.Error(w, "invalid continuation token", http.StatusBadRequest)
			return
		}

		allowed, authErr := admin.AuthorizeOperation(r.Context(), principal, catalog.JavaRuntimeRead, authorization.CapabilityResourcesRead, authorization.NamespaceScope(cluster, namespace), false)
		if authErr != nil {
			http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
			return
		}
		if !allowed {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		var target httpapi.ClusterTarget
		var exists bool
		if cluster == "local" {
			target, exists = managed.registry.Local()
		} else {
			target, exists = managed.registry.Lookup(cluster)
		}
		if !exists || target.Backend == nil {
			http.Error(w, "cluster not found or unavailable", http.StatusNotFound)
			return
		}
		lister, ok := target.Backend.(javaRuntimeCandidateLister)
		if !ok {
			http.Error(w, "cluster does not expose Kubernetes Pod discovery", http.StatusConflict)
			return
		}
		snapshot, err := managed.javaDiscoverySnapshot(r.Context(), cluster, namespace)
		if err != nil {
			http.Error(w, "rules unavailable", 503)
			return
		}
		cursorVersion := strconv.FormatInt(snapshot.Version, 10)
		if podLabel != "" {
			digest := sha256.Sum256([]byte(cluster + "\x00" + namespace + "\x00" + podLabel))
			cursorVersion += "-" + hex.EncodeToString(digest[:8])
		}
		if continueToken != "" {
			prefix, raw, wrapped := strings.Cut(continueToken, ":")
			if (wrapped && prefix != cursorVersion) || (!wrapped && (snapshot.Version != 0 || podLabel != "")) {
				http.Error(w, "规则版本或标签过滤已变化，请返回第一页", 409)
				return
			}
			if wrapped {
				continueToken = raw
			}
		}
		ctx := kubernetes.WithJavaDiscoverySettings(r.Context(), kubernetes.JavaDiscoverySettings{Rules: snapshot.Config, PodLabel: podLabel})
		page, err := lister.ListJavaRuntimeCandidates(ctx, namespace, limit, continueToken)
		if err != nil {
			var apiErr *kubernetes.APIError
			switch {
			case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden:
				http.Error(w, "Kubernetes API denied Pod listing; check the kube-aiops read-only ClusterRole", http.StatusForbidden)
			case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
				http.Error(w, "namespace not found", http.StatusNotFound)
			case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusGone:
				http.Error(w, "Pod 分页游标已过期，请返回第一页", http.StatusConflict)
			default:
				http.Error(w, "Java runtime discovery unavailable", http.StatusServiceUnavailable)
			}
			return
		}
		if page.ContinueToken != "" && (snapshot.Version != 0 || podLabel != "") {
			page.ContinueToken = cursorVersion + ":" + page.ContinueToken
		}
		admin.RecordOperation(r.Context(), principal.Subject, "查询 Java 运行时实例", "低", cluster+"/"+namespace)
		sessionRoutes := javaSessionRoutes{admin: admin, orchestrator: managed.javaRuntime}
		sessionTarget := javaruntime.Target{Cluster: cluster, Namespace: namespace}
		sessionRead := sessionRoutes.authorize(r.Context(), principal, sessionTarget, catalog.JavaSessionRead) == nil
		imageAvailable := true
		if managed.javaRuntime.Available(sessionTarget) && managed.javaRuntime.ResolveImage != nil {
			_, err := managed.javaRuntime.ResolveImage(r.Context(), sessionTarget)
			imageAvailable = err == nil
		}
		sessionCreate := sessionRead && imageAvailable && managed.javaRuntime.Available(sessionTarget) &&
			sessionRoutes.authorize(r.Context(), principal, sessionTarget, catalog.JavaSessionCreate) == nil
		var executionReason string
		switch {
		case sessionCreate:
			executionReason = "AVAILABLE"
		case !managed.javaRuntime.Configured(sessionTarget):
			executionReason = "EXECUTION_NOT_CONFIGURED"
		case !managed.javaRuntime.Available(sessionTarget):
			executionReason = "EXECUTION_SAFETY_GATE"
		case !imageAvailable:
			executionReason = "EXECUTION_IMAGE_UNAVAILABLE"
		default:
			executionReason = "SESSION_PERMISSION_REQUIRED"
		}
		adminhttp.WriteJSON(w, map[string]any{
			"ruleVersion": snapshot.Version, "scannedPods": page.ScannedPods, "unresolved": page.Unresolved,
			"executionReason":    executionReason,
			"approvalRequired":   javaApprovalRequired(),
			"canRequestApproval": sessionRoutes.authorize(r.Context(), principal, sessionTarget, catalog.JavaSessionCreate) == nil,
			"canReviewApproval":  sessionRoutes.authorize(r.Context(), principal, sessionTarget, catalog.JavaSessionReview) == nil,
			"sessionRead":        sessionRead, "sessionCreate": sessionCreate,
			"cluster": cluster, "namespace": namespace,
			"items": page.Items, "continueToken": page.ContinueToken, "limit": page.Limit,
		})
	})
}
