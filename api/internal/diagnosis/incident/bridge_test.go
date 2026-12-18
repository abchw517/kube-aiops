package incident

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestContextBridge(t *testing.T) {
	f, body := investigationFixture(t)
	sc := Scope{EnvironmentID: "prod", BusinessID: "ops", ClusterID: "prod", Namespace: "orders"}
	var calls int
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Resource string `json:"resourceId"`
		}
		if r.Header.Get("Authorization") != "Bearer demo" || json.NewDecoder(r.Body).Decode(&input) != nil {
			t.Error("bad request")
		}
		calls++
		if r.URL.Path == "/queue" {
			input.Resource = "different"
		}
		json.NewEncoder(w).Encode(map[string]any{"value": 4, "scope": sc, "resourceId": input.Resource, "metric": contextMetrics[r.URL.Path[1:]], "observedAt": nowUTC().Add(-time.Second)})
	}))
	defer svc.Close()
	list := []contextBridge{{Scope: sc, Kind: "database", Endpoint: svc.URL + "/database", Bearer: "demo"}, {Scope: sc, Kind: "queue", Endpoint: svc.URL + "/queue", Bearer: "demo"}, {Scope: sc, Kind: "trace", Endpoint: svc.URL + "/trace", Bearer: "demo"}}
	list[2].Scope.Namespace = "elsewhere"
	file := filepath.Join(t.TempDir(), "bridge.json")
	if err := os.WriteFile(file, []byte(requestJSON(t, list)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.server.LoadBridges(file); err != nil {
		t.Fatal(err)
	}
	f.server.bridgeTransport = svc.Client().Transport
	var model bool
	f.server.Model = func(_ context.Context, _ Incident, _ string, b []byte) (string, error) {
		var payload struct {
			Facts []ContextFact `json:"contextOnly"`
		}
		if json.Unmarshal(b, &payload) != nil || len(payload.Facts) != 2 || payload.Facts[0].State != "observed" || payload.Facts[1].Value != nil {
			t.Fatalf("unexpected payload %s", b)
		}
		model = true
		return "", ErrNotFound
	}
	f.server.CompareModel = f.server.Model
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "probe", ""), 202)
	f.server.processInvestigation(t.Context())
	j, err := f.server.Store.claimRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.server.executeRCA(t.Context(), j)
	got := decoded[RCATask](t, f.request("GET", "/incidents/"+x.IncidentID+"/rca-runs/"+j.ID, "admin", "", "", ""), 200)
	if !model || calls != 2 || len(got.ContextFacts) != 2 || got.ContextFacts[1].State != "unavailable" {
		t.Fatal("scope, persistence or failure isolation", got.ContextFacts)
	}
}

func TestMappedEvidence(t *testing.T) {
	i := Incident{Scope: Scope{"prod", "shop", "ack", "orders"}, ResourceID: "db1", AnchorAt: nowUTC()}
	prof := &mcpProfile{Arguments: map[string]string{"InstanceId": "resourceId", "At": "anchorMillis"}, Result: map[string]string{"environmentId": "tags.env", "businessId": "tags.biz", "clusterId": "tags.cluster", "namespace": "tags.ns", "resourceId": "InstanceId", "observedAt": "data.time", "value": "data.count"}, TimeFormat: "unixMillis"}
	b := contextBridge{Scope: i.Scope, Connector: "approved", Tool: "lag", Kind: "database", Profile: prof}
	path := filepath.Join(t.TempDir(), "bridges.json")
	srv := &Server{}
	load := func() error {
		if err := os.WriteFile(path, []byte(requestJSON(t, []contextBridge{b})), 0600); err != nil {
			t.Fatal(err)
		}
		return srv.LoadBridges(path)
	}
	for provider := range mcpProviders {
		prof.Provider = provider
		if err := load(); err != nil {
			t.Fatal(err)
		}
		args := prof.arguments(i)
		if len(args) != 2 || args["InstanceId"] != "db1" || args["At"] != i.AnchorAt.UnixMilli() {
			t.Fatal(args)
		}
	}
	tags := map[string]string{"env": "prod", "biz": "shop", "cluster": "ack", "ns": "orders"}
	sample := map[string]any{"count": 17, "time": i.AnchorAt.UnixMilli()}
	get := func() ContextFact {
		raw, _ := json.Marshal(map[string]any{"tags": tags, "InstanceId": "db1", "data": sample, "extra": "do not project"})
		msg, e := prof.normalize(raw, contextMetrics[b.Kind])
		return b.project(i, msg, e)
	}
	if got := get(); got.State != "observed" || *got.Value != 17 || got.Metric != "waitingConnections" {
		t.Fatal(got)
	}
	tags["biz"] = "other"
	if get().Value != nil {
		t.Fatal("scope mismatch")
	}
	delete(tags, "biz")
	if get().Value != nil {
		t.Fatal("missing scope")
	}
	tags["biz"] = "shop"
	sample["count"] = "17"
	if get().Value != nil {
		t.Fatal("string passed as number")
	}
	sample["count"] = 1
	sample["time"] = i.AnchorAt.Add(-time.Hour).UnixMilli()
	if get().Value != nil {
		t.Fatal("old data")
	}
	prof.Arguments["cmd"] = "description"
	if load() == nil {
		t.Fatal("freeform text mapping")
	}
	delete(prof.Arguments, "cmd")
	prof.Result["value"] = "data.*"
	if load() == nil {
		t.Fatal("wildcard projection")
	}
}
