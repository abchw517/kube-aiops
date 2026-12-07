package identitystore

import (
	"context"
	"database/sql"
	"errors"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

var (
	ErrJavaPolicyChanged   = errors.New("Java runtime policy changed")
	ErrJavaPolicyDisabled  = errors.New("Java runtime sessions disabled for namespace")
	ErrJavaScopeAtCapacity = errors.New("Java runtime namespace session limit reached")
)

type JavaRuntimePolicy struct {
	Revision          int64 `json:"revision"`
	Enabled           bool  `json:"enabled"`
	RequireApproval   bool  `json:"requireApproval"`
	DefaultTTLMinutes int   `json:"defaultTTLMinutes"`
	MaxActive         int   `json:"maxActive"`
}

type javaPolicyReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) JavaRuntimePolicy(ctx context.Context, cluster, namespace string) (JavaRuntimePolicy, error) {
	return readJavaRuntimePolicy(ctx, s, cluster, namespace)
}

func readJavaRuntimePolicy(ctx context.Context, db javaPolicyReader, cluster, namespace string) (JavaRuntimePolicy, error) {
	policy := JavaRuntimePolicy{Enabled: true, DefaultTTLMinutes: int(javaruntime.DefaultSessionTTL.Minutes()), MaxActive: javaruntime.MaxActiveSessions}
	err := db.QueryRowContext(ctx, `SELECT revision,enabled,require_approval,ttl_minutes,max_active
		FROM java_runtime_policies WHERE cluster=? AND namespace=?`, cluster, namespace).
		Scan(&policy.Revision, &policy.Enabled, &policy.RequireApproval, &policy.DefaultTTLMinutes, &policy.MaxActive)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return policy, err
}

func (s *Store) SaveJavaRuntimePolicy(ctx context.Context, cluster, namespace string, policy JavaRuntimePolicy) error {
	result, err := s.ExecContext(ctx, `INSERT INTO java_runtime_policies(cluster,namespace,revision,enabled,require_approval,ttl_minutes,max_active)
		SELECT ?,?,?,?,?,?,? WHERE ?=COALESCE((SELECT revision FROM java_runtime_policies WHERE cluster=? AND namespace=?),0)
		ON CONFLICT(cluster,namespace) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,
		require_approval=excluded.require_approval,ttl_minutes=excluded.ttl_minutes,max_active=excluded.max_active`,
		cluster, namespace, policy.Revision+1, policy.Enabled, policy.RequireApproval, policy.DefaultTTLMinutes, policy.MaxActive,
		policy.Revision, cluster, namespace)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrJavaPolicyChanged
	}
	return err
}
