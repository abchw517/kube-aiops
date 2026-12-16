package incident

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMCPReadIsScopedAndSummarized(t *testing.T) {
	f := newFixture(t)
	now := time.Now().UTC()
	create := func(key, business, title string) Incident {
		t.Helper()
		item, _, err := f.server.Store.Create(t.Context(), Incident{
			Title: title, Description: "detail-must-stay-private", Status: "pending", Severity: "P2",
			Scope:     Scope{EnvironmentID: "production", BusinessID: business, ClusterID: "local", Namespace: "ops"},
			FindingID: key, FirstSeen: now, LastSeen: now, CreatedAt: now, UpdatedAt: now,
		}, "admin", "admin", key, key, nil)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	visible := create("visible", "ops", "可见故障")
	hidden := create("hidden", "payments", "不可见故障")
	f.server.IngressScopeAllowed = func(_ context.Context, _ Scope) (bool, error) { return true, nil }
	result, err := f.server.MCPRead(t.Context(), "list_incidents", "production", "ops", "")
	data, _ := json.Marshal(result)
	if err != nil || !strings.Contains(string(data), visible.ID) || strings.Contains(string(data), hidden.ID) || strings.Contains(string(data), "detail-must-stay-private") {
		t.Fatalf("unexpected findings summary: %s %v", data, err)
	}
	if _, err = f.server.MCPRead(t.Context(), "get_incident_summary", "production", "ops", hidden.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-business error = %v", err)
	}
	f.server.IngressScopeAllowed = func(_ context.Context, _ Scope) (bool, error) { return false, nil }
	if _, err = f.server.MCPRead(t.Context(), "get_incident_summary", "production", "ops", visible.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inactive scope error = %v", err)
	}
}
