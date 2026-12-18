package portal

import (
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
)

// Use the real MCP client, transport, SDK and SQL driver. The dedicated
// integration fixture supplies disposable test accounts and TLS roots.
func TestDBProbeDiscovery(t *testing.T) {
	for _, driver := range []string{"mysql", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			file := os.Getenv("TEST_AIOPS_" + strings.ToUpper(driver))
			if file == "" {
				t.Skip("requires local database fixture")
			}
			raw, err := os.ReadFile(file)
			var config map[string]any
			if err != nil || json.Unmarshal(raw, &config) != nil {
				t.Fatal("test database configuration unavailable")
			}
			delete(config, "namespace")
			delete(config, "signingKey")
			sc := incident.Scope{EnvironmentID: "prod", BusinessID: "shop", ClusterID: "ack", Namespace: "orders"}
			const name = "database_lock_waiters"
			token := rand.Text() + rand.Text()
			config["token"], config["scope"], config["resourceId"] = token, sc, "orders-db"
			data, _ := json.Marshal(config)
			path := filepath.Join(t.TempDir(), "probe.json")
			if os.WriteFile(path, data, 0600) != nil {
				t.Fatal("test configuration")
			}
			handler, e := incident.NewDatabaseProbe(t.Context(), path)
			if e != nil {
				t.Fatal(e)
			}
			srv := httptest.NewServer(handler)
			defer srv.Close()
			target := mcpTarget{URL: srv.URL + "/mcp", Allowed: []string{name}, TokenEnv: "HOLMES_MCP_TOKEN_SQL"}
			t.Setenv(target.TokenEnv, "bad")
			if _, err := discoverMCP(t.Context(), target); err == nil {
				t.Fatal("accepted invalid token")
			}
			t.Setenv(target.TokenEnv, token)
			_, err = withDiscoveredTools(t.Context(), target, func(tools []string, x mcpExchangeFunc) error {
				args := map[string]any{"scope": sc, "resourceId": "orders-db", "resource": map[string]string{}, "anchor": time.Now().UTC().Format(time.RFC3339)}
				raw, err := callEvidenceTool(tools, x, name, args)
				if err != nil {
					return err
				}
				var got struct {
					Metric     string
					Value      *int64
					Scope      incident.Scope
					ResourceID string
					ObservedAt time.Time
				}
				if json.Unmarshal(raw, &got) != nil || got.Metric != "waitingConnections" || got.Scope != sc || got.ResourceID != "orders-db" || got.Value == nil || got.ObservedAt.IsZero() {
					t.Fatal("missing measurement")
				}
				args["resourceId"] = "other"
				if _, err = callEvidenceTool(tools, x, name, args); err == nil {
					t.Fatal("cross-resource response")
				}
				args["resourceId"] = "orders-db"
				args["sql"] = "invalid"
				if _, err = callEvidenceTool(tools, x, name, args); err == nil {
					t.Fatal("accepted arbitrary input")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
