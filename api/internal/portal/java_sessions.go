package portal

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const javaSessionsPath = "/api/v1/diagnostics/java/sessions"

var javaSessionID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type javaSessionRoutes struct {
	managed      *onboarding
	admin        *permissions.Admin
	orchestrator *javaruntime.Orchestrator
	manager      *javaruntime.Manager
	store        *identitystore.Store
	sessions     *identity.Sessions
}

type javaSessionView struct {
	TTLPolicy  *javaruntime.SessionTTLRule `json:"ttlPolicy,omitempty"`
	DebugImage *javaruntime.ImageSelection `json:"debugImage,omitempty"`
	ApprovalID string                      `json:"approvalId,omitempty"`
	ID         string                      `json:"id"`
	Target     javaruntime.Target          `json:"target"`
	State      javaruntime.State           `json:"state"`
	CreatedAt  time.Time                   `json:"createdAt"`
	UpdatedAt  time.Time                   `json:"updatedAt"`
	ExpiresAt  time.Time                   `json:"expiresAt"`
	ErrorCode  string                      `json:"errorCode,omitempty"`
}

func projectJavaSession(s javaruntime.Session) javaSessionView {
	return javaSessionView{TTLPolicy: s.TTLPolicy, ID: s.ID, DebugImage: s.DebugImage, ApprovalID: s.ApprovalID, Target: s.Target, State: s.State, CreatedAt: s.CreatedAt,
		UpdatedAt: s.UpdatedAt, ExpiresAt: s.ExpiresAt, ErrorCode: s.ErrorCode}
}

func registerJavaSessionRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, managed *onboarding) {
	api := javaSessionRoutes{managed: managed, admin: admin, orchestrator: managed.javaRuntime, manager: javaruntime.NewManager(managed.store), store: managed.store, sessions: sessions}
	withRuntime := func(serve func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
		return api.withSession(func(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
			if api.orchestrator == nil {
				writeJavaSessionError(w, http.StatusServiceUnavailable, "RUNTIME_UNAVAILABLE")
				return
			}
			serve(w, r, actor)
		})
	}
	mux.HandleFunc("GET /api/v1/diagnostics/java/session-ttl", api.withSession(api.ttlRules))
	mux.HandleFunc("POST /api/v1/diagnostics/java/session-ttl", api.withSession(api.ttlRules))
	mux.HandleFunc("GET /api/v1/diagnostics/java/session-ttl/preview", api.withSession(api.ttlPreview))
	mux.HandleFunc("GET /api/v1/diagnostics/java/operations", api.withSession(api.operations))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions", withRuntime(api.create))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions", api.withSession(api.list))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}", api.withSession(api.detail))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/status", api.withSession(api.status))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/evidence", api.withSession(api.evidence))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/investigate", withRuntime(api.investigate))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/select", withRuntime(api.selectJVM))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/commands", withRuntime(api.command))
	mux.HandleFunc("GET /api/v1/diagnostics/java/heap-path", api.withSession(api.heapPath))
	mux.HandleFunc("POST /api/v1/diagnostics/java/heap-path", api.withSession(api.heapPath))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/heap-snapshots", api.withSession(api.heapSnapshots))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/heap-snapshots", withRuntime(api.startHeap))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/heap-snapshots/{snapshot}/download", withRuntime(api.downloadHeap))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/console-policy", api.withSession(api.consoleVersions))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/console-policy", api.withSession(api.saveConsolePolicy))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/console", withRuntime(api.console))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/cancel", withRuntime(api.end(false)))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/stop", withRuntime(api.end(true)))
}

func (a javaSessionRoutes) withSession(serve func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		p, err := a.sessions.Authenticate(r.Context(), r)
		if err != nil {
			writeJavaSessionError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED")
			return
		}
		if permissions.MustChangePassword(p) || (r.Method == http.MethodPost && !sameAdminOrigin(r, a.admin.Origin())) {
			writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
			return
		}
		if id := r.PathValue("id"); id != "" && !javaSessionID.MatchString(id) {
			writeJavaSessionError(w, http.StatusNotFound, "SESSION_NOT_FOUND")
			return
		}
		serve(w, r, p)
	})
	return httpapi.WithRequestMetadata(handler).ServeHTTP
}

func (a javaSessionRoutes) authorize(ctx context.Context, p identity.Principal, t javaruntime.Target, operation string) error {
	_, err := a.businesses(ctx, p, t, operation)
	return err
}

