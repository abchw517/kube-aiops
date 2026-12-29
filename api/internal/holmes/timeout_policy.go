package holmes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// TimeoutPolicy is the global Holmes investigation policy. Seconds are explicit
// in the durable document and API. Business-specific deadlines may be shorter.
type TimeoutPolicy struct {
	SyncSeconds     int `json:"syncSeconds"`
	RCAModelSeconds int `json:"rcaModelSeconds"`
	RCATaskSeconds  int `json:"rcaTaskSeconds"`
	RCALeaseSeconds int `json:"rcaLeaseSeconds"`
	SlotWaitSeconds int `json:"slotWaitSeconds"`
	Concurrency     int `json:"concurrency"`
}

const (
	ChatTimeout           = 45 * time.Second
	RCAChatTimeout        = 120 * time.Second
	DefaultRCATaskTimeout = 150 * time.Second
	DefaultRCALease       = 180 * time.Second
	rcaSlotWait           = 10 * time.Second
	DefaultConcurrency    = 4
	// The installed Portal HTTPRoute and server write budget cover this maximum.
	MaxSyncSeconds = 120
)

func DefaultTimeoutPolicy() TimeoutPolicy {
	return TimeoutPolicy{
		SyncSeconds: int(ChatTimeout / time.Second), RCAModelSeconds: int(RCAChatTimeout / time.Second),
		RCATaskSeconds: int(DefaultRCATaskTimeout / time.Second), RCALeaseSeconds: int(DefaultRCALease / time.Second),
		SlotWaitSeconds: int(rcaSlotWait / time.Second), Concurrency: DefaultConcurrency,
	}
}

func (p TimeoutPolicy) Validate() error {
	if p.SyncSeconds < 5 || p.SyncSeconds > MaxSyncSeconds ||
		p.RCAModelSeconds < 15 || p.RCAModelSeconds > 600 ||
		p.RCATaskSeconds < 35 || p.RCATaskSeconds > 900 ||
		p.RCALeaseSeconds < 65 || p.RCALeaseSeconds > 1200 ||
		p.SlotWaitSeconds < 0 || p.SlotWaitSeconds > 60 ||
		p.Concurrency < 1 || p.Concurrency > 16 {
		return errors.New("参数超出允许范围")
	}
	if p.RCATaskSeconds < p.RCAModelSeconds+p.SlotWaitSeconds+20 {
		return errors.New("RCA 任务时限须至少为模型请求时限 + 并发等待时限 + 20 秒")
	}
	if p.RCALeaseSeconds < p.RCATaskSeconds+30 {
		return errors.New("RCA 租约须至少比任务时限长 30 秒")
	}
	return nil
}

func (p TimeoutPolicy) SyncTimeout() time.Duration { return time.Duration(p.SyncSeconds) * time.Second }
func (p TimeoutPolicy) ModelTimeout() time.Duration {
	return time.Duration(p.RCAModelSeconds) * time.Second
}
func (p TimeoutPolicy) TaskTimeout() time.Duration {
	return time.Duration(p.RCATaskSeconds) * time.Second
}
func (p TimeoutPolicy) LeaseTimeout() time.Duration {
	return time.Duration(p.RCALeaseSeconds) * time.Second
}
func (p TimeoutPolicy) SlotWait() time.Duration {
	return time.Duration(p.SlotWaitSeconds) * time.Second
}

const timeoutPolicyKind = "investigation-timeout"
const timeoutPolicyID = "global"

func LoadTimeoutPolicy(ctx context.Context, w *Workspace) (Entry[TimeoutPolicy], error) {
	if w == nil {
		return Entry[TimeoutPolicy]{ID: timeoutPolicyID, Data: DefaultTimeoutPolicy()}, nil
	}
	e, err := GetEntry[TimeoutPolicy](ctx, w, timeoutPolicyKind, timeoutPolicyID)
	if err != nil {
		return e, err
	}
	if e.Version == 0 {
		e.Data = DefaultTimeoutPolicy()
	}
	return e, e.Data.Validate()
}

type TimeoutAudit func(context.Context, *sql.Tx, string, string, string) error

// SaveTimeoutPolicy commits the optimistic revision and audit in the same transaction.
func SaveTimeoutPolicy(ctx context.Context, w *Workspace, version int, p TimeoutPolicy, actor string, audit TimeoutAudit) (Entry[TimeoutPolicy], error) {
	if w == nil || audit == nil || actor == "" {
		return Entry[TimeoutPolicy]{}, ErrUnavailable
	}
	if err := p.Validate(); err != nil {
		return Entry[TimeoutPolicy]{}, err
	}
	old, err := LoadTimeoutPolicy(ctx, w)
	if err != nil {
		return old, err
	}
	if old.Version != version {
		return old, ErrConflict
	}
	if old.Data == p {
		return old, nil
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return old, err
	}
	defer tx.Rollback()
	e := Entry[TimeoutPolicy]{ID: timeoutPolicyID, Version: version, Data: p}
	if err = saveEntry(ctx, tx, timeoutPolicyKind, e); err != nil {
		return old, err
	}
	// Only bounded numeric policy values are included in the audit.
	target := fmt.Sprintf("Holmes 调查策略 v%d → v%d · 同步/模型/任务/租约/等待(秒)/并发: %d/%d/%d/%d/%d/%d → %d/%d/%d/%d/%d/%d",
		old.Version, version+1, old.Data.SyncSeconds, old.Data.RCAModelSeconds, old.Data.RCATaskSeconds, old.Data.RCALeaseSeconds, old.Data.SlotWaitSeconds, old.Data.Concurrency,
		p.SyncSeconds, p.RCAModelSeconds, p.RCATaskSeconds, p.RCALeaseSeconds, p.SlotWaitSeconds, p.Concurrency)
	if err = audit(ctx, tx, actor, "timeout_policy_saved", target); err != nil {
		return old, err
	}
	if err = tx.Commit(); err != nil {
		return old, err
	}
	e.Version++
	return e, nil
}

type timeoutPolicyKey struct{}

// A claimed RCA job uses one immutable revision across admission, model and lease.
func WithTimeoutPolicy(ctx context.Context, e Entry[TimeoutPolicy]) context.Context {
	return context.WithValue(ctx, timeoutPolicyKey{}, e)
}
func EffectiveTimeoutPolicy(ctx context.Context) (Entry[TimeoutPolicy], error) {
	if e, ok := ctx.Value(timeoutPolicyKey{}).(Entry[TimeoutPolicy]); ok {
		return e, e.Data.Validate()
	}
	return LoadTimeoutPolicy(ctx, WorkspaceFrom(ctx))
}
