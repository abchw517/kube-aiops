package incident

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const deliverySchema = `CREATE TABLE IF NOT EXISTS diagnostic_delivery(
 id TEXT PRIMARY KEY,incident_id TEXT NOT NULL,kind TEXT NOT NULL,created INTEGER NOT NULL,
 route TEXT NOT NULL,state TEXT NOT NULL,attempts INTEGER NOT NULL DEFAULT 0,
 due INTEGER NOT NULL DEFAULT 0,ack_by TEXT NOT NULL DEFAULT '',ack_at INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS delivery_incident ON diagnostic_delivery(incident_id,created DESC);
 CREATE INDEX IF NOT EXISTS delivery_directory ON diagnostic_delivery(created DESC,id DESC);
 CREATE INDEX IF NOT EXISTS delivery_due ON diagnostic_delivery(state,due);`

var phases = map[string]string{"created": "故障已登记", "rca_expired": "RCA 租约超时", "rca_completed": "RCA 任务结束", "rca_reviewed": "RCA 已复核", "rca_receipt": "处置回执已更新"}

type Delivery struct {
	Channel  string     `json:"channel"`
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	State    string     `json:"state"`
	Attempts int        `json:"attempts"`
	Created  time.Time  `json:"created"`
	AckBy    string     `json:"ackBy,omitempty"`
	AckAt    *time.Time `json:"ackAt,omitempty"`
}
type wecomRoute struct {
	Scope    Scope  `json:"scope"`
	Endpoint string `json:"endpoint"`
}

