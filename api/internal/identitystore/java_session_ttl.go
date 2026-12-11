package identitystore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

const javaTTLColumns = "level,environment,cluster,namespace,application,minutes,revision"

func scanTTL(row interface{ Scan(...any) error }) (javaruntime.SessionTTLRule, error) {
	var r javaruntime.SessionTTLRule
	err := row.Scan(&r.Level, &r.Environment, &r.Cluster, &r.Namespace, &r.Application, &r.Minutes, &r.Revision)
	return r, err
}

type javaTTLQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readJavaTTLRules(ctx context.Context, db javaTTLQueryer, clause string, args ...any) ([]javaruntime.SessionTTLRule, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+javaTTLColumns+" FROM java_session_ttl "+clause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []javaruntime.SessionTTLRule{}
	for rows.Next() {
		r, err := scanTTL(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func (s *Store) JavaTTLRules(ctx context.Context) ([]javaruntime.SessionTTLRule, error) {
	return readJavaTTLRules(ctx, s, "ORDER BY level,environment,cluster,namespace,application")
}

func (s *Store) SaveJavaTTLRule(ctx context.Context, r javaruntime.SessionTTLRule, remove bool, actor string) error {
	if !r.ValidScope() || r.Revision < 0 || (remove && (r.Level == "global" || r.Revision == 0)) ||
		(!remove && (r.Minutes < 1 || r.Minutes > int(javaruntime.MaxSessionTTL/time.Minute))) {
		return errors.New("invalid Java session TTL rule")
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var result sql.Result
	args := []any{r.Level, r.Environment, r.Cluster, r.Namespace, r.Application, r.Revision}
	if remove {
		result, err = tx.ExecContext(ctx, `DELETE FROM java_session_ttl WHERE level=? AND environment=? AND cluster=? AND namespace=? AND application=? AND revision=?`, args...)
	} else {
		// Monotonic revisions also distinguish a deleted and recreated scope.
		var revision int64
		if err = tx.QueryRowContext(ctx, `UPDATE java_session_ttl_version SET revision=revision+1 RETURNING revision`).Scan(&revision); err != nil {
			return err
		}
		result, err = tx.ExecContext(ctx, `INSERT INTO java_session_ttl(level,environment,cluster,namespace,application,minutes,revision)
		SELECT ?,?,?,?,?,?,? WHERE ?=COALESCE((SELECT revision FROM java_session_ttl WHERE level=? AND environment=? AND cluster=? AND namespace=? AND application=?),0)
		ON CONFLICT(level,environment,cluster,namespace,application) DO UPDATE SET minutes=excluded.minutes,revision=excluded.revision`,
			r.Level, r.Environment, r.Cluster, r.Namespace, r.Application, r.Minutes, revision, r.Revision, r.Level, r.Environment, r.Cluster, r.Namespace, r.Application)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrJavaPolicyChanged
	}
	action := "保存 Arthas 会话有效期"
	if remove {
		action = "恢复 Arthas 会话有效期继承"
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO operation_audit (actor,action,risk,target,created_at,result,reason,batch) VALUES (?,?,?,?,?,'成功','','')`, actor, action, "高", r.ScopeLabel(), time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ResolveJavaTTL(ctx context.Context, target javaruntime.Target, scope javaruntime.SessionTTLScope) ([]javaruntime.SessionTTLRule, error) {
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	policy, err := readJavaRuntimePolicy(ctx, tx, target.Cluster, target.Namespace)
	if err != nil {
		return nil, err
	}
	return readEffectiveJavaTTL(ctx, tx, target, scope, policy)
}

func readEffectiveJavaTTL(ctx context.Context, db javaTTLQueryer, t javaruntime.Target, scope javaruntime.SessionTTLScope, legacy JavaRuntimePolicy) ([]javaruntime.SessionTTLRule, error) {
	rules, err := readJavaTTLRules(ctx, db, `WHERE level='global' OR
		(level='environment' AND environment=?) OR (level='cluster' AND cluster=?) OR
		(level='application' AND cluster=? AND namespace=? AND application=?)
		ORDER BY CASE level WHEN 'application' THEN 1 WHEN 'cluster' THEN 2 WHEN 'environment' THEN 3 ELSE 4 END`,
		scope.Environment, t.Cluster, t.Cluster, t.Namespace, scope.Application)
	if err != nil {
		return nil, err
	}
	if legacy.Revision != 0 {
		rules = append(rules, javaruntime.SessionTTLRule{Level: "namespace", Cluster: t.Cluster, Namespace: t.Namespace, Minutes: legacy.DefaultTTLMinutes, Revision: legacy.Revision})
	}
	return append(rules, javaruntime.SessionTTLRule{Level: "default", Minutes: int(javaruntime.DefaultSessionTTL / time.Minute)}), nil
}
