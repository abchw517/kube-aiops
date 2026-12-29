package incident

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var eventNumber = regexp.MustCompile("(?i)(?:zabbix[ 　]*(?:事件|event)?|eventid|事件号)[ #:：=]*([0-9]+)\\b")

// Resolve a complete, authorized occurrence. Never infer uniqueness from an MCP result page.
func (s *Server) resolveIncoming(ctx context.Context, p identity.Principal, env, biz, input string, byTitle bool) (alertRef, error) {
	var picked alertRef
	var source, sourceID string
	if !byTitle {
		if strings.HasPrefix(input, "zabbix::") {
			source, input = "zabbix", strings.TrimPrefix(input, "zabbix::")
			if !validID(input) {
				return picked, badInput
			}
		} else if fields := strings.Split(input, ":"); len(fields) == 3 {
			source, sourceID, input = fields[0], fields[1], fields[2]
			if !validID(sourceID) || !validID(input) {
				return picked, badInput
			}
		}
	}
	matches := func(kind, sid, id, title string) bool {
		return (source == "" || source == kind && (sourceID == "" || sourceID == sid)) && ((!byTitle && id == input) || (byTitle && title == input))
	}
	consider := func(a alertRef) error {
		scope, _, err := s.healthSnapshot(ctx, p, a.Source, a.SourceID, a.ID, false)
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if scope.Environment != env || scope.Business != biz {
			return nil
		}
		if picked.ID != "" {
			return ErrConflict
		}
		picked = a
		return nil
	}
	if (source == "" || source == "zabbix") && s.Zabbix != nil && s.Zabbix.Catalog != nil {
		err := s.visitZabbix(ctx, p, func(d zabbixSourceRecord) (bool, error) {
			if !d.Enabled || d.Scope.Environment != env || d.Scope.Business != biz || sourceID != "" && sourceID != d.ID {
				return true, nil
			}
			if d.snapshot == nil || d.SyncedAt == nil || d.lastHealth != "available" || d.SyncedAt.After(nowUTC()) || nowUTC().Sub(*d.SyncedAt) > 3*zabbixInterval {
				return false, ErrConflict
			}
			for _, v := range projectZabbix(d, d.snapshot.Problems, false) {
				if matches("zabbix", d.ID, v.ID, v.Title) || !byTitle && input == v.EventID {
					if err := consider(alertRef{"zabbix", d.ID, v.ID, v.StartedAt}); err != nil {
						return false, err
					}
				}
			}
			return true, nil
		})
		if err != nil {
			return picked, err
		}
	}
	if source == "" || source == "webhook" {
		query := `SELECT a.document FROM diagnostic_webhook_alert a JOIN diagnostic_webhook w ON a.source_id=w.id
 WHERE w.enabled=1 AND a.state='firing' AND json_extract(a.document,'$.scope.environmentId')=? AND json_extract(a.document,'$.scope.businessId')=?`
		if byTitle {
			query += " AND json_extract(a.document,'$.title')=?"
		} else {
			query += " AND a.id=?"
		}
		rows, err := s.Store.db.QueryContext(ctx, query, env, biz, input)
		if err != nil {
			return picked, err
		}
		var refs []alertRef
		for rows.Next() {
			var raw []byte
			var v WebhookAlert
			if err = rows.Scan(&raw); err != nil || json.Unmarshal(raw, &v) != nil || len(refs) >= 100 {
				rows.Close()
				return picked, ErrConflict
			}
			if matches("webhook", v.SourceID, v.ID, v.Title) {
				refs = append(refs, alertRef{"webhook", v.SourceID, v.ID, v.StartedAt})
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return picked, err
		}
		for _, a := range refs {
			if err = consider(a); err != nil {
				return picked, err
			}
		}
	}
	if (source == "" || source == "alertmanager") && s.Observability != nil {
		sql := "WHERE enabled=1 AND kind='alertmanager' AND environment=? AND business=?"
		args := []any{env, biz}
		if sourceID != "" {
			sql += " AND id=?"
			args = append(args, sourceID)
		}
		rows, err := s.Store.obsRows(ctx, sql+" LIMIT 101", args...)
		if err != nil {
			return picked, err
		}
		if len(rows) > 100 {
			return picked, ErrConflict
		}
		for _, d := range rows {
			var alerts []ObservabilityAlert
			if !s.obsAllowed(d.ObservabilitySource) {
				continue
			}
			if d.Failed || d.SyncedAt <= 0 || json.Unmarshal(d.snapshot, &alerts) != nil {
				return picked, ErrConflict
			}
			for _, a := range alerts {
				if a.State != "active" || !matches("alertmanager", d.ID, a.ID, a.Title) {
					continue
				}
				at, e := time.Parse(time.RFC3339Nano, a.StartedAt)
				if e != nil {
					return picked, ErrConflict
				}
				if err = consider(alertRef{"alertmanager", d.ID, a.ID, at}); err != nil {
					return picked, err
				}
			}
		}
	}
	if picked.ID == "" {
		return picked, ErrNotFound
	}
	return picked, nil
}
func (s *Server) startIncoming(ctx context.Context, p identity.Principal, env, biz, input, key string, title bool) (investigation, error) {
	a, err := s.resolveIncoming(ctx, p, env, biz, input, title)
	if err != nil {
		return investigation{}, err
	}
	x, err := s.startExternal(ctx, p, env, biz, ExternalAlert{a.Source, a.SourceID, a.ID, a.Occurrence.Format(time.RFC3339Nano), key}, true)
	// A previously matched source that disappeared or lost access must not fall back to text inference.
	if errors.Is(err, ErrNotFound) {
		return investigation{}, ErrForbidden
	}
	return x, err
}
