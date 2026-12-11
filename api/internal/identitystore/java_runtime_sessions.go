package identitystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrJavaRuntimeSessionNotFound = errors.New("Java runtime session not found")
	ErrJavaRuntimeSessionConflict = errors.New("Java runtime session state conflict")
)

// CreateJavaRuntimeSession persists a session before any runtime side effect is attempted.
func (s *Store) CreateJavaRuntimeSession(ctx context.Context, session javaruntime.Session) error {
	if session.ID == "" || len(session.ID) > 128 || strings.ContainsAny(session.ID, "\r\n\x00") ||
		session.CreatedBy == "" || len(session.CreatedBy) > 256 || strings.ContainsAny(session.CreatedBy, "\r\n\x00") ||
		session.State != javaruntime.StateRequested || session.TelnetPort < 30000 || session.TelnetPort > 39999 || session.CreatedAt.IsZero() || session.UpdatedAt.IsZero() ||
		!session.ExpiresAt.After(session.CreatedAt) {
		return errors.New("invalid Java runtime session")
	}
	if err := javaruntime.ValidateTarget(session.Target); err != nil {
		return fmt.Errorf("invalid Java runtime target: %w", err)
	}
	if err := javaruntime.ValidateTTL(session.ExpiresAt.Sub(session.CreatedAt)); err != nil {
		return fmt.Errorf("invalid Java runtime session TTL: %w", err)
	}
	document, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("encode Java runtime session: %w", err)
	}
	target, err := json.Marshal(session.Target)
	if err != nil {
		return err
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := readJavaRuntimePolicy(ctx, tx, session.Target.Cluster, session.Target.Namespace)
	if err != nil {
		return err
	}
	if !policy.Enabled {
		return ErrJavaPolicyDisabled
	}
	if policy.RequireApproval && session.ApprovalID == "" {
		return ErrJavaApprovalUnavailable
	}
	if admission, ok := javaruntime.SessionTTLFromContext(ctx); ok {
		rules, err := readEffectiveJavaTTL(ctx, tx, session.Target, admission.Scope, policy)
		if err != nil {
			return err
		}
		if session.TTLPolicy == nil || rules[0] != *session.TTLPolicy ||
			session.ExpiresAt.Sub(session.CreatedAt) != time.Duration(rules[0].Minutes)*time.Minute {
			return ErrJavaPolicyChanged
		}
	} else if policy.Revision != 0 && session.ExpiresAt.Sub(session.CreatedAt) != time.Duration(policy.DefaultTTLMinutes)*time.Minute {
		return ErrJavaPolicyChanged
	}
	if policy.Revision != 0 {
		var active int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM java_runtime_sessions WHERE cluster=? AND namespace=?
			AND state NOT IN ('STOPPED','FAILED','TIMED_OUT','CANCELED','STALE')`, session.Target.Cluster, session.Target.Namespace).Scan(&active)
		if err != nil {
			return err
		}
		if active >= policy.MaxActive {
			return ErrJavaScopeAtCapacity
		}
	}
	debugImage := session.DebugImage.SessionApprovalKey(policy.Revision)
	result, err := tx.ExecContext(ctx, `INSERT INTO java_runtime_sessions
		(id, actor, cluster, namespace, pod_uid, container, state, telnet_port, created_at, expires_at, updated_at, document)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
        WHERE ? = '' OR EXISTS (SELECT 1 FROM java_runtime_approvals
          WHERE id=? AND requester=? AND target=? AND state='APPROVED' AND expires_at>?
          AND COALESCE((SELECT image FROM java_runtime_approval_images WHERE approval_id=java_runtime_approvals.id),'')=?)`,
		session.ID, session.CreatedBy, session.Target.Cluster, session.Target.Namespace,
		session.Target.PodUID, session.Target.Container, string(session.State), session.TelnetPort,
		session.CreatedAt.UnixMilli(), session.ExpiresAt.UnixMilli(), session.UpdatedAt.UnixMilli(), string(document),
		session.ApprovalID, session.ApprovalID, session.CreatedBy, string(target), session.CreatedAt.UnixMilli(), debugImage)
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return ErrJavaRuntimeSessionConflict
	}
	if err != nil {
		return fmt.Errorf("create Java runtime session: %w", err)
	}
	if err := javaApprovalAffected(result); err != nil {
		return err
	}
	return tx.Commit()
}

// GetJavaRuntimeSession scopes every read to the authenticated actor.
func (s *Store) GetJavaRuntimeSession(ctx context.Context, id, actor string) (javaruntime.Session, error) {
	var document string
	err := s.QueryRowContext(ctx, "SELECT document FROM java_runtime_sessions WHERE id=? AND actor=?", id, actor).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return javaruntime.Session{}, ErrJavaRuntimeSessionNotFound
	}
	if err != nil {
		return javaruntime.Session{}, err
	}
	var session javaruntime.Session
	if err := json.Unmarshal([]byte(document), &session); err != nil {
		return javaruntime.Session{}, fmt.Errorf("decode Java runtime session: %w", err)
	}
	return session, nil
}

// ListJavaRuntimeSessions returns only sessions owned by actor, newest first.
func (s *Store) ListJavaRuntimeSessions(ctx context.Context, actor string, limit int) ([]javaruntime.Session, error) {
	if actor == "" || limit < 1 || limit > 100 {
		return nil, errors.New("invalid Java runtime session list query")
	}
	rows, err := s.QueryContext(ctx, "SELECT document FROM java_runtime_sessions WHERE actor=? ORDER BY created_at DESC, id DESC LIMIT ?", actor, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]javaruntime.Session, 0)
	for rows.Next() {
		var document string
		if err := rows.Scan(&document); err != nil {
			return nil, err
		}
		var session javaruntime.Session
		if err := json.Unmarshal([]byte(document), &session); err != nil {
			return nil, fmt.Errorf("decode Java runtime session: %w", err)
		}
		result = append(result, session)
	}
	return result, rows.Err()
}

// TransitionJavaRuntimeSession performs an actor-scoped compare-and-swap transition.
func (s *Store) TransitionJavaRuntimeSession(ctx context.Context, id, actor string, from, to javaruntime.State, updatedAt time.Time, errorCode, errorMessage string) (javaruntime.Session, error) {
	if !javaruntime.CanTransition(from, to) {
		return javaruntime.Session{}, javaruntime.ErrInvalidTransition
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return javaruntime.Session{}, err
	}
	defer tx.Rollback()

	var document string
	if err := tx.QueryRowContext(ctx, "SELECT document FROM java_runtime_sessions WHERE id=? AND actor=?", id, actor).Scan(&document); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return javaruntime.Session{}, ErrJavaRuntimeSessionNotFound
		}
		return javaruntime.Session{}, err
	}
	var session javaruntime.Session
	if err := json.Unmarshal([]byte(document), &session); err != nil {
		return javaruntime.Session{}, fmt.Errorf("decode Java runtime session: %w", err)
	}
	if session.State != from {
		return javaruntime.Session{}, ErrJavaRuntimeSessionConflict
	}
	if to == javaruntime.StateStopping {
		session.CleanupFrom = from
	} else {
		session.CleanupFrom = ""
	}
	session.State = to
	session.UpdatedAt = updatedAt.UTC()
	session.ErrorCode = errorCode
	session.ErrorMessage = errorMessage
	updated, err := json.Marshal(session)
	if err != nil {
		return javaruntime.Session{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE java_runtime_sessions SET state=?, updated_at=?, document=?
		WHERE id=? AND actor=? AND state=?`, string(to), updatedAt.UnixMilli(), string(updated), id, actor, string(from))
	if err != nil {
		return javaruntime.Session{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return javaruntime.Session{}, err
	}
	if count != 1 {
		return javaruntime.Session{}, ErrJavaRuntimeSessionConflict
	}
	if err := tx.Commit(); err != nil {
		return javaruntime.Session{}, err
	}
	return session, nil
}

func (s *Store) ExpireJavaRuntimeSessions(ctx context.Context, now time.Time) (int64, error) {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id, state, document FROM java_runtime_sessions
		WHERE expires_at <= ? AND state IN (?, ?)`,
		now.UTC().UnixMilli(), string(javaruntime.StateRequested), string(javaruntime.StateAuthorizing))
	if err != nil {
		return 0, err
	}
	type expiredSession struct {
		id    string
		state string
		doc   string
	}
	expired := make([]expiredSession, 0)
	for rows.Next() {
		var item expiredSession
		if err := rows.Scan(&item.id, &item.state, &item.doc); err != nil {
			rows.Close()
			return 0, err
		}
		expired = append(expired, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}

	var count int64
	for _, item := range expired {
		var session javaruntime.Session
		if err := json.Unmarshal([]byte(item.doc), &session); err != nil {
			return 0, fmt.Errorf("decode expired Java runtime session: %w", err)
		}
		session.State = javaruntime.StateTimedOut
		session.UpdatedAt = now.UTC()
		session.ErrorCode = "SESSION_TTL_EXPIRED"
		session.ErrorMessage = "session expired"
		document, err := json.Marshal(session)
		if err != nil {
			return 0, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE java_runtime_sessions
			SET state=?, updated_at=?, document=? WHERE id=? AND state=? AND expires_at<=?`,
			string(javaruntime.StateTimedOut), now.UTC().UnixMilli(), string(document),
			item.id, item.state, now.UTC().UnixMilli())
		if err != nil {
			return 0, err
		}
		updated, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		count += updated
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

func migrateJavaRuntimeSessionPort(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('java_runtime_sessions') WHERE name='telnet_port')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec("ALTER TABLE java_runtime_sessions ADD COLUMN telnet_port INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS java_runtime_sessions_active_port
		ON java_runtime_sessions(cluster, namespace, pod_uid, telnet_port)
		WHERE telnet_port > 0 AND state NOT IN ('STOPPED','FAILED','TIMED_OUT','CANCELED','STALE')`); err != nil {
		return err
	}
	return tx.Commit()
}

// ListUnfinishedJavaRuntimeSessions is used only by the exclusive lifecycle worker.
func (s *Store) ListUnfinishedJavaRuntimeSessions(ctx context.Context) ([]javaruntime.Session, error) {
	rows, err := s.QueryContext(ctx, `SELECT document FROM java_runtime_sessions
		WHERE state NOT IN ('STOPPED','FAILED','TIMED_OUT','CANCELED','STALE') ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []javaruntime.Session
	for rows.Next() {
		var document string
		var session javaruntime.Session
		if err := rows.Scan(&document); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(document), &session); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// RecordJavaRuntimeSelection journals the server-discovered JVM before the attach side effect.
func (s *Store) RecordJavaRuntimeSelection(ctx context.Context, id, actor string, candidate javaruntime.JVMCandidate) error {
	value, err := json.Marshal(candidate)
	if err != nil {
		return err
	}
	result, err := s.ExecContext(ctx, `UPDATE java_runtime_sessions
		SET document=json_set(document, '$.selectedJVM', json(?))
		WHERE id=? AND actor=? AND state=? AND json_type(document, '$.selectedJVM') IS NULL`,
		string(value), id, actor, string(javaruntime.StateAttaching))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrJavaRuntimeSessionConflict
	}
	return err
}

// RecordJavaRuntimeAgentCleanup records verified agent shutdown before ending the debug container.
func (s *Store) RecordJavaRuntimeAgentCleanup(ctx context.Context, id, actor string) error {
	result, err := s.ExecContext(ctx, `UPDATE java_runtime_sessions
		SET document=json_set(document, '$.agentCleaned', json('true'))
		WHERE id=? AND actor=? AND state=?`, id, actor, string(javaruntime.StateStopping))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrJavaRuntimeSessionConflict
	}
	return err
}
