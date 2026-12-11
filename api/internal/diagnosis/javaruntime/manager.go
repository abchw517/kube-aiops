package javaruntime

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

var ErrSessionExpired = errors.New("Java runtime session has expired")

type SessionRepository interface {
	CreateJavaRuntimeSession(context.Context, Session) error
	GetJavaRuntimeSession(context.Context, string, string) (Session, error)
	ListJavaRuntimeSessions(context.Context, string, int) ([]Session, error)
	TransitionJavaRuntimeSession(context.Context, string, string, State, State, time.Time, string, string) (Session, error)
	ExpireJavaRuntimeSessions(context.Context, time.Time) (int64, error)
}

// Manager owns session lifecycle metadata. Runtime side effects are deliberately
// delegated to a separately configured executor and are not performed here.
type Manager struct {
	repository SessionRepository
	now        func() time.Time
	mu         sync.Mutex
}

func NewManager(repository SessionRepository) *Manager {
	return &Manager{repository: repository, now: time.Now}
}

func (m *Manager) Create(ctx context.Context, target Target, actor string, ttl time.Duration, approvalID ...string) (Session, error) {
	return m.create(ctx, target, actor, ttl, nil, nil, false, approvalID...)
}

type sessionBusinessScopeKey struct{}

// WithSessionBusinessScope pins the authorized business bindings used by Portal.
func WithSessionBusinessScope(ctx context.Context, bindings []string) context.Context {
	return context.WithValue(ctx, sessionBusinessScopeKey{}, bindings)
}

func (m *Manager) create(ctx context.Context, target Target, actor string, ttl time.Duration, debugImage *ImageSelection, executor *ExecutorBinding, authenticated bool, approvalID ...string) (Session, error) {
	if m == nil || m.repository == nil {
		return Session{}, errors.New("Java runtime session repository is not configured")
	}
	if _, err := m.SweepExpired(ctx); err != nil {
		return Session{}, err
	}
	if err := ValidateTarget(target); err != nil {
		return Session{}, err
	}
	if actor == "" || len(actor) > 256 || strings.ContainsAny(actor, "\r\n\x00") {
		return Session{}, errors.New("invalid Java runtime session actor")
	}
	if err := ValidateTTL(ttl); err != nil {
		return Session{}, err
	}
	if ttl == 0 {
		ttl = DefaultSessionTTL
	}
	var idBytes [16]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return Session{}, err
	}
	now := m.now().UTC()
	telnetPort := 30000 + int(binary.BigEndian.Uint16(idBytes[14:])%10000)
	session := Session{
		ID: hex.EncodeToString(idBytes[:]), Target: target, State: StateRequested, DebugImage: debugImage, Executor: executor, Authenticated: authenticated,
		CreatedBy: actor, CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(ttl), TelnetPort: telnetPort,
	}
	if admission, ok := SessionTTLFromContext(ctx); ok {
		session.TTLPolicy = &admission.Rule
	}
	session.BusinessScope, _ = ctx.Value(sessionBusinessScopeKey{}).([]string)
	if len(approvalID) > 0 {
		session.ApprovalID = approvalID[0]
	}
	if err := m.repository.CreateJavaRuntimeSession(ctx, session); err != nil {
		return Session{}, err
	}
	return session, nil
}

func (m *Manager) Get(ctx context.Context, id, actor string) (Session, error) {
	if m == nil || m.repository == nil {
		return Session{}, errors.New("Java runtime session repository is not configured")
	}
	if _, err := m.SweepExpired(ctx); err != nil {
		return Session{}, err
	}
	return m.repository.GetJavaRuntimeSession(ctx, id, actor)
}

func (m *Manager) List(ctx context.Context, actor string, limit int) ([]Session, error) {
	if m == nil || m.repository == nil {
		return nil, errors.New("Java runtime session repository is not configured")
	}
	if _, err := m.SweepExpired(ctx); err != nil {
		return nil, err
	}
	return m.repository.ListJavaRuntimeSessions(ctx, actor, limit)
}

func (m *Manager) SweepExpired(ctx context.Context) (int64, error) {
	if m == nil || m.repository == nil {
		return 0, errors.New("Java runtime session repository is not configured")
	}
	return m.repository.ExpireJavaRuntimeSessions(ctx, m.now().UTC())
}

func (m *Manager) Transition(ctx context.Context, id, actor string, from, to State, errorCode, errorMessage string) (Session, error) {
	if m == nil || m.repository == nil {
		return Session{}, errors.New("Java runtime session repository is not configured")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now().UTC()
	current, err := m.repository.GetJavaRuntimeSession(ctx, id, actor)
	if err != nil {
		return Session{}, err
	}
	expiringBeforeInjection := to == StateTimedOut && (from == StateRequested || from == StateAuthorizing)
	if !current.ExpiresAt.After(now) && from != StateStopping && to != StateStopping && !expiringBeforeInjection {
		return Session{}, ErrSessionExpired
	}
	if to == StateFailed || to == StateTimedOut {
		errorMessage = sanitizeSessionError(errorMessage)
	}
	return m.repository.TransitionJavaRuntimeSession(ctx, id, actor, from, to, now, errorCode, errorMessage)
}

func sanitizeSessionError(message string) string {
	message = sanitizer.WikiText(message, 256)
	message = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, message)
	message = strings.TrimSpace(message)
	if message == "" {
		return "runtime operation failed"
	}
	return message
}
