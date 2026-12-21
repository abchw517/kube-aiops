package identitystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
)

func (s *Store) JavaConsolePolicy(ctx context.Context, cluster, namespace string) (javaruntime.ConsolePolicy, error) {
	var p javaruntime.ConsolePolicy
	var black, white string
	err := s.QueryRowContext(ctx, "SELECT blacklist,whitelist,revision FROM java_console_policies WHERE cluster=? AND namespace=?", cluster, namespace).Scan(&black, &white, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return javaruntime.ConsolePolicy{Blacklist: []string{}, Whitelist: []string{}}, nil
	}
	if err != nil {
		return p, err
	}
	if json.Unmarshal([]byte(black), &p.Blacklist) != nil || json.Unmarshal([]byte(white), &p.Whitelist) != nil {
		return p, errors.New("unreadable console policy")
	}
	return p.Normalize()
}

func (s *Store) SaveJavaConsolePolicy(ctx context.Context, cluster, namespace string, input javaruntime.ConsolePolicy) (javaruntime.ConsolePolicy, error) {
	p, err := input.Normalize()
	if err != nil {
		return p, err
	}
	black, _ := json.Marshal(p.Blacklist)
	white, _ := json.Marshal(p.Whitelist)
	var result sql.Result
	if p.Revision == 0 {
		result, err = s.ExecContext(ctx, `INSERT INTO java_console_policies(cluster,namespace,blacklist,whitelist,revision)
   VALUES(?,?,?,?,1) ON CONFLICT(cluster,namespace) DO NOTHING`, cluster, namespace, string(black), string(white))
	} else {
		result, err = s.ExecContext(ctx, `UPDATE java_console_policies SET blacklist=?,whitelist=?,revision=revision+1 WHERE cluster=? AND namespace=? AND revision=?`, string(black), string(white), cluster, namespace, p.Revision)
	}
	if err != nil {
		return p, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return p, err
	}
	if count != 1 {
		return p, ErrJavaPolicyChanged
	}
	p.Revision++
	return p, nil
}
