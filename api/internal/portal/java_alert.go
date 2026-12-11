package portal

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var errJavaAlertTargetChanged = errors.New("Java alert target is no longer current")

type javaAlertCandidateMatcher interface {
	MatchJavaRuntimeCandidate(context.Context, string, string, string, string, string) (bool, error)
}

type javaAlertBudget struct {
	sync.Mutex
	submitted [6]time.Time
}

func (b *javaAlertBudget) allowConfirmation(now time.Time) bool {
	b.Lock()
	defer b.Unlock()
	if now.Sub(b.submitted[0]) < time.Minute {
		return false
	}
	copy(b.submitted[:], b.submitted[1:])
	b.submitted[len(b.submitted)-1] = now
	return true
}

func registerJavaAlertRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, managed *onboarding, incidents *incident.Server) {
	if incidents == nil || managed.registry == nil {
		return
	}
	a := javaSessionRoutes{admin: admin, sessions: sessions, managed: managed, orchestrator: managed.javaRuntime, store: managed.store}
	lookups := make(chan struct{}, 4)
	var budget javaAlertBudget
	handler := a.withSession(func(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
		var input struct {
			Target    javaruntime.Target `json:"target"`
			Confirmed bool               `json:"confirmed"`
		}
		confirm := r.Method == http.MethodPost
		if confirm {
			if !decodeJavaSession(w, r, &input) {
				return
			}
			if !input.Confirmed || javaruntime.ValidateTarget(input.Target) != nil {
				writeJavaSessionError(w, http.StatusBadRequest, "JAVA_ALERT_CONFIRMATION_REQUIRED")
				return
			}
		}
		sourceID, alertID := r.PathValue("sourceId"), r.PathValue("alertId")
		load := func(ctx context.Context) (javaruntime.Target, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			target, err := incidents.JavaAlertTarget(ctx, actor, sourceID, alertID)
			if err != nil {
				return target, err
			}
			if err := a.authorize(ctx, actor, target, catalog.JavaSessionRead); err != nil {
				return target, err
			}
			if confirm {
				if err := a.authorize(ctx, actor, target, catalog.JavaSessionCreate); err != nil {
					return target, err
				}
				if target != input.Target {
					return target, errJavaAlertTargetChanged
				}
			}
			rules, err := managed.javaDiscoverySnapshot(ctx, target.Cluster, target.Namespace)
			if err != nil {
				return target, err
			}
			ctx = kubernetes.WithJavaDiscoverySettings(ctx, kubernetes.JavaDiscoverySettings{Rules: rules.Config})
			if err := matchJavaAlertCandidate(ctx, managed.registry, target); err != nil {
				return target, err
			}
			return target, nil
		}
		select {
		case lookups <- struct{}{}:
			defer func() { <-lookups }()
		default:
			w.Header().Set("Retry-After", "5")
			writeJavaSessionError(w, http.StatusTooManyRequests, "JAVA_ALERT_RATE_LIMITED")
			return
		}
		target, err := load(r.Context())
		if err != nil {
			respondJavaAlertError(w, err)
			return
		}
		policy, err := managed.store.JavaRuntimePolicy(r.Context(), target.Cluster, target.Namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		if !confirm {
			adminhttp.WriteJSON(w, map[string]any{"target": target, "canCreate": a.executionReason(r.Context(), actor, target, policy) == "AVAILABLE"})
			return
		}
		if !a.orchestrator.Available(target) {
			respondJavaSessionError(w, javaruntime.ErrRuntimeUnavailable)
			return
		}
		if !budget.allowConfirmation(time.Now()) {
			w.Header().Set("Retry-After", "60")
			writeJavaSessionError(w, http.StatusTooManyRequests, "JAVA_ALERT_RATE_LIMITED")
			return
		}
		bindings, err := a.creationBusinesses(r.Context(), actor, target)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		snapshot := javaruntime.Session{Target: target, CreatedBy: actor.Subject, BusinessScope: bindings}
		entry, ok := a.startOperation(w, r, snapshot, "发起诊断", "", 0)
		if !ok {
			return
		}
		authorize := func(ctx context.Context) error {
			if _, err := a.sessions.Authenticate(ctx, r); err != nil {
				return javaruntime.ErrSessionForbidden
			}
			if _, err := load(ctx); err != nil {
				return err
			}
			lines, err := a.creationBusinesses(ctx, actor, target)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(lines, func(line string) bool { return slices.Contains(bindings, line) }) {
				return javaruntime.ErrSessionForbidden
			}
			return nil
		}
		ctx := javaruntime.WithSessionBusinessScope(r.Context(), bindings)
		ctx, ttl, err := a.resolveTTLAdmission(ctx, target, 0)
		if err != nil {
			a.finishOperation(r.Context(), entry, "", "失败")
			respondJavaSessionError(w, err)
			return
		}
		session, err := a.orchestrator.Create(ctx, target, actor.Subject, ttl, authorize)
		if err != nil {
			a.finishOperation(r.Context(), entry, "", "失败")
			respondJavaSessionError(w, err)
			return
		}
		a.finishOperation(r.Context(), entry, session.ID, "已受理")
		a.admin.RecordOperation(r.Context(), actor.Subject, "从 Alertmanager 确认创建 Java 运行时会话", "高",
			"Alertmanager "+sourceID+"/"+alertID+" · "+session.ID)
		writeCreatedJavaSession(w, session)
	})
	mux.HandleFunc("GET /api/v1/diagnostics/java/alerts/{sourceId}/{alertId}/suggestion", handler)
	mux.HandleFunc("POST /api/v1/diagnostics/java/alerts/{sourceId}/{alertId}/suggestion", handler)
}

func matchJavaAlertCandidate(ctx context.Context, registry *httpapi.ClusterBackends, target javaruntime.Target) error {
	var cluster httpapi.ClusterTarget
	var exists bool
	if target.Cluster == "local" {
		cluster, exists = registry.Local()
	} else {
		cluster, exists = registry.Lookup(target.Cluster)
	}
	matcher, ok := cluster.Backend.(javaAlertCandidateMatcher)
	if !exists || !ok {
		return errJavaAlertTargetChanged
	}
	match, err := matcher.MatchJavaRuntimeCandidate(ctx, target.Namespace, target.Pod, target.PodUID, target.Container, target.ContainerID)
	if err != nil {
		return err
	}
	if !match {
		return errJavaAlertTargetChanged
	}
	return nil
}

func respondJavaAlertError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, incident.ErrNotFound):
		writeJavaSessionError(w, http.StatusNotFound, "JAVA_ALERT_NOT_AVAILABLE")
	case errors.Is(err, incident.ErrForbidden), errors.Is(err, javaruntime.ErrSessionForbidden):
		writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
	case errors.Is(err, incident.ErrConflict), errors.Is(err, errJavaAlertTargetChanged):
		writeJavaSessionError(w, http.StatusConflict, "JAVA_ALERT_TARGET_CHANGED")
	default:
		writeJavaSessionError(w, http.StatusServiceUnavailable, "JAVA_ALERT_UNAVAILABLE")
	}
}
