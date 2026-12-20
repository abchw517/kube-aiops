package incident

import (
	"strings"
	"testing"
)

func TestNumberedOriginAndEvidence(t *testing.T) {
	f := newFixture(t)
	manual, _ := createFixture(t, f, "prod", "manual")
	decoded[Incident](t, f.request("POST", "/incidents/"+manual.ID+"/collect", "admin", "", "", `"1"`), 200)
	alert, _ := createFixture(t, f, "prod", "alert")
	if _, err := f.db.DB.Exec("UPDATE diagnostic_incident SET source='alertmanager' WHERE id=?", alert.ID); err != nil {
		t.Fatal(err)
	}
	createFixture(t, f, "pre", "hidden")
	type result struct {
		Page[Incident]
		Counts map[string]int `json:"counts"`
	}
	for _, tc := range []struct{ account, query, id string }{
		{"reader", "origin=alertmanager", alert.ID},
		{"reader", "origin=manual", manual.ID},
		{"admin", "origin=manual&source=prometheus", manual.ID},
		{"reader", "source=prometheus", ""},
		{"admin", "origin=alertmanager&source=prometheus", ""},
	} {
		page := decoded[result](t, f.request("GET", "/incidents?page=1&limit=1&"+tc.query, tc.account, "", "", ""), 200)
		expected := 0
		if tc.id != "" {
			expected = 1
		}
		if len(page.Items) != expected || page.Pagination.Total == nil || *page.Pagination.Total != expected || page.Counts["total"] != expected || page.Counts["active"] != expected || expected > 0 && page.Items[0].ID != tc.id {
			t.Fatalf("%+v returned %+v", tc, page)
		}
	}
	for _, query := range []string{"page=1&page=2", "page=1&limit=1&limit=2", "page=%2B2", "page=1&continue=x", "origin=prometheus"} {
		decoded[map[string]any](t, f.request("GET", "/incidents?"+query, "admin", "", "", ""), 400)
	}
}

func TestNewScopeDuringDiscovery(t *testing.T) {
	f := newFixture(t)
	visible, _ := createFixture(t, f, "prod", "initial")
	inserted := false
	page, counts, err := f.server.Store.numberedIncidents(t.Context(), Filter{}, 1, 10, func(scope Scope) (bool, error) {
		if !inserted {
			inserted = true
			createFixture(t, f, "pre", "later")
		}
		return scope.ClusterID == "prod", nil
	})
	if err != nil || counts["total"] != 1 || len(page.Items) != 1 || page.Items[0].ID != visible.ID {
		t.Fatalf("wrong snapshot: %+v %v", page, err)
	}
}

func TestDeliveryDirectoryNumberedTiesAndRoutes(t *testing.T) {
	f := newFixture(t)
	for _, key := range []string{"one", "two", "three"} {
		createFixture(t, f, "prod", key)
	}
	if _, err := f.db.DB.Exec("UPDATE diagnostic_delivery SET created=1000,route='legacy-private-route'"); err != nil {
		t.Fatal(err)
	}
	load := func(query string) Page[DeliveryEntry] {
		w := f.request("GET", "/deliveries?limit=2&"+query, "reader", "", "", "")
		if strings.Contains(w.Body.String(), "legacy-private-route") {
			t.Fatal("route leaked")
		}
		return decoded[Page[DeliveryEntry]](t, w, 200)
	}
	first, last := load("channel=wecom&page=1"), load("channel=wecom&page=999")
	if len(first.Items) != 2 || len(last.Items) != 1 || last.Pagination.Page != 2 || last.Pagination.Total == nil || *last.Pagination.Total != 3 || first.Items[1].Delivery.ID <= last.Items[0].Delivery.ID || last.Items[0].CanAcknowledge {
		t.Fatalf("unstable delivery pages: %+v %+v", first, last)
	}
	if empty := load("channel=local&page=2"); len(empty.Items) != 0 || empty.Pagination.Page != 1 || *empty.Pagination.Total != 0 {
		t.Fatalf("empty page: %+v", empty)
	}
}
