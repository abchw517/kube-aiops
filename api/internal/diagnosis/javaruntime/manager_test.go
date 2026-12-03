package javaruntime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type memorySessionRepository struct {
	mu    sync.Mutex
	items map[string]Session
}

func newMemorySessionRepository() *memorySessionRepository {
	return &memorySessionRepository{items: make(map[string]Session)}
}
func (r *memorySessionRepository) CreateJavaRuntimeSession(_ context.Context, s Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[s.ID]; ok {
		return errors.New("duplicate session")
	}
	for _, existing := range r.items {
		if existing.Target.PodUID == s.Target.PodUID && existing.Target.Container == s.Target.Container &&
			existing.State != StateStopped && existing.State != StateFailed && existing.State != StateTimedOut && existing.State != StateCanceled && existing.State != StateStale {
			return errors.New("active target session exists")
		}
	}
	r.items[s.ID] = s
	return nil
}
func (r *memorySessionRepository) GetJavaRuntimeSession(_ context.Context, id, actor string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.items[id]
	if !ok || s.CreatedBy != actor {
		return Session{}, errors.New("not found")
	}
	return s, nil
}
func (r *memorySessionRepository) ListJavaRuntimeSessions(_ context.Context, actor string, limit int) ([]Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Session, 0)
	for _, s := range r.items {
		if s.CreatedBy == actor {
			out = append(out, s)
		}
	}
	return out, nil
}
func (r *memorySessionRepository) ExpireJavaRuntimeSessions(_ context.Context, now time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	for id, session := range r.items {
		if session.ExpiresAt.After(now) || session.State == StateStopped || session.State == StateFailed ||
			session.State == StateTimedOut || session.State == StateCanceled || session.State == StateStale {
			continue
		}
		session.State = StateTimedOut
		session.UpdatedAt = now
		session.ErrorCode = "SESSION_TTL_EXPIRED"
		session.ErrorMessage = "session expired"
		r.items[id] = session
		count++
	}
	return count, nil
}

func (r *memorySessionRepository) TransitionJavaRuntimeSession(_ context.Context, id, actor string, from, to State, at time.Time, code, message string) (Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.items[id]
	if !ok || s.CreatedBy != actor {
		return Session{}, errors.New("not found")
	}
	if s.State != from {
		return Session{}, errors.New("state conflict")
	}
	if !CanTransition(from, to) {
		return Session{}, ErrInvalidTransition
	}
	s.State, s.UpdatedAt, s.ErrorCode, s.ErrorMessage = to, at, code, message
	r.items[id] = s
	return s, nil
}

func TestManagerCreatesActorBoundSessionWithDefaultTTL(t *testing.T) {
	repo := newMemorySessionRepository()
	manager := NewManager(repo)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	target := Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	session, err := manager.Create(context.Background(), target, "alice", 0)
	if err != nil {
		t.Fatal(err)
	}
	if session.State != StateRequested || !session.ExpiresAt.Equal(now.Add(DefaultSessionTTL)) || session.CreatedBy != "alice" {
		t.Fatalf("unexpected session: %+v", session)
	}
	if _, err := manager.Get(context.Background(), session.ID, "bob"); err == nil {
		t.Fatal("session must not be readable by a different actor")
	}
}

func TestManagerRejectsInvalidTTLAndExpiredTransitions(t *testing.T) {
	repo := newMemorySessionRepository()
	manager := NewManager(repo)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	target := Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	if _, err := manager.Create(context.Background(), target, "alice", 31*time.Minute); err == nil {
		t.Fatal("TTL above the maximum must be rejected")
	}
	session, err := manager.Create(context.Background(), target, "alice", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := manager.Transition(context.Background(), session.ID, "alice", StateRequested, StateAuthorizing, "", ""); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expired session transition must be rejected: %v", err)
	}
}

func TestManagerRejectsRawCommandTemplates(t *testing.T) {
	if !errors.Is(ValidateCommand(CommandRequest{Template: "raw", ClassName: "java.lang.Runtime"}, false), ErrInvalidCommand) {
		t.Fatal("raw command must remain unavailable")
	}
}

func TestSanitizeSessionErrorRedactsCredentialsAndControls(t *testing.T) {
	message := "attach failed token=super-secret-value Authorization: Bearer abcdefghijklmnop\nretry"
	got := sanitizeSessionError(message)
	if strings.Contains(got, "super-secret-value") || strings.Contains(got, "abcdefghijklmnop") {
		t.Fatalf("session failure leaked a credential: %q", got)
	}
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("session failure contains control characters: %q", got)
	}
	if len(got) > 256 {
		t.Fatalf("session failure was not bounded: %d", len(got))
	}
}

func TestManagerExpiresStaleSessionBeforeReusingTarget(t *testing.T) {
	repo := newMemorySessionRepository()
	manager := NewManager(repo)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	manager.now = func() time.Time { return now }
	target := Target{Cluster: "prod", Namespace: "orders", Pod: "orders-0", PodUID: "pod-uid", Container: "app", ContainerID: "containerd://abc"}
	first, err := manager.Create(context.Background(), target, "alice", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	second, err := manager.Create(context.Background(), target, "bob", time.Minute)
	if err != nil {
		t.Fatalf("expired session must not block a new session: %v", err)
	}
	expired, err := manager.Get(context.Background(), first.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if expired.State != StateTimedOut || second.ID == first.ID {
		t.Fatalf("unexpected session lifecycle: expired=%+v second=%+v", expired, second)
	}
}
