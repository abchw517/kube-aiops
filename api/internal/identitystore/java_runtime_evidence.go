package identitystore

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

const maxEvidencePerSession = 100

// SaveJavaRuntimeEvidence stores the observation only while the source session
// belongs to the actor and is active. The new snapshot and retention cap commit together.
func (s *Store) SaveJavaRuntimeEvidence(ctx context.Context, actor string, evidence javaruntime.Evidence) error {
	doc, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	collected := evidence.CollectedAt.UnixMilli()
	result, err := tx.ExecContext(ctx, `INSERT INTO java_runtime_evidence(id, session_id, collected_at, expires_at, document)
		SELECT ?, id, ?, ?, ? FROM java_runtime_sessions
		WHERE id=? AND actor=? AND state=? AND expires_at>?`,
		evidence.ID, collected, evidence.ExpiresAt.UnixMilli(), doc, evidence.SessionID, actor,
		javaruntime.StateActive, collected)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrJavaRuntimeSessionConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM java_runtime_evidence WHERE session_id=? AND id IN (
		SELECT id FROM java_runtime_evidence WHERE session_id=? ORDER BY collected_at DESC, id DESC LIMIT -1 OFFSET ?)`,
		evidence.SessionID, evidence.SessionID, maxEvidencePerSession); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListJavaRuntimeEvidence(ctx context.Context, sessionID, actor string, now time.Time) ([]javaruntime.Evidence, error) {
	rows, err := s.QueryContext(ctx, `SELECT e.document FROM java_runtime_evidence e
		JOIN java_runtime_sessions s ON s.id=e.session_id
		WHERE e.session_id=? AND s.actor=? AND e.expires_at>?
		ORDER BY e.collected_at DESC, e.id DESC LIMIT ?`, sessionID, actor, now.UnixMilli(), maxEvidencePerSession)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]javaruntime.Evidence, 0)
	for rows.Next() {
		var doc []byte
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var evidence javaruntime.Evidence
		if err := json.Unmarshal(doc, &evidence); err != nil {
			return nil, err
		}
		items = append(items, evidence)
	}
	return items, rows.Err()
}

func (s *Store) PruneJavaRuntimeEvidence(ctx context.Context, now time.Time) error {
	_, err := s.ExecContext(ctx, "DELETE FROM java_runtime_evidence WHERE expires_at<=?", now.UnixMilli())
	return err
}

func (s *Store) RunJavaRuntimeEvidenceRetention(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.PruneJavaRuntimeEvidence(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Java runtime evidence retention cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
