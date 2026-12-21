package javaruntime

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

var (
	ErrSessionBusy          = errors.New("Java runtime session is busy")
	ErrCandidateUnavailable = errors.New("select a JVM from the current discovery results")
	ErrSessionForbidden     = errors.New("Java runtime session authorization was revoked")
)

const (
	arthasAttachTimeout   = 2 * time.Minute
	sessionCleanupTimeout = 45 * time.Second
)

type Runtime interface {
	Verify(context.Context, Session) error
	Inject(context.Context, Session) error
	Discover(context.Context, Session) ([]JVMCandidate, error)
	Attach(context.Context, Session, JVMCandidate) error
	Execute(context.Context, Session, JVMCandidate, CommandRequest) (string, error)
	CleanupAgent(context.Context, Session) error
	ExitDebugContainer(context.Context, Session) error
}

type OrchestratorRepository interface {
	JavaConsolePolicy(context.Context, string, string) (ConsolePolicy, error)
	SessionRepository
	ListUnfinishedJavaRuntimeSessions(context.Context) ([]Session, error)
	RecordJavaRuntimeSelection(context.Context, string, string, JVMCandidate) error
	RecordJavaRuntimeAgentCleanup(context.Context, string, string) error
	SaveJavaRuntimeEvidence(context.Context, string, Evidence) error
}

type SessionStatus struct {
	Session    Session        `json:"session"`
	Candidates []JVMCandidate `json:"candidates"`
}

type sessionWorker struct {
	runtime    Runtime
	ctx        context.Context
	cancel     context.CancelCauseFunc
	selectPID  chan JVMCandidate
	mu         sync.Mutex
	candidates []JVMCandidate
	selected   JVMCandidate
	command    sync.Mutex
}

type Orchestrator struct {
	ResolveAdmission     func(context.Context, Target) (Runtime, *ExecutorBinding)
	ResolveRecovery      func(context.Context, Session) Runtime
	ResolveImage         func(context.Context, Target) (*ImageSelection, error)
	AdmissionBlocker     func(Target) string
	RecoveryOnly         bool // Set before Run to permit recovery without admitting new sessions.
	RequireAuthenticated bool // Pin the authenticated protocol for new sessions only.
	manager              *Manager
	repository           OrchestratorRepository
	resolve              func(Target) Runtime
	audit                func(context.Context, Session)
	ctx                  context.Context
	mu                   sync.Mutex
	workers              map[string]*sessionWorker
	workerGroup          sync.WaitGroup
}

func NewOrchestrator(ctx context.Context, repository OrchestratorRepository, resolve func(Target) Runtime, audit func(context.Context, Session)) *Orchestrator {
	return &Orchestrator{
		manager: NewManager(repository), repository: repository, resolve: resolve, audit: audit,
		ctx: ctx, workers: make(map[string]*sessionWorker),
	}
}

func (o *Orchestrator) Configured(target Target) bool {
	if o == nil || o.ctx.Err() != nil {
		return false
	}
	runtime, _ := o.admissionRuntime(o.ctx, target)
	return runtime != nil
}

func (o *Orchestrator) Available(target Target) bool {
	return o.Configured(target) && !o.RecoveryOnly && o.ScopeBlocker(target) == ""
}

func (o *Orchestrator) admissionRuntime(ctx context.Context, target Target) (Runtime, *ExecutorBinding) {
	if o.ResolveAdmission != nil {
		return o.ResolveAdmission(ctx, target)
	}
	return o.resolve(target), nil
}

func (o *Orchestrator) executorCurrent(ctx context.Context, session Session) bool {
	if session.Executor == nil {
		return true
	}
	runtime, binding := o.admissionRuntime(ctx, session.Target)
	return runtime != nil && binding != nil && *binding == *session.Executor
}

func (o *Orchestrator) ScopeBlocker(target Target) string {
	if o == nil || o.AdmissionBlocker == nil {
		return ""
	}
	return o.AdmissionBlocker(target)
}

