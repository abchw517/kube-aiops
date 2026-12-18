package incident

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Supply dedicated, disposable database settings. Never use the production namespace.
func TestSharedRelay(t *testing.T) {
	for _, driver := range []string{"mysql", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			path := os.Getenv("TEST_AIOPS_" + strings.ToUpper(driver))
			if path == "" {
				t.Skip("external relay fixture not configured")
			}
			var config relayConfig
			if readConfig(path, &config) != nil || config.Driver != driver {
				t.Fatal("invalid fixture")
			}
			config.Namespace = "fixture_" + rand.Text()
			path = filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(requestJSON(t, config)), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f, body := investigationFixture(t)
			scope := Scope{"prod", "ops", "prod", "orders"}
			route := wecomRoute{Scope: scope, Endpoint: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test"}
			var calls atomic.Int64
			init := func(s *Server) {
				if e := s.LoadRelay(ctx, path); e != nil {
					t.Fatal(e)
				}
				s.Store.wecom = map[Scope]wecomRoute{scope: route}
				s.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
				s.bridgeTransport = fakeWecom(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`))}, nil
				})
			}
			init(f.server)
			a, b := &Server{Store: &Store{}}, &Server{Store: &Store{}}
			init(a)
			init(b)
			r := f.server.relay
			defer r.db.Exec(r.q("DELETE FROM aiops_delivery_v1 WHERE tenant=?"), r.ns)
			x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "test-alert", ""), 202)
			if err := f.server.relayNext(ctx); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			for _, s := range []*Server{a, b} {
				wg.Go(func() {
					if e := s.workOnce(ctx); e != nil && !errors.Is(e, sql.ErrNoRows) {
						t.Error(e)
					}
				})
			}
			wg.Wait()
			if calls.Load() != 1 {
				t.Fatal("duplicate dispatch", calls.Load())
			}
			if _, e := f.db.Exec("UPDATE diagnostic_delivery SET due=0"); e != nil {
				t.Fatal(e)
			}
			if err := f.server.relayNext(ctx); err != nil {
				t.Fatal(err)
			}
			list, e := f.server.Store.deliveries(ctx, x.IncidentID)
			if e != nil || len(list) != 1 || list[0].State != "accepted" {
				t.Fatal("missing accepted state", e)
			}
			job := dispatchJob{ID: rand.Text(), Route: route.key(), Display: "INC-2026-00002", Phase: "created"}
			if _, _, err := r.sync(ctx, job, true); err != nil {
				t.Fatal(err)
			}
			lost, e := a.relay.claim(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = r.db.Exec(r.q("UPDATE aiops_delivery_v1 SET due=0 WHERE tenant=? AND delivery_id=?"), r.ns, job.ID); e != nil {
				t.Fatal(e)
			}
			if e = b.workOnce(ctx); e != nil {
				t.Fatal(e)
			}
			if e = a.relay.finish(ctx, lost, "failed"); e != ErrConflict {
				t.Fatal("stale lease", e)
			}
			state, n, e := r.sync(ctx, job, true)
			if e != nil || state != "accepted" || n != 2 || calls.Load() != 2 {
				t.Fatal("takeover", state, n, e)
			}
			job.ID = rand.Text()
			if _, _, e = r.sync(ctx, job, true); e != nil {
				t.Fatal(e)
			}
			if _, e = r.db.Exec(r.q("UPDATE aiops_delivery_v1 SET permit_until=0 WHERE tenant=? AND delivery_id=?"), r.ns, job.ID); e != nil {
				t.Fatal(e)
			}
			if _, e = a.relay.claim(ctx); !errors.Is(e, sql.ErrNoRows) {
				t.Fatal("expired permit", e)
			}
			if state, _, e = r.sync(ctx, job, false); e != nil || state != "blocked" {
				t.Fatal("revoked route", e)
			}
			if _, e = b.relay.claim(ctx); !errors.Is(e, sql.ErrNoRows) {
				t.Fatal("blocked route", e)
			}
		})
	}
}