func (a javaSessionRoutes) sessionBusinesses(ctx context.Context, p identity.Principal, s javaruntime.Session, code string) ([]string, error) {
	lines, err := a.businesses(ctx, p, s.Target, code)
	if err != nil {
		return nil, err
	}
	if len(s.BusinessScope) != 0 {
		lines = slices.DeleteFunc(lines, func(id string) bool { return !slices.Contains(s.BusinessScope, id) })
	}
	if len(lines) == 0 {
		return nil, javaruntime.ErrSessionForbidden
	}
	return lines, nil
}

func (a javaSessionRoutes) create(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var request struct {
		Target     javaruntime.Target `json:"target"`
		TTLSeconds *int               `json:"ttlSeconds"`
	}
	if !decodeJavaSession(w, r, &request) {
		return
	}
	ttl := time.Duration(0)
	if request.TTLSeconds != nil {
		if *request.TTLSeconds < int(time.Minute.Seconds()) || *request.TTLSeconds > int(javaruntime.MaxSessionTTL.Seconds()) {
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_SESSION_REQUEST")
			return
		}
		ttl = time.Duration(*request.TTLSeconds) * time.Second
	}
	if javaruntime.ValidateTarget(request.Target) != nil {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_SESSION_REQUEST")
		return
	}
	bindings, err := a.creationBusinesses(r.Context(), p, request.Target)
	session := javaruntime.Session{CreatedBy: p.Subject, Target: request.Target, BusinessScope: bindings}
	if err != nil {
		a.recordDenied(r, session, "发起诊断", "", 0, err)
		respondJavaSessionError(w, err)
		return
	}
	entry, ok := a.startOperation(w, r, session, "发起诊断", "", 0)
	if !ok {
		return
	}
	result := "失败"
	defer func() { a.finishOperation(r.Context(), entry, session.ID, result) }()
	if blocker := a.orchestrator.ScopeBlocker(request.Target); blocker != "" {
		writeJavaSessionError(w, http.StatusConflict, blocker)
		return
	}
	if !a.orchestrator.Available(request.Target) {
		respondJavaSessionError(w, javaruntime.ErrRuntimeUnavailable)
		return
	}
	policy, err := a.store.JavaRuntimePolicy(r.Context(), request.Target.Cluster, request.Target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	if !policy.Enabled {
		respondJavaSessionError(w, identitystore.ErrJavaPolicyDisabled)
		return
	}
	admission, ttl, err := a.resolveTTLAdmission(r.Context(), request.Target, ttl)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	var image *javaruntime.ImageSelection
	if a.orchestrator.ResolveImage != nil {
		var err error
		image, err = a.orchestrator.ResolveImage(r.Context(), request.Target)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
	}
	authorize := func(ctx context.Context) error {
		if err := a.admin.ValidateSession(ctx, p); err != nil {
			return javaruntime.ErrSessionForbidden
		}
		lines, err := a.creationBusinesses(ctx, p, request.Target)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(lines, func(id string) bool { return slices.Contains(bindings, id) }) {
			return javaruntime.ErrSessionForbidden
		}
		return nil
	}
	if err := authorize(r.Context()); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	s, err := a.orchestrator.CreatePinned(javaruntime.WithSessionBusinessScope(admission, bindings), request.Target, p.Subject, ttl, image, authorize)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	session = s
	result = "已受理"
	a.audit(r.Context(), s, "创建 Java 运行时会话")
	writeCreatedJavaSession(w, s)
}

func writeCreatedJavaSession(w http.ResponseWriter, s javaruntime.Session) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", javaSessionsPath+"/"+s.ID)
	w.WriteHeader(http.StatusAccepted)
	adminhttp.WriteJSON(w, projectJavaSession(s))
}

func (a javaSessionRoutes) list(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_LIMIT")
			return
		}
		limit = value
	}
	if !a.admin.HasScopedOperation(r.Context(), p, catalog.JavaSessionRead) {
		writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
		return
	}
	// Filter recent sessions against current grants. The SQL query is actor scoped.
	sessions, err := a.manager.List(r.Context(), p.Subject, 100)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	items := make([]javaSessionView, 0, limit)
	for _, s := range sessions {
		_, err := a.sessionBusinesses(r.Context(), p, s, catalog.JavaSessionRead)
		if errors.Is(err, javaruntime.ErrSessionForbidden) {
			continue
		}
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		items = append(items, projectJavaSession(s))
		if len(items) == limit {
			break
		}
	}
	mode := "SCOPED"
	switch {
	case a.orchestrator == nil:
		mode = "UNCONFIGURED"
	case a.orchestrator.RecoveryOnly:
		mode = "RECOVERY_ONLY"
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items, "executionMode": mode})
}

