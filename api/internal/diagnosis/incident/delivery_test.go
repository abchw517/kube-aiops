package incident

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeWecom func(*http.Request) (*http.Response, error)

func (f fakeWecom) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDelivery(t *testing.T) {
	f, body := investigationFixture(t)
	s := f.server
	file := filepath.Join(t.TempDir(), "wecom.json")
	write := func(endpoint string) {
		b := requestJSON(t, []wecomRoute{{Scope{"prod", "ops", "prod", "orders"}, endpoint}})
		if err := os.WriteFile(file, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("https://invalid.example/cgi-bin/webhook/send?key=demo")
	if s.LoadWeCom(file) == nil {
		t.Fatal("unexpected endpoint")
	}
	write("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=demo")
	if err := s.LoadWeCom(file); err != nil {
		t.Fatal(err)
	}
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "accept", ""), 202)
	path := "/incidents/" + x.IncidentID
	notice := func() Delivery {
		d := decoded[Detail](t, f.request("GET", path, "admin", "", "", ""), 200)
		if len(d.Deliveries) != 1 {
			t.Fatal(d.Deliveries)
		}
		return d.Deliveries[0]
	}
	s.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	calls := 0
	s.bridgeTransport = fakeWecom(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "Gateway") || strings.Contains(string(raw), "demo") || !strings.Contains(string(raw), "故障已登记") {
			t.Fatal("invalid summary")
		}
		payload := `{"errcode":1}`
		if calls == 2 {
			payload = `{"errcode":0}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	s.sendNext(t.Context())
	if notice().State != "pending" {
		t.Fatal("no retry")
	}
	if _, err := f.db.DB.Exec("UPDATE diagnostic_delivery SET due=0"); err != nil {
		t.Fatal(err)
	}
	s.sendNext(t.Context())
	s.sendNext(t.Context())
	d := notice()
	if d.State != "accepted" || d.AckAt != nil || calls != 2 {
		t.Fatal(d)
	}
	ack := path + "/deliveries/" + d.ID + "/ack"
	if f.request("POST", ack, "viewer", "", "", "").Code != 403 {
		t.Fatal("ack permission")
	}
	if w := f.request("POST", ack, "admin", "", "", ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if notice().AckBy != "admin" || f.request("POST", ack, "admin", "", "", "").Code != 409 {
		t.Fatal("duplicate ack")
	}
}

func TestDeliveryDirectoryScopePaginationAndAck(t *testing.T) {
	f := newFixture(t)
	createFixture(t, f, "pre", "hidden-delivery")
	createFixture(t, f, "prod", "visible-delivery-1")
	createFixture(t, f, "prod", "visible-delivery-2")
	page := decoded[Page[DeliveryEntry]](t, f.request("GET", "/deliveries?limit=1&page=2", "reader", "", "", ""), 200)
	if page.Pagination.Total == nil || *page.Pagination.Total != 2 || len(page.Items) != 1 || page.Items[0].Scope.ClusterID != "prod" || page.Items[0].CanAcknowledge {
		t.Fatalf("incorrect visible deliveries: %+v", page)
	}
	admin := decoded[Page[DeliveryEntry]](t, f.request("GET", "/deliveries?channel=local&ack=no", "admin", "", "", ""), 200)
	if len(admin.Items) != 3 || !admin.Items[0].CanAcknowledge {
		t.Fatalf("incorrect admin deliveries: %+v", admin)
	}
	entry := admin.Items[0]
	decoded[map[string]bool](t, f.request("POST", "/incidents/"+entry.IncidentID+"/deliveries/"+entry.Delivery.ID+"/ack", "admin", "", "", ""), 200)
	acked := decoded[Page[DeliveryEntry]](t, f.request("GET", "/deliveries?ack=yes", "admin", "", "", ""), 200)
	if len(acked.Items) != 1 || acked.Items[0].Delivery.AckAt == nil || acked.Items[0].CanAcknowledge {
		t.Fatalf("ack was not reflected: %+v", acked)
	}
	decoded[map[string]any](t, f.request("GET", "/integration-status", "reader", "", "", ""), 403)
	decoded[map[string]any](t, f.request("GET", "/deliveries?limit=101", "reader", "", "", ""), 400)
}
