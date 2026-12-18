package incident

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Run only against the disposable integration databases. Assert a real waiter,
// not merely that the monitoring SQL parses on both dialects.
func TestProbeWaiters(t *testing.T) {
	for _, driver := range []string{"mysql", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			file := os.Getenv("TEST_AIOPS_" + strings.ToUpper(driver))
			if file == "" {
				t.Skip("requires a local disposable test database")
			}
			var cfg relayConfig
			if readConfig(file, &cfg) != nil {
				t.Fatal("config")
			}
			db, err := openIntegrationDB(cfg.databaseConnection)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			table := "wait_fixture_" + strings.ToLower(rand.Text())
			if _, err = db.ExecContext(ctx, "CREATE TABLE "+table+" (id INTEGER PRIMARY KEY, v INTEGER)"); err != nil {
				t.Fatal(err)
			}
			defer db.ExecContext(ctx, "DROP TABLE "+table)
			if _, err = db.ExecContext(ctx, "INSERT INTO "+table+" VALUES(1,0)"); err != nil {
				t.Fatal(err)
			}
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			sql := "UPDATE " + table + " SET v=1 WHERE id=1"
			if _, err = tx.ExecContext(ctx, sql); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { _, err := db.ExecContext(ctx, sql); done <- err }()
			var n int64
			for range 60 {
				n, err = countLockWaiters(ctx, db, driver)
				if err != nil || n > 0 {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if errTx := tx.Rollback(); errTx != nil {
				t.Fatal(errTx)
			}
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if err != nil || n < 1 {
				t.Fatal("missing lock wait", n, err)
			}
		})
	}
}

func TestBoundProbeHTTP(t *testing.T) {
	cfg := probeConfig{Scope: Scope{"prod", "ops", "ack", "shop"}, Token: rand.Text() + rand.Text(), ResourceID: "asset"}
	var calls atomic.Int64
	srv := httptest.NewTLSServer(databaseTool(cfg, func(context.Context) (int64, error) { calls.Add(1); return 7, nil }))
	defer srv.Close()
	post := func(id, token string) (int, bool) {
		args := databaseInput{Scope: cfg.Scope, ResourceID: id, Anchor: time.Now().Format(time.RFC3339)}
		body := requestJSON(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "database_lock_waiters", "arguments": args}})
		req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var reply struct {
			Result struct {
				Structured databaseResult `json:"structuredContent"`
			}
		}
		err = json.NewDecoder(res.Body).Decode(&reply)
		v := reply.Result.Structured
		return res.StatusCode, err == nil && v.Value == 7 && v.Scope == cfg.Scope && v.ResourceID == cfg.ResourceID
	}
	if status, _ := post("asset", "wrong"); status != 401 {
		t.Fatal(status)
	}
	if _, ok := post("unexpected", cfg.Token); ok || calls.Load() != 0 {
		t.Fatal("queried unbound resource")
	}
	if status, ok := post("asset", cfg.Token); status != 200 || !ok || calls.Load() != 1 {
		t.Fatal("missing aggregate", status)
	}
}