func (o *Orchestrator) Create(ctx context.Context, target Target, actor string, ttl time.Duration, authorize func(context.Context) error, approvalID ...string) (Session, error) {
	if !o.Available(target) {
		return Session{}, ErrRuntimeUnavailable
	}
	var image *ImageSelection
	if o.ResolveImage != nil {
		var err error
		image, err = o.ResolveImage(ctx, target)
		if err != nil {
			return Session{}, err
		}
	}
	return o.CreatePinned(ctx, target, actor, ttl, image, authorize, approvalID...)
}

func (o *Orchestrator) CreatePinned(ctx context.Context, target Target, actor string, ttl time.Duration, image *ImageSelection, authorize func(context.Context) error, approvalID ...string) (Session, error) {
	if o == nil || o.RecoveryOnly || o.ScopeBlocker(target) != "" {
		return Session{}, ErrRuntimeUnavailable
	}
	runtime, binding := o.admissionRuntime(ctx, target)
	if runtime == nil {
		return Session{}, ErrRuntimeUnavailable
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ctx.Err() != nil {
		return Session{}, ErrRuntimeUnavailable
	}
	if len(o.workers) >= MaxActiveSessions {
		return Session{}, ErrSessionBusy
	}
	session, err := o.manager.create(ctx, target, actor, ttl, image, binding, o.RequireAuthenticated, approvalID...)
	if err != nil {
		return Session{}, err
	}
	workerCtx, cancel := context.WithCancelCause(o.ctx)
	worker := &sessionWorker{runtime: runtime, ctx: workerCtx, cancel: cancel, selectPID: make(chan JVMCandidate, 1)}
	o.workers[session.ID] = worker
	o.workerGroup.Add(1)
	go o.run(session, worker, authorize)
	return session, nil
}

func (o *Orchestrator) Get(ctx context.Context, id, actor string) (Session, error) {
	return o.manager.Get(ctx, id, actor)
}

func (o *Orchestrator) List(ctx context.Context, actor string, limit int) ([]Session, error) {
	return o.manager.List(ctx, actor, limit)
}

// HasSessionWorker reports whether this process can cancel or stop the session.
func (o *Orchestrator) HasSessionWorker(id string) bool {
	return o != nil && o.worker(id) != nil
}

func (o *Orchestrator) worker(id string) *sessionWorker {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.workers[id]
}

func (o *Orchestrator) Status(ctx context.Context, id, actor string) (SessionStatus, error) {
	session, err := o.Get(ctx, id, actor)
	status := SessionStatus{Session: session, Candidates: []JVMCandidate{}}
	if err != nil || session.State != StateDiscoveringPID {
		return status, err
	}
	if worker := o.worker(id); worker != nil {
		worker.mu.Lock()
		defer worker.mu.Unlock()
		if worker.selected.PID == 0 {
			status.Candidates = append(status.Candidates, worker.candidates...)
		}
	}
	return status, nil
}

func (o *Orchestrator) Select(ctx context.Context, id, actor string, pid int) error {
	worker := o.worker(id)
	if worker == nil {
		return ErrInvalidTransition
	}
	worker.mu.Lock()
	defer worker.mu.Unlock()
	session, err := o.Get(ctx, id, actor)
	if err != nil {
		return err
	}
	if session.State != StateDiscoveringPID || !session.ExpiresAt.After(time.Now()) || worker.ctx.Err() != nil {
		return ErrInvalidTransition
	}
	if worker.selected.PID != 0 {
		if worker.selected.PID == pid {
			return nil
		}
		return ErrInvalidTransition
	}
	for _, candidate := range worker.candidates {
		if candidate.PID == pid {
			worker.selected = candidate
			worker.selectPID <- candidate
			return nil
		}
	}
	return ErrCandidateUnavailable
}

var (
	errCanceled = errors.New("session canceled")
	errStopped  = errors.New("session stopped")
)

func (o *Orchestrator) End(ctx context.Context, id, actor string, stop bool) (Session, error) {
	worker := o.worker(id)
	if worker != nil {
		worker.mu.Lock()
		defer worker.mu.Unlock()
	}
	session, err := o.Get(ctx, id, actor)
	if err != nil {
		return Session{}, err
	}
	if session.State == StateStopping || session.State.Terminal() {
		return session, nil
	}
	if stop != (session.State == StateActive) {
		return Session{}, ErrInvalidTransition
	}
	if worker == nil {
		// A restarted process reconciles the persisted session through Run.
		return Session{}, ErrSessionBusy
	}
	if stop {
		worker.cancel(errStopped)
	} else {
		worker.cancel(errCanceled)
	}
	return session, nil
}

func (o *Orchestrator) Execute(ctx context.Context, id, actor string, request CommandRequest) (CommandResult, error) {
	if err := ValidateCommand(request, false); err != nil {
		return CommandResult{}, err
	}
	var result CommandResult
	err := o.withActiveCommand(ctx, id, actor, 35*time.Second, func(ctx context.Context, session Session, worker *sessionWorker, selected JVMCandidate) error {
		output, err := worker.runtime.Execute(ctx, session, selected, request)
		if err != nil {
			return err
		}
		result = CommandResult{Output: output}
		if request.Template != JVMInfoTemplate {
			return nil
		}
		evidence, err := newJVMInfoEvidence(session, selected.PID, output, time.Now())
		switch {
		case err != nil:
			result.EvidenceStatus = "unavailable"
		case evidence.ID == "":
			result.EvidenceStatus = "no_observations"
		case o.repository.SaveJavaRuntimeEvidence(ctx, actor, evidence) != nil:
			result.EvidenceStatus = "unavailable"
		default:
			result.EvidenceID, result.EvidenceStatus = evidence.ID, "saved"
		}
		return nil
	})
	return result, err
}

func (o *Orchestrator) withActiveCommand(ctx context.Context, id, actor string, limit time.Duration, run func(context.Context, Session, *sessionWorker, JVMCandidate) error) error {
	session, err := o.Get(ctx, id, actor)
	if err != nil {
		return err
	}
	worker := o.worker(id)
	if session.State != StateActive || !session.ExpiresAt.After(time.Now()) || worker == nil || worker.runtime == nil {
		return ErrInvalidTransition
	}
	if !o.executorCurrent(ctx, session) {
		worker.cancel(errStopped)
		return ErrInvalidTransition
	}
	if !worker.command.TryLock() {
		return ErrSessionBusy
	}
	defer worker.command.Unlock()
	ctx, cancel := context.WithTimeout(ctx, min(time.Until(session.ExpiresAt), limit))
	defer cancel()
	unregister := context.AfterFunc(worker.ctx, cancel)
	defer unregister()
	if worker.ctx.Err() != nil {
		return ErrInvalidTransition
	}
	worker.mu.Lock()
	selected := worker.selected
	worker.mu.Unlock()
	return run(ctx, session, worker, selected)
}

func (o *Orchestrator) run(session Session, worker *sessionWorker, authorize func(context.Context) error) {
	defer o.workerGroup.Done()
	defer o.removeWorker(session.ID)
	defer worker.cancel(nil)
	ctx, cancel := context.WithDeadline(worker.ctx, session.ExpiresAt)
	defer cancel()
	runtime := worker.runtime
	code, err := o.start(ctx, &session, worker, runtime, authorize)
	if err != nil && ctx.Err() == nil {
		slog.Warn("Java runtime session startup failed", "session", session.ID, "stage", code, "error", sanitizeSessionError(err.Error()))
	}
	if err == nil {
		<-ctx.Done()
		err = ctx.Err()
	}
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	worker.command.Lock()
	defer worker.command.Unlock()
	cleanupCtx, release := context.WithTimeout(context.WithoutCancel(o.ctx), sessionCleanupTimeout)
	defer release()
	if err := o.finish(cleanupCtx, session, runtime, code, err); err != nil {
		slog.Warn("Java runtime session cleanup pending", "session", session.ID, "error", err)
	}
}

func (o *Orchestrator) start(ctx context.Context, session *Session, worker *sessionWorker, runtime Runtime, authorize func(context.Context) error) (string, error) {
	step := func(next State) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := o.manager.Transition(ctx, session.ID, session.CreatedBy, session.State, next, "", "")
		if err == nil {
			*session = current
		}
		return err
	}
	if err := step(StateAuthorizing); err != nil {
		return "SESSION_AUTHORIZATION_FAILED", err
	}
	if runtime == nil || authorize == nil {
		return "RUNTIME_UNAVAILABLE", ErrRuntimeUnavailable
	}
	if err := authorize(ctx); err != nil {
		return "SESSION_AUTHORIZATION_FAILED", err
	}
	if !o.executorCurrent(ctx, *session) {
		return "RUNTIME_UNAVAILABLE", ErrRuntimeUnavailable
	}
	if err := runtime.Verify(ctx, *session); err != nil {
		return "TARGET_VERIFICATION_FAILED", err
	}
	if err := step(StateInjecting); err != nil {
		return "SESSION_TRANSITION_FAILED", err
	}
	if err := runtime.Inject(ctx, *session); err != nil {
		var denied *kubernetes.APIError
		if errors.As(err, &denied) && denied.StatusCode == http.StatusForbidden {
			return "DEBUG_CONTAINER_INJECTION_DENIED", err
		}
		return "DEBUG_CONTAINER_INJECTION_FAILED", err
	}
	if err := step(StateDiscoveringPID); err != nil {
		return "SESSION_TRANSITION_FAILED", err
	}
	candidates, err := runtime.Discover(ctx, *session)
	if errors.Is(err, kubernetes.ErrJavaDebugImagePull) {
		return "DEBUG_IMAGE_PULL_FAILED", err
	}
	if err != nil {
		return "JVM_DISCOVERY_FAILED", err
	}
	if len(candidates) == 0 {
		return "JVM_NOT_FOUND", ErrCandidateUnavailable
	}
	worker.mu.Lock()
	worker.candidates = candidates
	worker.mu.Unlock()
	var selected JVMCandidate
	select {
	case selected = <-worker.selectPID:
	case <-ctx.Done():
		return "JVM_SELECTION_INTERRUPTED", ctx.Err()
	}
	if err := authorize(ctx); err != nil {
		return "SESSION_AUTHORIZATION_FAILED", err
	}
	if !o.executorCurrent(ctx, *session) {
		return "RUNTIME_UNAVAILABLE", ErrRuntimeUnavailable
	}
	if err := step(StateAttaching); err != nil {
		return "SESSION_TRANSITION_FAILED", err
	}
	if err := o.repository.RecordJavaRuntimeSelection(ctx, session.ID, session.CreatedBy, selected); err != nil {
		return "SESSION_TRANSITION_FAILED", err
	}
	// Let the bounded attach call settle before stop runs against the same port.
	attachCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), min(time.Until(session.ExpiresAt), arthasAttachTimeout))
	defer cancel()
	if err := runtime.Attach(attachCtx, *session, selected); err != nil {
		if errors.Is(err, kubernetes.ErrJavaArthasRunnerMissing) {
			return "ARTHAS_RUNNER_MISSING", err
		}
		return "ARTHAS_ATTACH_FAILED", err
	}
	if err := step(StateReady); err != nil {
		return "SESSION_TRANSITION_FAILED", err
	}
	worker.mu.Lock()
	defer worker.mu.Unlock()
	return "SESSION_TRANSITION_FAILED", step(StateActive)
}

