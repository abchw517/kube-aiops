package javaruntime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

var ErrDiscoveryOutputLimit = errors.New("JVM discovery output limit exceeded")
var ErrDiscoveryFailed = errors.New("JVM discovery execution failed")

// DiscoveryTransport is an internal adapter for the fixed discovery operation.
// Implementations must verify the target and the session-owned debug container,
// respect context cancellation, and return an error on nonzero remote exit.
type DiscoveryTransport interface {
	DiscoverJVM(context.Context, Target, string, io.Writer, io.Writer) error
}

type boundedDiscoveryWriter struct {
	buffer bytes.Buffer
	limit  int
	failed bool
}

func (w *boundedDiscoveryWriter) Write(p []byte) (int, error) {
	if w.failed || len(p) > w.limit-w.buffer.Len() {
		w.failed = true
		return 0, ErrDiscoveryOutputLimit
	}
	return w.buffer.Write(p)
}

// DiscoverCandidates executes only the fixed discovery operation. It does not
// authorize Attach, select a PID, or confirm container ownership.
func DiscoverCandidates(ctx context.Context, transport DiscoveryTransport, session Session, debugContainer string, now time.Time) ([]JVMCandidate, error) {
	if transport == nil {
		return nil, ErrRuntimeUnavailable
	}
	if err := ValidateTarget(session.Target); err != nil {
		return nil, err
	}
	if (session.State != StateDiscoveringPID && session.State != StateAttaching) || session.ID == "" || session.CreatedBy == "" || debugContainer != "arthas-"+session.ID {
		return nil, ErrDiscoveryFailed
	}
	remaining := session.ExpiresAt.Sub(now)
	if remaining <= 0 {
		return nil, ErrSessionExpired
	}
	if remaining > 15*time.Second {
		remaining = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	stdout := &boundedDiscoveryWriter{limit: MaxDiscoveryBytes}
	stderr := &boundedDiscoveryWriter{limit: 4096}
	err := transport.DiscoverJVM(ctx, session.Target, debugContainer, stdout, stderr)
	if stdout.failed || stderr.failed {
		return nil, ErrDiscoveryOutputLimit
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDiscoveryFailed, err)
	}
	return ParseJVMDiscovery(stdout.buffer.String())
}
