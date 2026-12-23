package identitystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

type ConsoleVersion struct {
	javaruntime.ConsolePolicy
	Actor          string `json:"actor"`
	Reason         string `json:"reason"`
	ChangedAt      string `json:"changedAt"`
	SourceRevision *int64 `json:"sourceRevision,omitempty"`
}

func (s *Store) ConsoleVersions(ctx context.Context, cluster, namespace, search string, before int64) ([]ConsoleVersion, error) {
	rows, err := s.QueryContext(ctx, `SELECT revision,blacklist,whitelist,actor,reason,changed_at,source_revision
    FROM java_console_policy_versions WHERE cluster=? AND namespace=? AND (?=0 OR revision<?)
    AND instr(lower(actor||' '||reason||' '||blacklist||' '||whitelist||' v'||revision),lower(?))>0
    ORDER BY revision DESC LIMIT 21`, cluster, namespace, before, before, search)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := []ConsoleVersion{}
	for rows.Next() {
		var v ConsoleVersion
		var b, w string
		if err := rows.Scan(&v.Revision, &b, &w, &v.Actor, &v.Reason, &v.ChangedAt, &v.SourceRevision); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(b), &v.Blacklist) != nil || json.Unmarshal([]byte(w), &v.Whitelist) != nil {
			return nil, errors.New("invalid console version")
		}
		v.ConsolePolicy, err = v.Normalize()
		if err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

func (s *Store) SaveJavaConsolePolicy(ctx context.Context, cluster, namespace string, change ConsoleVersion) (javaruntime.ConsolePolicy, error) {
	input := change.ConsolePolicy
	change.Reason = strings.TrimSpace(change.Reason)
	if change.Actor == "" || change.Reason == "" || utf8.RuneCountInString(change.Reason) > 160 {
		return input, javaruntime.ErrConsolePolicy
	}
	current, err := s.JavaConsolePolicy(ctx, cluster, namespace)
	if err != nil {
		return input, err
	}
	if current.Revision != input.Revision {
		return input, ErrJavaPolicyChanged
	}
	if src := change.SourceRevision; src != nil {
		if *src < 0 || *src >= input.Revision {
			return input, javaruntime.ErrConsolePolicy
		}
		var b, w string
		err = s.QueryRowContext(ctx, `SELECT blacklist,whitelist FROM java_console_policy_versions WHERE cluster=? AND namespace=? AND revision=?`, cluster, namespace, *src).Scan(&b, &w)
		if errors.Is(err, sql.ErrNoRows) {
			return input, javaruntime.ErrConsolePolicy
		}
		if err != nil {
			return input, err
		}
		if json.Unmarshal([]byte(b), &input.Blacklist) != nil || json.Unmarshal([]byte(w), &input.Whitelist) != nil {
			return input, javaruntime.ErrConsolePolicy
		}
	}
	p, err := input.Normalize()
	if err != nil {
		return p, err
	}
	same := func(a, b []string) bool {
		return len(a) == len(b) && !slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(b, x) })
	}
	if same(p.Blacklist, current.Blacklist) && same(p.Whitelist, current.Whitelist) {
		return p, javaruntime.ErrConsolePolicy
	}
	tx, err := s.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	black, _ := json.Marshal(p.Blacklist)
	white, _ := json.Marshal(p.Whitelist)
	var result sql.Result
	if p.Revision == 0 {
		result, err = tx.ExecContext(ctx, `INSERT INTO java_console_policies(cluster,namespace,blacklist,whitelist,revision)
   VALUES(?,?,?,?,1) ON CONFLICT(cluster,namespace) DO NOTHING`, cluster, namespace, string(black), string(white))
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE java_console_policies SET blacklist=?,whitelist=?,revision=revision+1 WHERE cluster=? AND namespace=? AND revision=?`, string(black), string(white), cluster, namespace, p.Revision)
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
	if p.Revision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO java_console_policy_versions VALUES(?,?,0,'[]','[]','','初始默认策略','',NULL)`, cluster, namespace)
		if err != nil {
			return p, err
		}
	}
	p.Revision++
	_, err = tx.ExecContext(ctx, `INSERT INTO java_console_policy_versions(cluster,namespace,revision,blacklist,whitelist,actor,reason,changed_at,source_revision) VALUES(?,?,?,?,?,?,?,?,?)`, cluster, namespace, p.Revision, string(black), string(white), change.Actor, change.Reason, time.Now().UTC().Format(time.RFC3339Nano), change.SourceRevision)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