func (a javaSessionRoutes) load(w http.ResponseWriter, r *http.Request, p identity.Principal, code string) (javaruntime.Session, bool) {
	s, err := a.manager.Get(r.Context(), r.PathValue("id"), p.Subject)
	if err == nil {
		_, err = a.sessionBusinesses(r.Context(), p, s, code)
	}
	if err != nil {
		respondJavaSessionError(w, err)
	}
	return s, err == nil
}

func (a javaSessionRoutes) detail(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if s, ok := a.load(w, r, p, catalog.JavaSessionRead); ok {
		adminhttp.WriteJSON(w, projectJavaSession(s))
	}
}

func (a javaSessionRoutes) canUseSession(ctx context.Context, p identity.Principal, s javaruntime.Session, code string) bool {
	_, err := a.sessionBusinesses(ctx, p, s, code)
	return err == nil
}

func (a javaSessionRoutes) status(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	status := javaruntime.SessionStatus{Session: s}
	configured := a.orchestrator.Configured(s.Target)
	if configured && s.State == javaruntime.StateDiscoveringPID {
		var err error
		status, err = a.orchestrator.Status(r.Context(), s.ID, p.Subject)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
	}
	if status.Candidates == nil {
		status.Candidates = []javaruntime.JVMCandidate{}
	}
	adminhttp.WriteJSON(w, map[string]any{
		"session": projectJavaSession(status.Session), "candidates": status.Candidates,
		"canSelect":      configured && a.canUseSession(r.Context(), p, s, catalog.JavaSessionCreate),
		"canEnd":         a.orchestrator.HasSessionWorker(s.ID) && a.canUseSession(r.Context(), p, s, catalog.JavaSessionStop),
		"canInvestigate": configured && a.canUseSession(r.Context(), p, s, catalog.JavaSessionInvestigate),
		"canCommand":     configured && a.canUseSession(r.Context(), p, s, catalog.JavaSessionCommand),
	})
}

func (a javaSessionRoutes) evidence(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	session, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	items, err := a.store.ListJavaRuntimeEvidence(r.Context(), session.ID, p.Subject, time.Now())
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items})
}

func (a javaSessionRoutes) withOperation(w http.ResponseWriter, r *http.Request, p identity.Principal, code, action, command string, pid int,
	run func(javaruntime.Session) (string, error),
) bool {
	s, err := a.manager.Get(r.Context(), r.PathValue("id"), p.Subject)
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	lines, err := a.sessionBusinesses(r.Context(), p, s, code)
	if err != nil {
		a.recordDenied(r, s, action, command, pid, err)
		respondJavaSessionError(w, err)
		return false
	}
	s.BusinessScope = lines
	entry, ok := a.startOperation(w, r, s, action, command, pid)
	if !ok {
		return false
	}
	if _, err := a.sessionBusinesses(r.Context(), p, s, code); err != nil {
		a.finishOperation(r.Context(), entry, s.ID, "拒绝")
		respondJavaSessionError(w, err)
		return false
	}
	result, err := run(s)
	a.finishOperation(r.Context(), entry, s.ID, result)
	if err != nil {
		respondJavaSessionError(w, err)
	} else {
		a.audit(r.Context(), s, "JVM "+action)
	}
	return err == nil
}

func (a javaSessionRoutes) selectJVM(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body struct {
		PID int `json:"pid"`
	}
	if !decodeJavaSession(w, r, &body) {
		return
	}
	if body.PID < 1 || body.PID > 2147483647 {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_PID")
		return
	}
	if a.withOperation(w, r, p, catalog.JavaSessionCreate, "选择 JVM", "", body.PID, func(s javaruntime.Session) (string, error) {
		err := a.orchestrator.Select(r.Context(), s.ID, p.Subject, body.PID)
		if err != nil {
			return "失败", err
		}
		return "成功", nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a javaSessionRoutes) command(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var request javaruntime.CommandRequest
	if !decodeJavaSession(w, r, &request) {
		return
	}
	command, err := javaruntime.BuildArthasCommand(request, false)
	if request.DurationSeconds != 0 || request.ThresholdMS != 0 || err != nil {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_COMMAND")
		return
	}
	var result javaruntime.CommandResult
	if a.withOperation(w, r, p, catalog.JavaSessionCommand, "执行命令", command, 0, func(s javaruntime.Session) (string, error) {
		var err error
		result, err = a.orchestrator.Execute(r.Context(), s.ID, p.Subject, request)
		if err != nil {
			return "失败", err
		}
		return "成功", nil
	}) {
		adminhttp.WriteJSON(w, result)
	}
}

func (a javaSessionRoutes) end(stop bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	action := "取消会话"
	if stop {
		action = "结束会话"
	}
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if a.withOperation(w, r, p, catalog.JavaSessionStop, action, "", 0, func(s javaruntime.Session) (string, error) {
			if stop {
				ctx := r.Context()
				if err := a.store.ReconcileJavaHeaps(ctx, s.ID); err != nil {
					return "失败", err
				}
				var collecting bool
				if err := a.store.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM java_heap_snapshots WHERE session_id=? AND state='collecting')", s.ID).Scan(&collecting); err != nil {
					return "失败", err
				}
				if collecting {
					return "拒绝", javaruntime.ErrSessionBusy
				}
			}
			_, err := a.orchestrator.End(r.Context(), s.ID, p.Subject, stop)
			if err != nil {
				return "失败", err
			}
			return "已受理", nil
		}) {
			w.WriteHeader(http.StatusAccepted)
		}
	}
}

