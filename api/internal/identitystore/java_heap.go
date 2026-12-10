package identitystore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

type JavaHeapPath struct {
	Path     string `json:"path"`
	Revision int64  `json:"revision"`
	CanEdit  bool   `json:"canEdit"`
}

func (s *Store) JavaHeapPath(ctx context.Context, cluster, namespace string) (JavaHeapPath, error) {
	result := JavaHeapPath{Path: javaruntime.DefaultHeapPath}
	err := s.QueryRowContext(ctx, "SELECT path,revision FROM java_heap_paths WHERE cluster=? AND namespace=?", cluster, namespace).
		Scan(&result.Path, &result.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return result, err
}

func (s *Store) SaveJavaHeapPath(ctx context.Context, cluster, namespace, path string, revision int64) error {
	result, err := s.ExecContext(ctx, `INSERT INTO java_heap_paths(cluster,namespace,path,revision)
		SELECT ?,?,?,1 WHERE ?=0 OR EXISTS(SELECT 1 FROM java_heap_paths WHERE cluster=? AND namespace=?)
		ON CONFLICT(cluster,namespace) DO UPDATE SET path=excluded.path,revision=java_heap_paths.revision+1
		WHERE java_heap_paths.revision=?`, cluster, namespace, path, revision, cluster, namespace, revision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrJavaPolicyChanged
	}
	return err
}

func (s *Store) StartJavaHeap(ctx context.Context, session string, file javaruntime.HeapSnapshot) error {
	result, err := s.ExecContext(ctx, `INSERT INTO java_heap_snapshots(id,session_id,path,live,state,created)
		SELECT ?,id,?,?,'collecting',? FROM java_runtime_sessions WHERE id=? AND state='ACTIVE'
		AND expires_at>? AND NOT EXISTS (SELECT 1 FROM java_heap_snapshots WHERE session_id=? AND state='collecting')
		ON CONFLICT DO NOTHING`, file.ID, file.Path, file.Live, file.CreatedAt.UnixMilli(), session, time.Now().UnixMilli(), session)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return javaruntime.ErrSessionBusy
	}
	return err
}

func (s *Store) FinishJavaHeap(ctx context.Context, id, state string, size int64, token, code string) error {
	_, err := s.ExecContext(ctx, `UPDATE java_heap_snapshots SET state=?,size=?,token=?,error_code=?
		WHERE id=? AND state='collecting'`, state, size, token, code, id)
	return err
}

func (s *Store) ReconcileJavaHeaps(ctx context.Context, session string) error {
	_, err := s.ExecContext(ctx, `UPDATE java_heap_snapshots SET state='failed',error_code='HEAP_FILE_UNAVAILABLE'
		WHERE session_id=? AND state='collecting' AND (created<? OR
		EXISTS(SELECT 1 FROM java_runtime_sessions WHERE id=? AND (state<>'ACTIVE' OR expires_at<=?)))`,
		session, time.Now().Add(-3*time.Minute).UnixMilli(), session, time.Now().UnixMilli())
	return err
}

const javaHeapColumns = "id,path,live,state,created,size,token,error_code"

func scanJavaHeap(row interface{ Scan(...any) error }) (javaruntime.HeapSnapshot, error) {
	var file javaruntime.HeapSnapshot
	var created int64
	err := row.Scan(&file.ID, &file.Path, &file.Live, &file.State, &created, &file.Size, &file.Token, &file.ErrorCode)
	file.CreatedAt = time.UnixMilli(created).UTC()
	return file, err
}

func (s *Store) JavaHeap(ctx context.Context, session, id string) (javaruntime.HeapSnapshot, error) {
	return scanJavaHeap(s.QueryRowContext(ctx, "SELECT "+javaHeapColumns+" FROM java_heap_snapshots WHERE session_id=? AND id=?", session, id))
}

func (s *Store) JavaHeaps(ctx context.Context, session string) ([]javaruntime.HeapSnapshot, error) {
	rows, err := s.QueryContext(ctx, "SELECT "+javaHeapColumns+" FROM java_heap_snapshots WHERE session_id=? ORDER BY created DESC,id DESC LIMIT 100", session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []javaruntime.HeapSnapshot{}
	for rows.Next() {
		file, err := scanJavaHeap(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, file)
	}
	return items, rows.Err()
}
