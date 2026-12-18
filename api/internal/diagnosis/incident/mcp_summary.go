package incident

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

// MCPRead returns bounded, sanitized summaries in the exact granted business and environment.
func (s *Server) MCPRead(ctx context.Context, tool, environment, business, id string) (any, error) {
	if s == nil || s.Store == nil || environment == "" || business == "" {
		return nil, ErrForbidden
	}
	allowed := func(scope Scope) bool {
		if scope.EnvironmentID != environment || scope.BusinessID != business {
			return false
		}
		if scope.ClusterID != "" && s.IngressScopeAllowed == nil {
			return false
		}
		if scope.ClusterID == "" {
			return true
		}
		active, err := s.IngressScopeAllowed(ctx, scope)
		return err == nil && active
	}
	summary := func(item Incident) map[string]any {
		return map[string]any{"id": item.ID, "title": sanitizer.WikiText(item.Title, 200),
			"severity": item.Severity, "status": item.Status, "lastSeen": item.LastSeen, "scope": item.Scope}
	}
	switch tool {
	case "get_investigation":
		if !validID(id) {
			return nil, ErrNotFound
		}
		var x investigation
		if err := s.Store.db.QueryRowContext(ctx, investigationQuery+" WHERE v.id=?", id).Scan(&x.ID, &x.IncidentID, &x.State, &x.RunID); err != nil {
			return nil, ErrNotFound
		}
		item, err := s.Store.Get(ctx, x.IncidentID)
		if err != nil || !allowed(item.Scope) {
			return nil, ErrNotFound
		}
		view := map[string]any{"investigationId": x.ID, "incidentId": item.ID, "state": x.State, "runId": x.RunID}
		if x.RunID != "" && x.State == "succeeded" {
			j, err := readRun(ctx, s.Store.db, item.ID, x.RunID)
			if err != nil || evidenceCurrent(ctx, s.Store.db, j) != nil {
				return nil, ErrNotFound
			}
			revisions, err := runRevisions(ctx, s.Store.db, j.ID)
			if err != nil {
				return nil, err
			}
			if len(revisions) > 0 {
				c := revisions[0].Conclusion.Comparison
				if c != nil && c.IncidentVersion == item.Version {
					scores := map[string]int{}
					for _, candidate := range c.Candidates {
						scores[candidate.ID] = candidate.Score.Total
					}
					view["support"] = scores
					view["rule"] = c.Rule
					if c.Review != nil {
						view["review"] = c.Review.Decision
					}
					if c.Receipt != nil {
						view["receipt"] = c.Receipt.Outcome
					}
				} else {
					view["stale"] = true
				}
			}
		}
		return view, nil
	case "get_incident_summary":
		if !validID(id) {
			return nil, ErrNotFound
		}
		item, err := s.Store.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if !allowed(item.Scope) {
			return nil, ErrNotFound
		}
		return summary(item), nil
	case "list_incidents":
		items, err := s.Store.batch(ctx, Filter{Environment: environment, Business: business}, cursor{}, 20)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, item := range items {
			if allowed(item.Scope) {
				view := summary(item)

				out = append(out, view)
			}
		}
		return out, nil
	case "search_alerts_v2":
		return s.activeAlerts(ctx, environment, business, allowed)
	case "list_alerts":
		rows, err := s.Store.db.QueryContext(ctx, `SELECT document FROM diagnostic_webhook_alert
			WHERE started>=? AND json_extract(document,'$.scope.environmentId')=?
			AND json_extract(document,'$.scope.businessId')=? ORDER BY started DESC,id LIMIT 20`,
			time.Now().AddDate(0, 0, -90).UnixMilli(), environment, business)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		alerts := []WebhookAlert{}
		for rows.Next() {
			var raw string
			var item WebhookAlert
			if err := rows.Scan(&raw); err != nil {
				return nil, err
			}
			if err := json.Unmarshal([]byte(raw), &item); err != nil {
				return nil, err
			}
			alerts = append(alerts, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		// Authorization can read from the same SQLite connection.
		if err := rows.Close(); err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, item := range alerts {
			if allowed(item.Scope) {
				out = append(out, map[string]any{"id": item.ID, "title": sanitizer.WikiText(item.Title, 200),
					"state": item.State, "severity": item.Severity, "startedAt": item.StartedAt, "scope": item.Scope})
			}
		}
		return out, nil
	default:
		return nil, errors.New("unknown MCP tool")
	}
}

type activeAlert struct {
	Source    string    `json:"source"`
	SourceID  string    `json:"sourceId"`
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Severity  string    `json:"severity"`
	StartedAt time.Time `json:"startedAt"`
	Scope     Scope     `json:"scope"`
}

func (s *Server) activeAlerts(ctx context.Context, env, biz string, allowed func(Scope) bool) (any, error) {
	out := []activeAlert{}
	rows, err := s.Store.db.QueryContext(ctx, `SELECT a.document FROM diagnostic_webhook_alert a JOIN diagnostic_webhook w ON w.id=a.source_id
 WHERE w.enabled=1 AND a.state='firing' AND json_extract(a.document,'$.scope.environmentId')=? AND json_extract(a.document,'$.scope.businessId')=? ORDER BY a.started DESC,a.id LIMIT 21`, env, biz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var a WebhookAlert
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if a.State == "firing" {
			out = append(out, activeAlert{"webhook", a.SourceID, a.ID, a.Title, a.Severity, a.StartedAt, a.Scope})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	partial := len(out) > 20
	if s.Observability != nil {
		sources, err := s.Store.obsRows(ctx, "WHERE enabled=1 AND kind='alertmanager' AND environment=? AND business=? ORDER BY synced DESC,id LIMIT 21", env, biz)
		if err != nil {
			return nil, err
		}
		if len(sources) > 20 {
			sources = sources[:20]
			partial = true
		}
		for _, d := range sources {
			var entries []ObservabilityAlert
			if d.Scope.Environment != env || d.Scope.Business != biz || d.Failed || d.SyncedAt <= 0 || !s.obsAllowed(d.ObservabilitySource) || json.Unmarshal(d.snapshot, &entries) != nil {
				partial = true
				continue
			}
			for _, a := range entries {
				if a.State != "active" {
					continue
				}
				ts, err := time.Parse(time.RFC3339Nano, a.StartedAt)
				if err != nil {
					partial = true
					continue
				}
				out = append(out, activeAlert{"alertmanager", d.ID, a.ID, a.Title, a.Severity, ts, Scope{env, biz, d.Scope.Cluster, a.Namespace}})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	visible := []activeAlert{}
	for n, a := range out {
		if len(visible) == 20 || n >= 100 {
			partial = true
			break
		}
		if a.Source == "alertmanager" {
			ok, err := s.Observability.AlertNamespace(ctx, ObservabilityScope{env, biz, a.Scope.ClusterID}, a.Scope.Namespace)
			if err != nil || !ok {
				partial = true
				continue
			}
		}
		if !allowed(a.Scope) {
			partial = true
			continue
		}
		a.Title = sanitizer.WikiText(a.Title, 200)
		visible = append(visible, a)
	}
	return map[string]any{"items": visible, "partial": partial}, ctx.Err()
}
