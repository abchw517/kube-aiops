package portal

import (
	"context"
	"net/http"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func (a javaSessionRoutes) ttlScope(ctx context.Context, target javaruntime.Target) (javaruntime.SessionTTLScope, error) {
	var scope javaruntime.SessionTTLScope
	if a.managed == nil {
		return scope, nil
	}
	var err error
	scope.Environment, err = a.managed.clusterEnvironment(ctx, target.Cluster)
	return scope, err
}

func (a javaSessionRoutes) resolveTTLAdmission(ctx context.Context, target javaruntime.Target, explicit time.Duration) (context.Context, time.Duration, error) {
	scope, err := a.ttlScope(ctx, target)
	if err != nil {
		return ctx, 0, err
	}
	if a.managed != nil {
		cluster, ok := a.managed.scopedCluster(target.Cluster)
		reader, direct := cluster.Backend.(*kubernetes.Client)
		if wrapped, found := cluster.Backend.(directoryBackend); found {
			reader, direct = wrapped.remote, wrapped.remote != nil
		}
		if ok && direct {
			verified, err := reader.VerifyJavaTarget(ctx, kubernetes.JavaTargetIdentity{
				Cluster: target.Cluster, Namespace: target.Namespace, Pod: target.Pod, PodUID: target.PodUID, Container: target.Container, ContainerID: target.ContainerID,
			})
			if err != nil {
				return ctx, 0, err
			}
			scope.Application = verified.Application
		}
	}
	rules, err := a.store.ResolveJavaTTL(ctx, target, scope)
	if err != nil {
		return ctx, 0, err
	}
	rule := rules[0]
	ttl := time.Duration(rule.Minutes) * time.Minute
	if explicit != 0 && explicit != ttl {
		return ctx, 0, javaruntime.ErrInvalidTTLOverride
	}
	return javaruntime.WithSessionTTL(ctx, scope, rule), ttl, nil
}

func (a javaSessionRoutes) ttlRules(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !permissions.IsAdministrator(p) {
		writeJavaSessionError(w, 403, "FORBIDDEN")
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodPost {
		var body struct {
			Rule   javaruntime.SessionTTLRule `json:"rule"`
			Remove bool                       `json:"remove"`
		}
		if !decodeJavaSession(w, r, &body) {
			return
		}
		rule := body.Rule
		if !rule.ValidScope() || rule.Revision < 0 || (body.Remove && (rule.Level == "global" || rule.Revision == 0)) ||
			(!body.Remove && (rule.Minutes < 1 || rule.Minutes > int(javaruntime.MaxSessionTTL/time.Minute))) {
			writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY")
			return
		}
		if !body.Remove && rule.Revision == 0 {
			switch rule.Level {
			case "environment":
				var exists bool
				err := a.store.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM resource_catalog c LEFT JOIN resource_catalog_ids i
					ON i.kind=c.kind AND i.alias=c.id WHERE c.kind='environments' AND COALESCE(i.stable_key,c.id)=?)`, rule.Environment).Scan(&exists)
				if err != nil {
					respondJavaSessionError(w, err)
					return
				}
				if !exists {
					writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
					return
				}
			case "cluster", "application":
				if _, ok := a.managed.scopedCluster(rule.Cluster); !ok {
					writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
					return
				}
			}
		}
		if err := a.store.SaveJavaTTLRule(ctx, rule, body.Remove, p.Subject); err != nil {
			respondJavaSessionError(w, err)
			return
		}
	}
	rules, err := a.store.JavaTTLRules(ctx)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	type environment struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	environments := []environment{}
	rows, err := a.store.QueryContext(ctx, `SELECT COALESCE(i.stable_key,c.id),c.name FROM resource_catalog c LEFT JOIN resource_catalog_ids i
		ON i.kind=c.kind AND i.alias=c.id WHERE c.kind='environments' ORDER BY c.name`)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var e environment
		if err := rows.Scan(&e.ID, &e.Name); err != nil {
			respondJavaSessionError(w, err)
			return
		}
		environments = append(environments, e)
	}
	if err := rows.Err(); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"items": rules, "environments": environments})
}

func (a javaSessionRoutes) ttlPreview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ctx := r.Context()
	q := r.URL.Query()
	t := javaruntime.Target{Cluster: q.Get("cluster"), Namespace: q.Get("namespace")}
	app := q.Get("application")
	if !javaImageCluster.MatchString(t.Cluster) || !javaRuleNamespace.MatchString(t.Namespace) ||
		(app != "" && !(javaruntime.SessionTTLRule{Level: "application", Cluster: t.Cluster, Namespace: t.Namespace, Application: app}).ValidScope()) {
		writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
		return
	}
	if err := a.authorize(ctx, p, t, catalog.JavaRuntimeRead); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	scope, err := a.ttlScope(ctx, t)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	scope.Application = app
	rules, err := a.store.ResolveJavaTTL(ctx, t, scope)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"environment": scope.Environment, "effective": rules[0], "matches": rules})
}
