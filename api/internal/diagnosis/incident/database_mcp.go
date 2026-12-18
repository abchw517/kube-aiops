package incident

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// One credential, one resource binding. Never accept a DSN, SQL expression,
// credentials or a schema name from a client.
type probeConfig struct {
	databaseConnection
	Scope      Scope  `json:"scope"`
	ResourceID string `json:"resourceId"`
	Token      string `json:"token"`
}
type databaseInput struct {
	Scope      Scope               `json:"scope"`
	ResourceID string              `json:"resourceId"`
	Resource   finding.ResourceRef `json:"resource"`
	Anchor     string              `json:"anchor"`
}
type databaseResult struct {
	Scope      Scope  `json:"scope"`
	ResourceID string `json:"resourceId"`
	Metric     string `json:"metric"`
	ObservedAt string `json:"observedAt"`
	Value      int64  `json:"value"`
}

var errProbe = errors.New("database observation unavailable")

func countLockWaiters(ctx context.Context, db *sql.DB, driver string) (int64, error) {
	// Do not interpret lack of visibility as a measurement of zero.
	q := `SELECT CASE WHEN pg_has_role(current_user,'pg_read_all_stats','USAGE')
 THEN COUNT(*) END FROM pg_catalog.pg_stat_activity
 WHERE datname=current_database() AND wait_event_type='Lock' AND backend_type='client backend'`
	if driver == "mysql" {
		q = `SELECT CASE WHEN @@performance_schema=1 THEN COUNT(DISTINCT w.REQUESTING_THREAD_ID) END
 FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l
 ON l.ENGINE=w.ENGINE AND l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID
 WHERE l.OBJECT_SCHEMA=DATABASE()`
	}
	var n int64
	if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
		return 0, errProbe
	}
	return n, nil
}

// NewDatabaseProbe exposes only an aggregate observation. Its process has no
// Portal database, deployment or Kubernetes credentials.
func NewDatabaseProbe(ctx context.Context, path string) (http.Handler, error) {
	var c probeConfig
	if readConfig(path, &c) != nil || !fullScope(c.Scope) || len(c.ResourceID) == 0 || len(c.ResourceID) > 1024 || len(c.Token) < 32 || strings.ContainsAny(c.Token, " \r\n\t") {
		return nil, invalidConfig
	}
	db, err := openIntegrationDB(c.databaseConnection)
	if err != nil {
		return nil, invalidConfig
	}
	limit, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if _, err = countLockWaiters(limit, db, c.Driver); err != nil {
		db.Close()
		return nil, errProbe
	}
	context.AfterFunc(ctx, func() { db.Close() })
	return databaseTool(c, func(ctx context.Context) (int64, error) { return countLockWaiters(ctx, db, c.Driver) }), nil
}

func databaseTool(c probeConfig, read func(context.Context) (int64, error)) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "kube-aiops-db-mcp", Version: "1"}, nil)
	tool := &mcp.Tool{Name: "database_lock_waiters", Description: "读取已绑定数据库中等待锁的连接数", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in databaseInput) (*mcp.CallToolResult, databaseResult, error) {
		if in.Scope != c.Scope || in.ResourceID != c.ResourceID || in.Resource.Namespace != "" && in.Resource.Namespace != c.Scope.Namespace {
			return nil, databaseResult{}, errProbe
		}
		limit, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		n, err := read(limit)
		if err != nil {
			return nil, databaseResult{}, errProbe
		}
		return nil, databaseResult{c.Scope, c.ResourceID, contextMetrics["database"], nowUTC().Format(time.RFC3339Nano), n}, nil
	})
	sdk := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/mcp" || r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Origin") != "" {
			http.NotFound(w, r)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.Token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		sdk.ServeHTTP(w, r)
	})
}