func (r wecomRoute) key() string {
	b, _ := json.Marshal(r)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (s *Server) LoadWeCom(path string) error {
	if path == "" {
		return nil
	}
	var routes []wecomRoute
	if readConfig(path, &routes) != nil || len(routes) > 512 {
		return invalidConfig
	}
	active := map[Scope]wecomRoute{}
	for _, r := range routes {
		u, err := url.Parse(r.Endpoint)
		if err != nil || u.Scheme != "https" || u.Host != "qyapi.weixin.qq.com" || u.Path != "/cgi-bin/webhook/send" || u.RawPath != "" || u.User != nil || u.Fragment != "" || len(u.Query()) != 1 || u.Query().Get("key") == "" || u.RawQuery != u.Query().Encode() || len(u.Query()["key"]) != 1 || !fullScope(r.Scope) || active[r.Scope].Endpoint != "" {
			return invalidConfig
		}
		active[r.Scope] = r
	}
	s.Store.wecom = active
	return nil
}
func (s *Store) notify(ctx context.Context, tx *sql.Tx, i Incident, kind string) error {
	if phases[kind] == "" {
		return nil
	}
	for key, ch := range s.channels[i.Scope] {
		// Paid destinations only receive an initial P1 incident, never review progress.
		if ch.paid() && (i.Severity != "P1" || kind != "created") {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO diagnostic_delivery(id,incident_id,kind,created,route,state) VALUES(?,?,?,?,?,'pending')`, rand.Text(), i.ID, kind, nowUTC().UnixMilli(), key); err != nil {
			return err
		}
	}
	route, state := "", "local"
	if r, ok := s.wecom[i.Scope]; ok {
		route, state = r.key(), "pending"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO diagnostic_delivery(id,incident_id,kind,created,route,state) VALUES(?,?,?,?,?,?)`, rand.Text(), i.ID, kind, nowUTC().UnixMilli(), route, state)
	return err
}
func (s *Store) deliveries(ctx context.Context, id string) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,state,attempts,created,ack_by,ack_at,route FROM diagnostic_delivery WHERE incident_id=? ORDER BY created DESC,rowid DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		var d Delivery
		var created, ack int64
		var route string
		if err = rows.Scan(&d.ID, &d.Kind, &d.State, &d.Attempts, &created, &d.AckBy, &ack, &route); err != nil {
			return nil, err
		}
		d.Channel = routeChannel(route)
		d.Created = time.UnixMilli(created).UTC()
		if ack != 0 {
			at := time.UnixMilli(ack).UTC()
			d.AckAt = &at
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Server) acknowledge(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	i, err := s.visible(ctx, p, r.PathValue("id"), UpdatePermission)
	if err != nil {
		return err
	}
	if err = s.require(ctx, p, ReadPermission, i.Scope, false); err != nil {
		return err
	}
	key := r.PathValue("deliveryId")
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var kind string
	if err = tx.QueryRowContext(ctx, `UPDATE diagnostic_delivery SET ack_by=?,ack_at=? WHERE id=? AND incident_id=? AND ack_at=0 RETURNING kind`, p.Subject, nowUTC().UnixMilli(), key, i.ID).Scan(&kind); err != nil {
		if err == sql.ErrNoRows {
			return ErrConflict
		}
		return err
	}
	i.UpdatedAt = nowUTC()
	if err = s.Store.record(ctx, tx, i, p.Subject, "acknowledged", phases[kind]+" · "+key, "", ""); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	adminhttp.WriteJSON(w, map[string]bool{"acknowledged": true})
	return nil
}
func (s *Server) dispatch(ctx context.Context) {
	if s.relay != nil {
		s.dispatchShared(ctx)
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.sendNext(ctx)
		}
	}
}
func (s *Server) sendNext(ctx context.Context) {
	var id, incidentID, kind, key string
	var attempts int
	now := nowUTC()
	err := s.Store.db.QueryRowContext(ctx, `UPDATE diagnostic_delivery SET state='sending',attempts=attempts+1,due=?
 WHERE id=(SELECT id FROM diagnostic_delivery WHERE state IN ('pending','sending') AND due<=? ORDER BY created,rowid LIMIT 1)
 RETURNING id,incident_id,kind,route,attempts`, now.Add(time.Minute).UnixMilli(), now.UnixMilli()).Scan(&id, &incidentID, &kind, &key, &attempts)
	if err != nil {
		return
	}
	state := "blocked"
	limit, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	item, err := s.Store.Get(limit, incidentID)
	route, ok := s.Store.wecom[item.Scope]
	ch, extra := s.Store.channels[item.Scope][key]
	send := route.send
	maxAttempts := 3
	if extra {
		send = ch.send
		if ch.paid() {
			maxAttempts = 1
			extra = item.Severity == "P1" && kind == "created" && item.Status != Closed && item.Status != "recovered"
		}
	}
	if err == nil && (extra || ok && route.key() == key) && s.IngressScopeAllowed != nil && phases[kind] != "" {
		if allowed, e := s.IngressScopeAllowed(limit, item.Scope); e == nil && allowed {
			state = "failed"
			if attempts <= maxAttempts {
				if send(limit, s.bridgeTransport, "[kube-aiops] "+item.DisplayKey+" · "+phases[kind]+"。请登录控制台核对。") {
					state = "accepted"
				} else if attempts < maxAttempts {
					state = "pending"
				}
			}
		}
	}
	_, _ = s.Store.db.ExecContext(ctx, `UPDATE diagnostic_delivery SET state=?,due=? WHERE id=? AND attempts=? AND state='sending'`, state, now.Add(time.Duration(attempts)*time.Minute).UnixMilli(), id, attempts)
}
func (r wecomRoute) send(ctx context.Context, transport http.RoundTripper, msg string) bool {
	b, _ := json.Marshal(map[string]any{"msgtype": "text", "text": map[string]string{"content": msg}})
	req, err := http.NewRequestWithContext(ctx, "POST", r.Endpoint, bytes.NewReader(b))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: noRedirect}).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	var result struct {
		Code *int `json:"errcode"`
	}
	return err == nil && len(raw) <= 4096 && res.StatusCode == 200 && json.Unmarshal(raw, &result) == nil && result.Code != nil && *result.Code == 0
}
