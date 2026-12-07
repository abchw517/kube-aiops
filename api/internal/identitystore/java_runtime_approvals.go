package identitystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"time"
)

var ErrJavaApprovalUnavailable = errors.New("Java runtime approval unavailable")

func javaApprovalAffected(result sql.Result) error {
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrJavaApprovalUnavailable
	}
	return err
}

func (s *Store) CreateJavaApproval(ctx context.Context, a javaruntime.Approval, now time.Time) error {
	target, err := json.Marshal(a.Target)
	if err != nil {
		return err
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO java_runtime_approvals
 (id,cluster,namespace,requester,target,ticket,state,expires_at)
 SELECT ?,?,?,?,?,?,'PENDING',? WHERE NOT EXISTS
 (SELECT 1 FROM java_runtime_approvals WHERE requester=? AND target=? AND expires_at>? AND COALESCE((SELECT image FROM java_runtime_approval_images WHERE approval_id=java_runtime_approvals.id),'')=?
 AND (state='PENDING' OR (state='APPROVED' AND NOT EXISTS
 (SELECT 1 FROM java_runtime_sessions WHERE json_extract(document,'$.approvalId')=java_runtime_approvals.id
 AND json_extract(document,'$.approvalId') IS NOT NULL))))`, a.ID, a.Target.Cluster, a.Target.Namespace, a.Requester, string(target), a.Ticket, a.ExpiresAt.UnixMilli(), a.Requester, string(target), now.UnixMilli(), a.DebugImage)
	if err != nil {
		return err
	}
	if err := javaApprovalAffected(result); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO java_runtime_approval_images(approval_id,image) VALUES(?,?)`, a.ID, a.DebugImage); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListJavaApprovals(ctx context.Context, cluster, namespace, requester string, review bool, now time.Time, debugImage string) ([]javaruntime.Approval, error) {
	rows, err := s.QueryContext(ctx, `SELECT a.id,a.requester,a.reviewer,a.ticket,a.target,
 CASE WHEN EXISTS (SELECT 1 FROM java_runtime_sessions WHERE json_extract(document,'$.approvalId')=a.id
 AND json_extract(document,'$.approvalId') IS NOT NULL) THEN 'USED'
 WHEN (a.expires_at<=? OR COALESCE((SELECT image FROM java_runtime_approval_images WHERE approval_id=a.id),'')<>?) AND a.state IN ('PENDING','APPROVED') THEN 'EXPIRED' ELSE a.state END,
 a.expires_at FROM java_runtime_approvals a WHERE a.cluster=? AND a.namespace=? AND (a.requester=? OR ?)
 ORDER BY a.expires_at DESC,a.id DESC LIMIT 100`, now.UnixMilli(), debugImage, cluster, namespace, requester, review)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]javaruntime.Approval, 0)
	for rows.Next() {
		var a javaruntime.Approval
		var target string
		var expires int64
		if err := rows.Scan(&a.ID, &a.Requester, &a.Reviewer, &a.Ticket, &target, &a.Status, &expires); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(target), &a.Target); err != nil {
			return nil, err
		}
		a.ExpiresAt = time.UnixMilli(expires).UTC()
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) ReviewJavaApproval(ctx context.Context, id, cluster, namespace, reviewer, state string, now time.Time, debugImage string) error {
	result, err := s.ExecContext(ctx, `UPDATE java_runtime_approvals SET reviewer=?,state=?,expires_at=?
 WHERE id=? AND cluster=? AND namespace=? AND requester<>? AND state='PENDING' AND expires_at>?
 AND (?!='APPROVED' OR COALESCE((SELECT image FROM java_runtime_approval_images WHERE approval_id=java_runtime_approvals.id),'')=?)`,
		reviewer, state, now.Add(30*time.Minute).UnixMilli(), id, cluster, namespace, reviewer, now.UnixMilli(), state, debugImage)
	if err != nil {
		return err
	}
	return javaApprovalAffected(result)
}

func (s *Store) CheckJavaApproval(ctx context.Context, id, requester string, target javaruntime.Target, now time.Time, debugImage string) error {
	document, err := json.Marshal(target)
	if err != nil {
		return err
	}
	var valid bool
	err = s.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM java_runtime_approvals
 WHERE id=? AND requester=? AND target=? AND state='APPROVED' AND expires_at>?
 AND COALESCE((SELECT image FROM java_runtime_approval_images WHERE approval_id=java_runtime_approvals.id),'')=?)`, id, requester, string(document), now.UnixMilli(), debugImage).Scan(&valid)
	if err == nil && !valid {
		return ErrJavaApprovalUnavailable
	}
	return err
}
