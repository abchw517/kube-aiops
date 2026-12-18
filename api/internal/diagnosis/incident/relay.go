package incident

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

type databaseConnection struct {
	Driver   string `json:"driver"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// The Portal owns incident state. Only the redacted delivery envelope crosses
// into the shared queue. Workers cannot query the Portal's SQLite database.
type relayConfig struct {
	databaseConnection
	Namespace  string `json:"namespace"`
	SigningKey string `json:"signingKey"`
}
type relay struct {
	db  *sql.DB
	pg  bool
	ns  string
	key []byte
}
type dispatchJob struct {
	ID, Route, Display, Phase, MAC, Lease string
	Attempts                              int
}

var sqlName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,63}$`)
var eventName = regexp.MustCompile(`^INC-[0-9]{4}-[0-9]{5,20}$`)

func (s *Server) LoadRelay(ctx context.Context, path string) error {
	if path == "" {
		return nil
	}
	var c relayConfig
	if readConfig(path, &c) != nil {
		return invalidConfig
	}
	secret, err := base64.StdEncoding.DecodeString(c.SigningKey)
	if err != nil || len(secret) != 32 || !sqlName.MatchString(c.Namespace) {
		return invalidConfig
	}
	db, err := openIntegrationDB(c.databaseConnection)
	if err != nil {
		return err
	}
	r := &relay{db: db, pg: c.Driver == "postgres", ns: c.Namespace, key: secret}
	limit, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = r.migrate(limit); err != nil {
		db.Close()
		return errors.New("shared delivery database unavailable")
	}
	s.relay = r
	go func() { <-ctx.Done(); db.Close() }()
	return nil
}
func (r *relay) migrate(ctx context.Context) error {
	ddl := `CREATE TABLE IF NOT EXISTS aiops_delivery_v1 (
 tenant VARCHAR(64) NOT NULL, delivery_id VARCHAR(64) NOT NULL, route_hash VARCHAR(96) NOT NULL,
 display_key VARCHAR(32) NOT NULL, phase VARCHAR(32) NOT NULL, signature VARCHAR(64) NOT NULL,
 status VARCHAR(16) NOT NULL, lease VARCHAR(64) NOT NULL, attempts INTEGER NOT NULL,
 due BIGINT NOT NULL, permit_until BIGINT NOT NULL, PRIMARY KEY(tenant,delivery_id)`
	if !r.pg {
		ddl += ", INDEX delivery_work(tenant,status,due)) ENGINE=InnoDB DEFAULT CHARACTER SET ascii COLLATE ascii_bin"
	} else {
		ddl += ")"
	}
	if !r.pg {
		_, err := r.db.ExecContext(ctx, ddl)
		return err
	}
	// Serialize first boot when multiple replicas initialize the same schema.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{"SELECT pg_advisory_xact_lock(936707318)", ddl, "CREATE INDEX IF NOT EXISTS delivery_work ON aiops_delivery_v1(tenant,status,due)"} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (r *relay) q(sql string) string {
	if !r.pg {
		return sql
	}
	var index int
	q := sql
	var b strings.Builder
	for _, c := range q {
		if c == '?' {
			index++
			b.WriteString("$" + strconv.Itoa(index))
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}
func (r *relay) sign(j dispatchJob) string {
	m := hmac.New(sha256.New, r.key)
	fmt.Fprintf(m, "%s\x00%s\x00%s\x00%s\x00%s", r.ns, j.ID, j.Route, j.Display, j.Phase)
	return fmt.Sprintf("%x", m.Sum(nil))
}
func (r *relay) clock(ctx context.Context) (int64, error) {
	query := "SELECT CAST(UNIX_TIMESTAMP() AS SIGNED)"
	if r.pg {
		query = "SELECT floor(extract(epoch FROM clock_timestamp()))::bigint"
	}
	var n int64
	err := r.db.QueryRowContext(ctx, query).Scan(&n)
	return n, err
}

// Reconcile retries are idempotent. A stopped producer cannot authorize new
// dispatches indefinitely. Already issued permits expire after 30 seconds.
func (r *relay) sync(ctx context.Context, j dispatchJob, allow bool) (string, int, error) {
	now, err := r.clock(ctx)
	if err != nil {
		return "", 0, err
	}
	state, until := "pending", now+30
	if !allow {
		state, until = "blocked", 0
	}
	query := `INSERT INTO aiops_delivery_v1 (tenant,delivery_id,route_hash,display_key,phase,signature,status,lease,attempts,due,permit_until)
 VALUES(?,?,?,?,?,?,?,'',0,?,?) `
	if r.pg {
		query += "ON CONFLICT(tenant,delivery_id) DO NOTHING"
	} else {
		query += "ON DUPLICATE KEY UPDATE delivery_id=delivery_id"
	}
	mac := r.sign(j)
	if _, err = r.db.ExecContext(ctx, r.q(query), r.ns, j.ID, j.Route, j.Display, j.Phase, mac, state, now, until); err != nil {
		return "", 0, err
	}
	_, err = r.db.ExecContext(ctx, r.q("UPDATE aiops_delivery_v1 SET permit_until=?,status=? WHERE tenant=? AND delivery_id=? AND signature=? AND status='pending'"), until, state, r.ns, j.ID, mac)
	if err != nil {
		return "", 0, err
	}
	var count int
	var sig string
	err = r.db.QueryRowContext(ctx, r.q("SELECT status,attempts,signature FROM aiops_delivery_v1 WHERE tenant=? AND delivery_id=?"), r.ns, j.ID).Scan(&state, &count, &sig)
	if err == nil && sig != mac {
		return "", 0, ErrConflict
	}
	return state, count, err
}
func (r *relay) claim(ctx context.Context) (dispatchJob, error) {
	var j dispatchJob
	now, err := r.clock(ctx)
	if err != nil {
		return j, err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return j, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, r.q(`SELECT delivery_id,route_hash,display_key,phase,signature,attempts FROM aiops_delivery_v1
 WHERE tenant=? AND due<=? AND ((status='pending' AND permit_until>?) OR status='sending')
 ORDER BY due,delivery_id LIMIT 1 FOR UPDATE SKIP LOCKED`), r.ns, now, now).Scan(&j.ID, &j.Route, &j.Display, &j.Phase, &j.MAC, &j.Attempts)
	if err != nil {
		return j, err
	}
	j.Lease = rand.Text()
	result, err := tx.ExecContext(ctx, r.q(`UPDATE aiops_delivery_v1 SET status='sending',lease=?,due=?,attempts=attempts+1
 WHERE tenant=? AND delivery_id=? AND permit_until>? AND attempts<3`), j.Lease, now+45, r.ns, j.ID, now)
	if err != nil {
		return j, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		_, err = tx.ExecContext(ctx, r.q("UPDATE aiops_delivery_v1 SET status=CASE WHEN attempts>=3 OR route_hash LIKE 'sms:%' OR route_hash LIKE 'voice:%' THEN 'failed' ELSE 'pending' END,lease='' WHERE tenant=? AND delivery_id=?"), r.ns, j.ID)
		if err != nil {
			return j, err
		}
		if err = tx.Commit(); err != nil {
			return j, err
		}
		return j, sql.ErrNoRows
	}
	j.Attempts++
	return j, tx.Commit()
}
func (r *relay) finish(ctx context.Context, j dispatchJob, status string) error {
	now, err := r.clock(ctx)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, r.q(`UPDATE aiops_delivery_v1 SET status=?,lease='',due=? WHERE tenant=? AND delivery_id=? AND status='sending' AND lease=?`), status, now+int64(j.Attempts*60), r.ns, j.ID, j.Lease)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Server) relayNext(ctx context.Context) error {
	var job dispatchJob
	var incidentID string
	now := nowUTC()
	err := s.Store.db.QueryRowContext(ctx, `UPDATE diagnostic_delivery SET state='delegated',due=? WHERE id=(
 SELECT id FROM diagnostic_delivery WHERE state IN ('pending','delegated') AND due<=? ORDER BY due,rowid LIMIT 1)
 RETURNING id,incident_id,kind,route`, now.Add(5*time.Second).UnixMilli(), now.UnixMilli()).Scan(&job.ID, &incidentID, &job.Phase, &job.Route)
	if err != nil {
		return err
	}
	item, err := s.Store.Get(ctx, incidentID)
	if err != nil {
		return err
	}
	job.Display = item.DisplayKey
	a, ok := s.Store.wecom[item.Scope]
	extra, has := s.Store.channels[item.Scope][job.Route]
	allowed := (ok && a.key() == job.Route || has) && s.IngressScopeAllowed != nil && phases[job.Phase] != ""
	if allowed {
		allowed, err = s.IngressScopeAllowed(ctx, item.Scope)
		if err != nil {
			return err
		}
	}
	if extra.paid() && (item.Severity != "P1" || job.Phase != "created" || item.Status == Closed || item.Status == "recovered") {
		allowed = false
	}
	state, count, err := s.relay.sync(ctx, job, allowed)
	if err != nil {
		return err
	}
	switch state {
	case "accepted", "blocked", "failed":
	default:
		state = "delegated"
	}
	_, err = s.Store.db.ExecContext(ctx, "UPDATE diagnostic_delivery SET state=?,attempts=? WHERE id=? AND state='delegated'", state, count, job.ID)
	return err
}
func (s *Server) dispatchShared(ctx context.Context) {
	for ctx.Err() == nil {
		for range 64 {
			limit, cancel := context.WithTimeout(ctx, 6*time.Second)
			err := s.relayNext(limit)
			cancel()
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
					slog.Warn("shared delivery sync delayed")
				}
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func (s *Server) workOnce(ctx context.Context) error {
	j, err := s.relay.claim(ctx)
	if err != nil {
		return err
	}
	status := "blocked"
	if hmac.Equal([]byte(s.relay.sign(j)), []byte(j.MAC)) && eventName.MatchString(j.Display) && phases[j.Phase] != "" {
		msg := "[kube-aiops] " + j.Display + " · " + phases[j.Phase] + "。请登录控制台核对。"
		attempt, stop := context.WithTimeout(ctx, 6*time.Second)
		for _, route := range s.Store.wecom {
			if j.Route == route.key() {
				status = deliveryResult(route.send(attempt, s.bridgeTransport, msg), j.Attempts, 3)
				break
			}
		}
		for _, routes := range s.Store.channels {
			if ch, ok := routes[j.Route]; ok {
				if ch.paid() && j.Attempts > 1 {
					status = "failed"
				} else {
					max := 3
					if ch.paid() {
						max = 1
					}
					status = deliveryResult(ch.send(attempt, s.bridgeTransport, msg), j.Attempts, max)
				}
				break
			}
		}
		stop()
	}
	return s.relay.finish(ctx, j, status)
}
func deliveryResult(sent bool, n, max int) string {
	if sent {
		return "accepted"
	}
	if n >= max {
		return "failed"
	}
	return "pending"
}
func RunRelay(ctx context.Context, db, channels, wecom string) error {
	s := Server{Store: &Store{}}
	if db == "" || s.LoadChannels(channels) != nil || s.LoadWeCom(wecom) != nil || len(s.Store.channels)+len(s.Store.wecom) == 0 {
		return invalidConfig
	}
	if err := s.LoadRelay(ctx, db); err != nil {
		return err
	}
	for ctx.Err() == nil {
		err := s.workOnce(ctx)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			slog.Warn("delivery worker unavailable")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	return nil
}

// openIntegrationDB does not migrate or grant access to any schema.
func openIntegrationDB(c databaseConnection) (*sql.DB, error) {
	if !sqlName.MatchString(c.Database) || c.Port < 1 || c.Port > 65535 || c.Host == "" || c.User == "" || c.Password == "" {
		return nil, invalidConfig
	}
	var err error
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	var db *sql.DB
	switch c.Driver {
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.User = c.User
		cfg.Passwd = c.Password
		cfg.Net = "tcp"
		cfg.Addr = addr
		cfg.DBName = c.Database
		cfg.TLSConfig = "true"
		cfg.Timeout = 4 * time.Second
		cfg.ReadTimeout = 6 * time.Second
		cfg.WriteTimeout = 6 * time.Second
		conn, e := mysql.NewConnector(cfg)
		if e != nil {
			return nil, invalidConfig
		}
		db = sql.OpenDB(conn)
	case "postgres":
		u := url.URL{Scheme: "postgres", User: url.UserPassword(c.User, c.Password), Host: addr, Path: "/" + c.Database, RawQuery: "sslmode=verify-full&connect_timeout=4"}
		db, err = sql.Open("postgres", u.String())
		if err != nil {
			return nil, invalidConfig
		}
	default:
		return nil, invalidConfig
	}
	db.SetMaxOpenConns(6)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(10 * time.Minute)
	return db, nil
}
