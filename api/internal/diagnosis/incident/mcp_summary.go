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
	case "list_findings":
		items, err := s.Store.batch(ctx, Filter{Environment: environment, Business: business, Source: "k8sgpt"}, cursor{}, 20)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, item := range items {
			if allowed(item.Scope) {
				view := summary(item)
				view["findingId"] = item.FindingID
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
