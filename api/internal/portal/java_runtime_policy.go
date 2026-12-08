package portal

import (
	"context"
	"net/http"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func (a javaSessionRoutes) executionReason(ctx context.Context, actor identity.Principal, target javaruntime.Target, policy identitystore.JavaRuntimePolicy) string {
	if !policy.Enabled {
		return "EXECUTION_POLICY_DISABLED"
	}
	if blocker := a.orchestrator.ScopeBlocker(target); blocker != "" {
		return blocker
	}
	if !a.orchestrator.Configured(target) {
		if a.managed != nil {
			if entry, err := a.managed.javaExecutorConfig(ctx, target.Cluster, target.Namespace); err == nil &&
				a.managed.javaExecutorState(target.Cluster, entry) == "verified" {
				return "EXECUTION_SAFETY_GATE"
			}
		}
		return "EXECUTION_NOT_CONFIGURED"
	}
	if !a.orchestrator.Available(target) {
		return "EXECUTION_SAFETY_GATE"
	}
	if _, err := a.creationBusinesses(ctx, actor, target); err != nil {
		return "SESSION_PERMISSION_REQUIRED"
	}
	if a.orchestrator.ResolveImage != nil {
		if _, err := a.orchestrator.ResolveImage(ctx, target); err != nil {
			return "EXECUTION_IMAGE_UNAVAILABLE"
		}
	}
	return "AVAILABLE"
}

type javaPolicyChange struct {
	Action string `json:"action"`
	Actor  string `json:"actor"`
	At     int64  `json:"at"`
	Scope  string `json:"scope"`
}

func loadJavaPolicyChanges(ctx context.Context, store *identitystore.Store, cluster, namespace string) ([]javaPolicyChange, error) {
	scope := cluster + "/" + namespace
	rows, err := store.QueryContext(ctx, `SELECT action, actor, at, scope FROM (
		SELECT 'executor:' || action AS action, actor, changed_at AS at, cluster || '/' || namespace AS scope
		  FROM java_executor_history WHERE cluster=? AND namespace=?
		UNION ALL
		SELECT action, actor, created_at, ? FROM operation_audit
		  WHERE action IN ('保存 Java 诊断会话策略','保存 Java 证据调查绑定','删除 Java 证据调查绑定') AND target=?
		UNION ALL
		SELECT action, actor, created_at, substr(target,1,instr(target,' · ')-1) FROM operation_audit
		  WHERE action LIKE 'Java 调试镜像 %'
		    AND substr(target,1,instr(target,' · ')-1) IN (?, ?, '/')
	) ORDER BY at DESC, action LIMIT 50`, cluster, namespace, scope, scope, scope, cluster+"/")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []javaPolicyChange{}
	for rows.Next() {
		var entry javaPolicyChange
		if err := rows.Scan(&entry.Action, &entry.Actor, &entry.At, &entry.Scope); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func registerJavaRuntimePolicyRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, managed *onboarding) {
	a := javaSessionRoutes{admin: admin, sessions: sessions, orchestrator: managed.javaRuntime, store: managed.store, managed: managed}
	handler := a.withSession(func(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
		ctx := r.Context()
		cluster, namespace := r.URL.Query().Get("cluster"), r.URL.Query().Get("namespace")
		if !javaImageCluster.MatchString(cluster) || !javaRuleNamespace.MatchString(namespace) {
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_RUNTIME_POLICY_SCOPE")
			return
		}
		if a.authorize(ctx, actor, javaruntime.Target{Cluster: cluster, Namespace: namespace}, catalog.JavaRuntimeRead) != nil {
			writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
			return
		}
		adminRole := permissions.IsAdministrator(actor)
		if r.Method == http.MethodPost {
			if !adminRole {
				writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
				return
			}
			var input struct {
				Revision          int64 `json:"revision"`
				Enabled           *bool `json:"enabled"`
				DefaultTTLMinutes int   `json:"defaultTTLMinutes"`
				MaxActive         int   `json:"maxActive"`
			}
			if !decodeJavaSession(w, r, &input) {
				return
			}
			if input.Enabled == nil || input.Revision < 0 ||
				input.DefaultTTLMinutes < 1 || input.DefaultTTLMinutes > int(javaruntime.MaxSessionTTL.Minutes()) ||
				input.MaxActive < 1 || input.MaxActive > javaruntime.MaxActiveSessions {
				writeJavaSessionError(w, http.StatusBadRequest, "INVALID_RUNTIME_POLICY")
				return
			}
			if err := a.store.SaveJavaRuntimePolicy(ctx, cluster, namespace, identitystore.JavaRuntimePolicy{
				Revision: input.Revision, Enabled: *input.Enabled,
				DefaultTTLMinutes: input.DefaultTTLMinutes, MaxActive: input.MaxActive,
			}); err != nil {
				respondJavaSessionError(w, err)
				return
			}
			admin.RecordOperation(ctx, actor.Subject, "保存 Java 诊断会话策略", "高", cluster+"/"+namespace)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		policy, err := a.store.JavaRuntimePolicy(ctx, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		var kube httpapi.ClusterTarget
		var connected bool
		if managed.registry != nil {
			if cluster == "local" {
				kube, connected = managed.registry.Local()
			} else {
				kube, connected = managed.registry.Lookup(cluster)
			}
		}
		_, discovery := kube.Backend.(javaRuntimeCandidateLister)
		target := javaruntime.Target{Cluster: cluster, Namespace: namespace}
		executor, err := managed.javaExecutorConfig(ctx, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		executorState := managed.javaExecutorState(cluster, executor)
		legacyExecutor := a.orchestrator.Configured(target) && a.orchestrator.ScopeBlocker(target) == ""
		if executorState == "unconfigured" && legacyExecutor {
			executorState = "legacy"
		}
		var changes []javaPolicyChange
		if adminRole {
			changes, err = loadJavaPolicyChanges(ctx, a.store, cluster, namespace)
			if err != nil {
				respondJavaSessionError(w, err)
				return
			}
		}
		response := map[string]any{
			"policy": policy, "canEdit": adminRole, "discoveryConfigured": connected && discovery,
			"executorConfigured":   executorState == "verified" || legacyExecutor,
			"executorState":        executorState,
			"canConfigureExecutor": adminRole && managed.assignedJavaNamespace(ctx, cluster, namespace),
			"executionReason":      a.executionReason(ctx, actor, target, policy),
			"investigationBound":   holmes.JavaBindingConfigured(ctx, cluster, namespace),
		}
		if adminRole {
			response["executor"], response["changes"] = executor, changes
		}
		adminhttp.WriteJSON(w, response)
	})
	mux.HandleFunc("GET /api/v1/diagnostics/java/runtime-policy", handler)
	mux.HandleFunc("POST /api/v1/diagnostics/java/runtime-policy", handler)
}
