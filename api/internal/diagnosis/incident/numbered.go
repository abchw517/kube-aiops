package incident

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

func positiveParam(q url.Values, key string, fallback, maximum int) (int, error) {
	raw, exists := q[key]
	if !exists {
		return fallback, nil
	}
	if len(raw) != 1 || raw[0] == "" {
		return 0, badInput
	}
	for _, c := range raw[0] {
		if c < '0' || c > '9' {
			return 0, badInput
		}
	}
	n, err := strconv.ParseInt(raw[0], 10, 32)
	if err != nil || n < 1 || int(n) > maximum {
		return 0, badInput
	}
	return int(n), nil
}

func numberedPage(page, limit, total int) Pagination {
	return Pagination{Page: min(page, max(1, (total+limit-1)/limit)), Limit: limit, Total: &total}
}

// Close discovery rows before authorizing. Scope checks can share the same
// SQLite connection. Never include an unseen scope added during authorization.
func (s *Store) allowedScopes(ctx context.Context, from string, args []any, check func(Scope) (bool, error)) (string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT environment,business,cluster,namespace "+from, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var scopes []Scope
	for rows.Next() {
		var sc Scope
		if err = rows.Scan(&sc.EnvironmentID, &sc.BusinessID, &sc.ClusterID, &sc.Namespace); err != nil {
			return "", err
		}
		scopes = append(scopes, sc)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if err = rows.Close(); err != nil {
		return "", err
	}
	allowed := make([][4]string, 0, len(scopes))
	for _, sc := range scopes {
		ok, err := check(sc)
		if err != nil {
			return "", err
		}
		if ok {
			allowed = append(allowed, [4]string{sc.EnvironmentID, sc.BusinessID, sc.ClusterID, sc.Namespace})
		}
	}
	raw, err := json.Marshal(allowed)
	return string(raw), err
}

// Bind as a single parameter to avoid SQLite's parameter limit for many scopes.
const scopePredicate = ` AND (environment,business,cluster,namespace) IN
 (SELECT json_extract(value,'$[0]'),json_extract(value,'$[1]'),json_extract(value,'$[2]'),json_extract(value,'$[3]') FROM json_each(?))`

func (s *Store) numberedIncidents(ctx context.Context, f Filter, page, limit int, visible func(Scope) (bool, error)) (Page[Incident], map[string]int, error) {
	out := Page[Incident]{Items: []Incident{}}
	where, args := f.where()
	from := " FROM diagnostic_incident WHERE " + where
	scopes, err := s.allowedScopes(ctx, from, args, visible)
	if err != nil {
		return out, nil, err
	}
	from += scopePredicate
	args = append(args, scopes)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, nil, err
	}
	defer tx.Rollback()
	var total, pending, investigating, recovered, closed int
	err = tx.QueryRowContext(ctx, `SELECT count(*),
 count(*) FILTER(WHERE status='pending'),
 count(*) FILTER(WHERE status='investigating'),
 count(*) FILTER(WHERE status='recovered'),
 count(*) FILTER(WHERE status='closed')`+from, args...).Scan(&total, &pending, &investigating, &recovered, &closed)
	if err != nil {
		return out, nil, err
	}
	counts := map[string]int{"total": total, "active": pending + investigating, Pending: pending, Investigating: investigating, Recovered: recovered, Closed: closed}
	out.Pagination = numberedPage(page, limit, total)
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+from+" ORDER BY last_seen DESC,id DESC LIMIT ? OFFSET ?", append(args, limit, (out.Pagination.Page-1)*limit)...)
	if err != nil {
		return out, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanIncident(rows)
		if err != nil {
			return out, nil, err
		}
		item.Sources = nil
		out.Items = append(out.Items, item)
	}
	if err = rows.Err(); err != nil {
		return out, nil, err
	}
	return out, counts, tx.Commit()
}
