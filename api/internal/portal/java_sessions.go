package portal

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const javaSessionsPath = "/api/v1/diagnostics/java/sessions"

var javaSessionID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type javaSessionRoutes struct {
	admin        *permissions.Admin
	orchestrator *javaruntime.Orchestrator
	manager      *javaruntime.Manager
	store        *identitystore.Store
	sessions     *identity.Sessions
}

type javaSessionView struct {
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
	return javaSessionView{ID: s.ID, DebugImage: s.DebugImage, ApprovalID: s.ApprovalID, Target: s.Target, State: s.State, CreatedAt: s.CreatedAt,
		UpdatedAt: s.UpdatedAt, ExpiresAt: s.ExpiresAt, ErrorCode: s.ErrorCode}
}

func registerJavaSessionRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, orchestrator *javaruntime.Orchestrator, store *identitystore.Store) {
	api := javaSessionRoutes{admin: admin, orchestrator: orchestrator, manager: javaruntime.NewManager(store), store: store, sessions: sessions}
	withRuntime := func(serve func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
		return api.withSession(func(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
			if api.orchestrator == nil {
				writeJavaSessionError(w, http.StatusServiceUnavailable, "RUNTIME_UNAVAILABLE")
				return
			}
			serve(w, r, actor)
		})
	}
	mux.HandleFunc("GET /api/v1/diagnostics/java/approvals", api.withSession(api.approvals))
	mux.HandleFunc("POST /api/v1/diagnostics/java/approvals", api.withSession(api.requestApproval))
	mux.HandleFunc("POST /api/v1/diagnostics/java/approvals/{id}/review", api.withSession(api.reviewApproval))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions", withRuntime(api.create))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions", api.withSession(api.list))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}", api.withSession(api.detail))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/status", api.withSession(api.status))
	mux.HandleFunc("GET /api/v1/diagnostics/java/sessions/{id}/evidence", api.withSession(api.evidence))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/investigate", withRuntime(api.investigate))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/select", withRuntime(api.selectJVM))
	mux.HandleFunc("POST /api/v1/diagnostics/java/sessions/{id}/commands", withRuntime(api.command))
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
	scope := authorization.NamespaceScope(t.Cluster, t.Namespace)
	for _, code := range []string{catalog.JavaRuntimeRead, operation} {
		legacy := authorization.Capability("")
		if code == catalog.JavaRuntimeRead {
			legacy = authorization.CapabilityResourcesRead
		}
		ok, err := a.admin.AuthorizeOperation(ctx, p, code, legacy, scope, false)
		if err != nil {
			return err
		}
		if !ok {
			return javaruntime.ErrSessionForbidden
		}
	}
	return nil
}

func (a javaSessionRoutes) create(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var request struct {
		Target     javaruntime.Target `json:"target"`
		TTLSeconds *int               `json:"ttlSeconds"`
		ApprovalID string             `json:"approvalId"`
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
	if err := a.authorize(r.Context(), p, request.Target, catalog.JavaSessionCreate); err != nil {
		respondJavaSessionError(w, err)
		return
	}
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
	if (javaApprovalRequired() || policy.RequireApproval || request.ApprovalID != "") && !javaSessionID.MatchString(request.ApprovalID) {
		respondJavaSessionError(w, identitystore.ErrJavaApprovalUnavailable)
		return
	}
	defaultTTL := time.Duration(policy.DefaultTTLMinutes) * time.Minute
	if ttl != 0 && (policy.Revision != 0 || request.ApprovalID != "") && ttl != defaultTTL {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_SESSION_REQUEST")
		return
	}
	if ttl == 0 {
		ttl = defaultTTL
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
	debugImage := image.SessionApprovalKey(policy.Revision)
	authorize := func(ctx context.Context) error {
		if err := a.admin.ValidateSession(ctx, p); err != nil {
			return javaruntime.ErrSessionForbidden
		}
		if err := a.authorize(ctx, p, request.Target, catalog.JavaSessionCreate); err != nil {
			return err
		}
		if request.ApprovalID != "" {
			return a.store.CheckJavaApproval(ctx, request.ApprovalID, p.Subject, request.Target, time.Now(), debugImage)
		}
		return nil
	}
	if err := authorize(r.Context()); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	s, err := a.orchestrator.CreatePinned(r.Context(), request.Target, p.Subject, ttl, image, authorize, request.ApprovalID)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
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
		err := a.authorize(r.Context(), p, s.Target, catalog.JavaSessionRead)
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
		err = a.authorize(r.Context(), p, s.Target, code)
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
		"canSelect":      configured && a.authorize(r.Context(), p, s.Target, catalog.JavaSessionCreate) == nil,
		"canEnd":         configured && a.authorize(r.Context(), p, s.Target, catalog.JavaSessionStop) == nil,
		"canInvestigate": configured && a.authorize(r.Context(), p, s.Target, catalog.JavaSessionInvestigate) == nil,
		"canCommand":     configured && a.authorize(r.Context(), p, s.Target, catalog.JavaSessionCommand) == nil,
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

func (a javaSessionRoutes) selectJVM(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, ok := a.load(w, r, p, catalog.JavaSessionCreate)
	if !ok {
		return
	}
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
	if err := a.orchestrator.Select(r.Context(), s.ID, p.Subject, body.PID); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	a.audit(r.Context(), s, "选择 Java 诊断进程")
	w.WriteHeader(http.StatusNoContent)
}

func (a javaSessionRoutes) command(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, ok := a.load(w, r, p, catalog.JavaSessionCommand)
	if !ok {
		return
	}
	var request javaruntime.CommandRequest
	if !decodeJavaSession(w, r, &request) {
		return
	}
	if request.DurationSeconds != 0 || request.ThresholdMS != 0 || javaruntime.ValidateCommand(request, false) != nil {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_COMMAND")
		return
	}
	a.audit(r.Context(), s, "请求 Java 诊断模板 "+request.Template)
	result, err := a.orchestrator.Execute(r.Context(), s.ID, p.Subject, request)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, result)
}

func (a javaSessionRoutes) end(stop bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		s, ok := a.load(w, r, p, catalog.JavaSessionStop)
		if !ok {
			return
		}
		if _, err := a.orchestrator.End(r.Context(), s.ID, p.Subject, stop); err != nil {
			respondJavaSessionError(w, err)
			return
		}
		action := "取消 Java 运行时会话"
		if stop {
			action = "停止 Java 运行时会话"
		}
		a.audit(r.Context(), s, action)
		w.WriteHeader(http.StatusAccepted)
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
