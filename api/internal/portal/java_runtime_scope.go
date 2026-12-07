package portal

import (
	"context"
	"net/http"
	"slices"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func (a javaSessionRoutes) businesses(ctx context.Context, p identity.Principal, t javaruntime.Target, operation string) ([]string, error) {
	lines, err := a.admin.JavaRuntimeBusinesses(ctx, p, t.Cluster, t.Namespace, operation)
	if err == nil && len(lines) == 0 {
		err = javaruntime.ErrSessionForbidden
	}
	return lines, err
}

func (a javaSessionRoutes) creationBusinesses(ctx context.Context, p identity.Principal, target javaruntime.Target) ([]string, error) {
	lines, err := a.businesses(ctx, p, target, catalog.JavaSessionCreate)
	if err != nil {
		return nil, err
	}
	read, err := a.businesses(ctx, p, target, catalog.JavaSessionRead)
	if err != nil {
		return nil, err
	}
	lines = slices.DeleteFunc(lines, func(id string) bool { return !slices.Contains(read, id) })
	if len(lines) == 0 {
		return nil, javaruntime.ErrSessionForbidden
	}
	return lines, nil
}

func (a javaSessionRoutes) clusters(managed *onboarding) http.HandlerFunc {
	return a.withSession(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		ctx := r.Context()
		if !a.admin.HasScopedOperation(ctx, p, catalog.JavaRuntimeRead) {
			writeJavaSessionError(w, 403, "FORBIDDEN")
			return
		}
		rows, err := a.store.QueryContext(ctx, `SELECT DISTINCT cluster,namespace FROM namespace_business ORDER BY cluster,namespace`)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		var scopes []javaruntime.Target
		for rows.Next() {
			var scope javaruntime.Target
			if err = rows.Scan(&scope.Cluster, &scope.Namespace); err != nil {
				break
			}
			scopes = append(scopes, scope)
		}
		rows.Close()
		if err != nil || rows.Err() != nil {
			writeJavaSessionError(w, 503, "RUNTIME_UNAVAILABLE")
			return
		}
		items := []kubernetes.Cluster{}
		seen := make(map[string]bool)
		for _, scope := range scopes {
			if seen[scope.Cluster] {
				continue
			}
			target, ok := managed.scopedCluster(scope.Cluster)
			if !ok || target.Backend == nil {
				continue
			}
			lines, err := a.admin.JavaRuntimeBusinesses(ctx, p, scope.Cluster, scope.Namespace, catalog.JavaRuntimeRead)
			if err != nil {
				respondJavaSessionError(w, err)
				return
			}
			if len(lines) == 0 {
				continue
			}
			for _, item := range target.Backend.Clusters() {
				if item.ID == scope.Cluster {
					items = append(items, kubernetes.Cluster{ID: item.ID, Name: item.Name, Environment: item.Environment, Status: item.Status})
					seen[item.ID] = true
					break
				}
			}
		}
		adminhttp.WriteJSON(w, map[string]any{"items": items})
	})
}

func (a javaSessionRoutes) namespaces(managed *onboarding) http.HandlerFunc {
	return a.withSession(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		ctx := r.Context()
		cluster := r.URL.Query().Get("cluster")
		if !javaImageCluster.MatchString(cluster) {
			writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
			return
		}
		if !a.admin.HasScopedOperation(ctx, p, catalog.JavaRuntimeRead) {
			writeJavaSessionError(w, 403, "FORBIDDEN")
			return
		}
		code := catalog.JavaRuntimeRead
		switch r.URL.Query().Get("purpose") {
		case "":
		case "audit":
			code = catalog.JavaOperationRead
			if !a.admin.HasScopedOperation(ctx, p, code) {
				writeJavaSessionError(w, 403, "FORBIDDEN")
				return
			}
		default:
			writeJavaSessionError(w, 400, "INVALID_NAMESPACE_PURPOSE")
			return
		}
		target, ok := managed.scopedCluster(cluster)
		if !ok || target.Backend == nil {
			writeJavaSessionError(w, 404, "CLUSTER_NOT_FOUND")
			return
		}
		// Start from ownership, then intersect with the cluster inventory and role grants.
		rows, err := a.store.QueryContext(ctx, `SELECT DISTINCT namespace FROM namespace_business WHERE cluster=? ORDER BY namespace`, cluster)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		var assigned []string
		for rows.Next() {
			var name string
			if err = rows.Scan(&name); err != nil {
				break
			}
			assigned = append(assigned, name)
		}
		rows.Close()
		if err != nil || rows.Err() != nil {
			writeJavaSessionError(w, 503, "RUNTIME_UNAVAILABLE")
			return
		}
		type namespaceItem struct {
			Name string `json:"name"`
		}
		items := []namespaceItem{}
		if len(assigned) > 0 {
			inventory, err := target.Backend.ListNamespaces(ctx)
			if err != nil {
				respondJavaSessionError(w, err)
				return
			}
			known := make(map[string]bool, len(inventory))
			for _, namespace := range inventory {
				known[namespace.Name] = true
			}
			for _, name := range assigned {
				if !known[name] {
					continue
				}
				lines, err := a.admin.JavaRuntimeBusinesses(ctx, p, cluster, name, code)
				if err != nil {
					respondJavaSessionError(w, err)
					return
				}
				if len(lines) != 0 {
					items = append(items, namespaceItem{Name: name})
				}
			}
		}
		adminhttp.WriteJSON(w, map[string]any{"items": items})
	})
}
