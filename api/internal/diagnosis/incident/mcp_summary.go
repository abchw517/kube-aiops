package incident

import (
	"context"
	"encoding/json"
	"errors"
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