func (o *Orchestrator) finish(ctx context.Context, session Session, runtime Runtime, code string, cause error) error {
	current, err := o.repository.GetJavaRuntimeSession(ctx, session.ID, session.CreatedBy)
	if err != nil || current.State.Terminal() {
		return err
	}
	outcome := StateFailed
	switch {
	case errors.Is(cause, errCanceled):
		outcome, code = StateCanceled, "SESSION_CANCELED"
	case errors.Is(cause, errStopped):
		outcome, code = StateStopped, "SESSION_STOPPED"
	case errors.Is(cause, ErrSessionExpired), !current.ExpiresAt.After(time.Now()):
		outcome, code = StateTimedOut, "SESSION_TTL_EXPIRED"
	case errors.Is(cause, context.Canceled):
		outcome, code = StateStale, "SESSION_INTERRUPTED"
	}
	if current.State != StateRequested && current.State != StateAuthorizing {
		if current.State != StateStopping {
			current, err = o.manager.Transition(ctx, current.ID, current.CreatedBy, current.State, StateStopping, code, "")
			if err != nil {
				return err
			}
		}
		if runtime == nil {
			return ErrRuntimeUnavailable
		}
		if !current.AgentCleaned {
			if err := runtime.CleanupAgent(ctx, current); err != nil {
				return err
			}
			if err := o.repository.RecordJavaRuntimeAgentCleanup(ctx, current.ID, current.CreatedBy); err != nil {
				return err
			}
			current.AgentCleaned = true
		}
		if err := runtime.ExitDebugContainer(ctx, current); err != nil {
			return err
		}
		switch current.ErrorCode {
		case "SESSION_STOPPED":
			outcome = StateStopped
		case "SESSION_CANCELED":
			outcome = StateCanceled
		case "SESSION_TTL_EXPIRED":
			outcome = StateTimedOut
		case "SESSION_INTERRUPTED":
			outcome = StateStale
		default:
			outcome = StateFailed
		}
		code = current.ErrorCode
	} else if outcome == StateStale {
		outcome = StateCanceled
	}
	message := ""
	if outcome == StateFailed || outcome == StateTimedOut {
		message = "Java runtime session could not complete"
	}
	finished, err := o.manager.Transition(ctx, current.ID, current.CreatedBy, current.State, outcome, code, message)
	if err == nil && o.audit != nil {
		o.audit(ctx, finished)
	}
	return err
}

