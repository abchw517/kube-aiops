package holmes

import (
	"context"
	"sync"
	"time"
)

// Single per-process shared limit. Lowering it drains active work without
// canceling it; new admissions always use the latest durable configuration.
type slotPool struct {
	mu      sync.Mutex
	inUse   int
	changed chan struct{}
}

var active = slotPool{changed: make(chan struct{})}

func (s *slotPool) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inUse--
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *slotPool) acquire(ctx context.Context, wait time.Duration) error {
	busy := &ChatError{Code: "HOLMES_CHAT_BUSY", Message: "Holmes 调查请求较多，请稍后重试。"}
	admission := ctx
	if wait > 0 {
		var cancel context.CancelFunc
		admission, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	expired := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if admission.Err() != nil {
			return busy
		}
		return nil
	}
	for {
		if err := expired(); err != nil {
			return err
		}
		// Do not hold the pool mutex during storage IO. The cap is read again
		// on every wakeup, and a lowering does not interrupt current holders.
		lookup, cancel := context.WithTimeout(admission, 2*time.Second)
		p, err := LoadTimeoutPolicy(lookup, WorkspaceFrom(ctx))
		cancel()
		if e := expired(); e != nil {
			return e
		}
		if err != nil {
			return err
		}
		s.mu.Lock()
		if err = expired(); err != nil {
			s.mu.Unlock()
			return err
		}
		if s.inUse < p.Data.Concurrency {
			s.inUse++
			s.mu.Unlock()
			return nil
		}
		changed := s.changed
		s.mu.Unlock()
		if wait <= 0 {
			return busy
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-admission.Done():
			timer.Stop()
			return expired()
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func acquireChatSlot(ctx context.Context, wait time.Duration) error { return active.acquire(ctx, wait) }