func (a javaSessionRoutes) audit(ctx context.Context, s javaruntime.Session, action string) {
	a.admin.RecordOperation(ctx, s.CreatedBy, action, "高", s.Target.Cluster+"/"+s.Target.Namespace+"/"+s.Target.Pod+"/"+s.Target.Container+" · "+s.ID)
}

func decodeJavaSession(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		writeJavaSessionError(w, http.StatusUnsupportedMediaType, "JSON_REQUIRED")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !adminhttp.Decode(w, r, target) {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_JSON")
		return false
	}
	return true
}

func respondJavaSessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, javaruntime.ErrInvalidTTLOverride):
		writeJavaSessionError(w, 400, "INVALID_SESSION_REQUEST")
	case errors.Is(err, kubernetes.ErrJavaTargetChanged), errors.Is(err, kubernetes.ErrJavaTargetNotRunning):
		writeJavaSessionError(w, 409, "JAVA_TARGET_CHANGED")
	case errors.Is(err, javaruntime.ErrConsoleDenied):
		writeJavaSessionError(w, 403, "CONSOLE_COMMAND_DENIED")
	case errors.Is(err, javaruntime.ErrConsolePolicy):
		writeJavaSessionError(w, 400, "INVALID_CONSOLE_POLICY")
	case errors.Is(err, javaruntime.ErrInvalidCommand):
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_COMMAND")
	case errors.Is(err, javaruntime.ErrSessionForbidden):
		writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
	case errors.Is(err, identitystore.ErrJavaPolicyChanged):
		writeJavaSessionError(w, http.StatusConflict, "JAVA_RUNTIME_POLICY_CHANGED")
	case errors.Is(err, identitystore.ErrJavaPolicyDisabled):
		writeJavaSessionError(w, http.StatusConflict, "JAVA_RUNTIME_POLICY_DISABLED")
	case errors.Is(err, identitystore.ErrJavaScopeAtCapacity):
		writeJavaSessionError(w, http.StatusConflict, "JAVA_RUNTIME_SCOPE_CAPACITY")
	case errors.Is(err, identitystore.ErrJavaApprovalUnavailable):
		writeJavaSessionError(w, http.StatusConflict, "JAVA_APPROVAL_UNAVAILABLE")
	case errors.Is(err, identitystore.ErrJavaRuntimeSessionNotFound):
		writeJavaSessionError(w, http.StatusNotFound, "SESSION_NOT_FOUND")
	case errors.Is(err, javaruntime.ErrCandidateUnavailable):
		writeJavaSessionError(w, http.StatusConflict, "JVM_CANDIDATE_UNAVAILABLE")
	case errors.Is(err, javaruntime.ErrJVMCandidateChanged):
		writeJavaSessionError(w, http.StatusConflict, "JVM_CANDIDATE_CHANGED")
	case errors.Is(err, javaruntime.ErrSessionBusy), errors.Is(err, identitystore.ErrJavaRuntimeSessionConflict):
		writeJavaSessionError(w, http.StatusConflict, "SESSION_BUSY")
	case errors.Is(err, javaruntime.ErrInvalidTransition), errors.Is(err, javaruntime.ErrSessionExpired):
		writeJavaSessionError(w, http.StatusConflict, "SESSION_STATE_CONFLICT")
	default:
		writeJavaSessionError(w, http.StatusServiceUnavailable, "RUNTIME_UNAVAILABLE")
	}
}

func writeJavaSessionError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	adminhttp.WriteJSON(w, map[string]any{"error": map[string]string{"code": code, "message": http.StatusText(status)}})
}