func (o *Orchestrator) removeWorker(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.workers, id)
}

// Run reconciles orphaned sessions left by a process restart and retries failed
// cleanup. The launcher owns the exclusive worker lock for this database.
func (o *Orchestrator) Run() {
	defer func() {
		o.mu.Lock()
		o.mu.Unlock()
		o.workerGroup.Wait()
	}()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for o.ctx.Err() == nil {
		o.reconcile()
		select {
		case <-o.ctx.Done():
		case <-ticker.C:
		}
	}
}

func (o *Orchestrator) reconcile() {
	sessions, err := o.repository.ListUnfinishedJavaRuntimeSessions(o.ctx)
	if err != nil {
		if o.ctx.Err() == nil {
			slog.Warn("cannot reconcile Java runtime sessions", "error", err)
		}
		return
	}
	for _, session := range sessions {
		if o.ctx.Err() != nil {
			return
		}
		if o.worker(session.ID) != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(o.ctx, sessionCleanupTimeout)
		var runtime Runtime
		if session.Executor == nil {
			runtime = o.resolve(session.Target)
		} else if o.ResolveRecovery != nil {
			runtime = o.ResolveRecovery(ctx, session)
		}
		err := o.finish(ctx, session, runtime, "SESSION_INTERRUPTED", context.Canceled)
		cancel()
		if err != nil {
			slog.Warn("Java runtime session recovery pending", "session", session.ID, "error", err)
		}
	}
}
