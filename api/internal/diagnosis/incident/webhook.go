package incident

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const webhookSchema = `
CREATE TABLE IF NOT EXISTS diagnostic_webhook (
 id TEXT PRIMARY KEY, config TEXT NOT NULL, live TEXT NOT NULL DEFAULT '', revision INTEGER NOT NULL,
 test_revision INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL, test_token TEXT NOT NULL, test_until INTEGER NOT NULL,
 enabled INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS diagnostic_webhook_alert (
 id TEXT PRIMARY KEY, source_id TEXT NOT NULL REFERENCES diagnostic_webhook(id), started INTEGER NOT NULL,
 updated INTEGER NOT NULL, state TEXT NOT NULL, document TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS diagnostic_webhook_alert_recent ON diagnostic_webhook_alert(started DESC, id);
CREATE TABLE IF NOT EXISTS diagnostic_webhook_delivery (
 id INTEGER PRIMARY KEY, source_id TEXT NOT NULL REFERENCES diagnostic_webhook(id), received INTEGER NOT NULL,
 test INTEGER NOT NULL, result TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS diagnostic_webhook_delivery_recent ON diagnostic_webhook_delivery(source_id, received DESC, id DESC);
CREATE INDEX IF NOT EXISTS diagnostic_webhook_delivery_time ON diagnostic_webhook_delivery(received);
`

var (
	webhookInvalid  = httpError{400, "WEBHOOK_INVALID", "请检查字段映射、告警状态和事件时间。"}
	webhookUntested = httpError{409, "WEBHOOK_UNTESTED", "请先从发送端向当前草稿的测试地址投递。"}
	webhookPath     = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
)

type webhookConfig struct {
	Name        string            `json:"name"`
	Scope       Scope             `json:"scope"`
	Mapping     map[string]string `json:"mapping"`
	MinSeverity string            `json:"minSeverity"`
	Service     string            `json:"service"`
}

type webhookSource struct {
	ID           string        `json:"id"`
	Config       webhookConfig `json:"config"`
	Revision     int64         `json:"revision"`
	TestRevision int64         `json:"testRevision"`
	Enabled      bool          `json:"enabled"`
	TestUntil    time.Time     `json:"testUntil"`
	TestPath     string        `json:"testPath"`
	Path         string        `json:"path"`
	live         string
	token        string
	testToken    string
}

type WebhookAlert struct {
	ID         string    `json:"id"`
	SourceID   string    `json:"sourceId"`
	SourceName string    `json:"sourceName"`
	ExternalID string    `json:"externalId"`
	Title      string    `json:"title"`
	State      string    `json:"state"`
	Severity   string    `json:"severity"`
	Service    string    `json:"service"`
	StartedAt  time.Time `json:"startedAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Scope      Scope     `json:"scope"`
}

type webhookResult struct {
	Accepted  int            `json:"accepted"`
	Filtered  int            `json:"filtered"`
	Duplicate int            `json:"duplicate"`
	Invalid   bool           `json:"invalid"`
	Items     []WebhookAlert `json:"items,omitempty"`
}

const webhookColumns = "id, config, live, revision, test_revision, token, test_token, test_until, enabled"

func scanWebhook(scanner rowScanner) (webhookSource, error) {
	var s webhookSource
	var raw string
	var until int64
	err := scanner.Scan(&s.ID, &raw, &s.live, &s.Revision, &s.TestRevision, &s.token, &s.testToken, &until, &s.Enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	if err != nil {
		return s, err
	}
	s.TestUntil = time.UnixMilli(until).UTC()
	s.Path = "/api/v1/webhooks/alerts/" + s.ID
	s.TestPath = "/api/v1/webhooks/alerts/test/" + s.ID
	return s, json.Unmarshal([]byte(raw), &s.Config)
}

func (s *Server) registerWebhooks(mux *http.ServeMux) {
	mux.HandleFunc("GET "+base+"/webhooks", s.protect(s.listWebhooks))
	mux.HandleFunc("POST "+base+"/webhooks", s.protect(s.createWebhook))
	mux.HandleFunc("PUT "+base+"/webhooks/{id}", s.protect(s.editWebhook))
	mux.HandleFunc("POST "+base+"/webhooks/{id}/{action}", s.protect(s.webhookAction))
	mux.HandleFunc("GET "+base+"/webhooks/{id}/deliveries", s.protect(s.listWebhookDeliveries))
	mux.HandleFunc("GET "+base+"/webhook-alerts", s.protect(s.listWebhookAlerts))
}

func (s *Server) RegisterWebhookIngress(mux *http.ServeMux) {
	if s.bot != nil {
		mux.HandleFunc("GET /api/v1/webhooks/wecom", s.handleBot)
		mux.HandleFunc("POST /api/v1/webhooks/wecom", s.handleBot)
	}
	mux.HandleFunc("POST /api/v1/webhooks/alerts/{id}", s.receiveWebhook(false))
	mux.HandleFunc("POST /api/v1/webhooks/alerts/test/{id}", s.receiveWebhook(true))
}

func (s *Server) webhookPermission(ctx context.Context, p identity.Principal, code string, scope Scope) error {
	if s.Zabbix == nil {
		return upstream
	}
	if err := s.requireZabbix(ctx, p, code, ZabbixScope{Environment: scope.EnvironmentID, Business: scope.BusinessID}); err != nil {
		return err
	}
	if scope.ClusterID != "" {
		return s.require(ctx, p, code, scope, false)
	}
	return nil
}

func validWebhook(d webhookConfig) bool {
	if !utf8.ValidString(d.Name) || len(strings.TrimSpace(d.Name)) == 0 || len(d.Name) > 180 || len(d.Service) > 128 ||
		!validID(d.Scope.EnvironmentID) || !validID(d.Scope.BusinessID) ||
		(d.Scope.ClusterID != "" && !validID(d.Scope.ClusterID)) ||
		(d.Scope.Namespace != "" && (d.Scope.ClusterID == "" || !validID(d.Scope.Namespace))) ||
		!slices.Contains([]string{"", "critical", "warning"}, d.MinSeverity) || len(d.Mapping) != 8 {
		return false
	}
	for _, k := range []string{"array", "id", "title", "status", "severity", "service", "startedAt", "endedAt"} {
		v := d.Mapping[k]
		if v == "" && (k == "array" || k == "service" || k == "endedAt") {
			continue
		}
		if len(v) > 128 || !webhookPath.MatchString(v) {
			return false
		}
	}
	return true
}

func (s *Server) checkWebhookScope(ctx context.Context, d webhookConfig) error {
	if s.Zabbix == nil || s.Zabbix.ScopeActive == nil {
		return upstream
	}
	scope := ZabbixScope{Environment: d.Scope.EnvironmentID, Business: d.Scope.BusinessID}
	active, err := s.Zabbix.ScopeActive(ctx, scope)
	if err != nil {
		return err
	}
	if !active {
		return ErrBadScope
	}
	if d.Scope.ClusterID != "" {
		if d.Scope.Namespace == "" {
			if s.Zabbix.ClusterBinding == nil {
				return upstream
			}
			ok, err := s.Zabbix.ClusterBinding(ctx, scope, d.Scope.ClusterID)
			if err != nil {
				return err
			}
			if !ok {
				return ErrBadScope
			}
			return nil
		}
		if s.ResolveScope == nil {
			return upstream
		}
		resolved, err := s.ResolveScope(ctx, d.Scope)
		if err != nil {
			return err
		}
		if resolved != d.Scope {
			return ErrBadScope
		}
	}
	return nil
}

func (s *Server) webhookFor(r *http.Request, p identity.Principal, code string) (webhookSource, error) {
	d, err := scanWebhook(s.Store.db.QueryRowContext(r.Context(), "SELECT "+webhookColumns+" FROM diagnostic_webhook WHERE id=?", r.PathValue("id")))
	if err != nil {
		return d, err
	}
	err = s.webhookPermission(r.Context(), p, code, d.Config.Scope)
	if errors.Is(err, ErrForbidden) {
		err = ErrNotFound
	}
	return d, err
}

func (s *Server) visibleWebhookSources(ctx context.Context, p identity.Principal) ([]webhookSource, error) {
	if err := s.require(ctx, p, ConnectorRead, Scope{}, true); err != nil {
		return nil, err
	}
	rows, err := s.Store.db.QueryContext(ctx, "SELECT "+webhookColumns+" FROM diagnostic_webhook ORDER BY id")
	if err != nil {
		return nil, err
	}
	sources := []webhookSource{}
	for rows.Next() {
		d, err := scanWebhook(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		sources = append(sources, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(sources, func(d webhookSource) bool {
		return s.webhookPermission(ctx, p, ConnectorRead, d.Config.Scope) != nil
	}), nil
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	sources, err := s.visibleWebhookSources(r.Context(), p)
	if err != nil {
		return err
	}
	adminhttp.WriteJSON(w, map[string]any{"items": sources})
	return nil
}

func hashWebhook(value string) string {
	h := sha256.Sum256([]byte(value))
	return hex.EncodeToString(h[:])
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	var d webhookConfig
	if !adminhttp.Decode(w, r, &d) || !validWebhook(d) {
		return webhookInvalid
	}
	ctx := r.Context()
	if err := s.webhookPermission(ctx, p, ConnectorWrite, d.Scope); err != nil {
		return err
	}
	if err := s.checkWebhookScope(ctx, d); err != nil {
		return err
	}
	id, token, test := rand.Text(), rand.Text()+rand.Text(), rand.Text()+rand.Text()
	doc, _ := json.Marshal(d)
	until := nowUTC().Add(30 * time.Minute)
	_, err := s.writeWebhook(ctx, p.Subject, "webhook_source_created", id, `INSERT INTO diagnostic_webhook
	(id,config,revision,token,test_token,test_until) VALUES(?,?,1,?,?,?)`, id, string(doc), hashWebhook(token), hashWebhook(test), until.UnixMilli())
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	adminhttp.WriteJSON(w, map[string]any{"id": id, "revision": 1, "token": token, "testToken": test, "path": "/api/v1/webhooks/alerts/" + id, "testPath": "/api/v1/webhooks/alerts/test/" + id, "testUntil": until})
	return nil
}

func (s *Server) writeWebhook(ctx context.Context, actor, action, id, query string, args ...any) (bool, error) {
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	if s.Store.audit != nil {
		if err := s.Store.audit(ctx, tx, actor, action, id); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (s *Server) editWebhook(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	d, err := s.webhookFor(r, p, ConnectorWrite)
	if err != nil {
		return err
	}
	version, err := requestedVersion(r)
	if err != nil {
		return err
	}
	var next webhookConfig
	if !adminhttp.Decode(w, r, &next) || !validWebhook(next) || next.Scope != d.Config.Scope {
		return webhookInvalid
	}
	doc, _ := json.Marshal(next)
	ok, err := s.writeWebhook(r.Context(), p.Subject, "webhook_draft_saved", d.ID,
		"UPDATE diagnostic_webhook SET config=?,revision=revision+1 WHERE id=? AND revision=?", string(doc), d.ID, version)
	if err != nil {
		return err
	}
	if !ok {
		return ErrVersion
	}
	adminhttp.WriteJSON(w, map[string]int64{"revision": version + 1})
	return nil
}

func (s *Server) webhookAction(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	action := r.PathValue("action")
	code := ConnectorWrite
	if action == "preview" {
		code = ConnectorTest
	}
	d, err := s.webhookFor(r, p, code)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if action == "preview" {
		result, err := s.readWebhook(w, r, d, d.Config, false)
		if err != nil {
			return err
		}
		adminhttp.WriteJSON(w, result)
		return nil
	}
	version, err := requestedVersion(r)
	if err != nil {
		return err
	}
	if version != d.Revision {
		return ErrVersion
	}
	query, args := "", []any{}
	out := map[string]any{"id": d.ID}
	switch action {
	case "enable":
		if d.TestRevision != version {
			return webhookUntested
		}
		if err := s.checkWebhookScope(ctx, d.Config); err != nil {
			return err
		}
		query = "UPDATE diagnostic_webhook SET live=config,enabled=1 WHERE id=? AND revision=? AND test_revision=revision"
		args = []any{d.ID, version}
	case "pause":
		query = "UPDATE diagnostic_webhook SET enabled=0 WHERE id=? AND revision=?"
		args = []any{d.ID, version}
	case "rotate-test":
		test, until := rand.Text()+rand.Text(), nowUTC().Add(30*time.Minute)
		query = "UPDATE diagnostic_webhook SET test_token=?,test_until=? WHERE id=? AND revision=?"
		args = []any{hashWebhook(test), until.UnixMilli(), d.ID, version}
		out["testToken"], out["testUntil"] = test, until
	case "rotate-token":
		token := rand.Text() + rand.Text()
		query = "UPDATE diagnostic_webhook SET token=? WHERE id=? AND revision=?"
		args = []any{hashWebhook(token), d.ID, version}
		out["token"] = token
	default:
		return ErrNotFound
	}
	ok, err := s.writeWebhook(ctx, p.Subject, "webhook_"+action, d.ID, query, args...)
	if err != nil {
		return err
	}
	if !ok {
		return ErrVersion
	}
	adminhttp.WriteJSON(w, out)
	return nil
}

var webhookSlots = make(chan struct{}, 8)

func (s *Server) receiveWebhook(test bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		w.Header().Set("Cache-Control", "no-store")
		select {
		case webhookSlots <- struct{}{}:
			defer func() { <-webhookSlots }()
		default:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(429)
			return
		}
		credentials := r.Header.Values("Authorization")
		if len(credentials) != 1 || !strings.HasPrefix(credentials[0], "Bearer ") || len(credentials[0]) < 40 || len(credentials[0]) > 256 {
			w.WriteHeader(401)
			return
		}
		d, err := scanWebhook(s.Store.db.QueryRowContext(ctx, "SELECT "+webhookColumns+" FROM diagnostic_webhook WHERE id=?", r.PathValue("id")))
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				w.WriteHeader(401)
			} else {
				writeFailure(w, err)
			}
			return
		}
		expected := d.token
		if test {
			expected = d.testToken
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(hashWebhook(strings.TrimPrefix(credentials[0], "Bearer ")))) != 1 {
			w.WriteHeader(401)
			return
		}
		if test && !nowUTC().Before(d.TestUntil) || !test && !d.Enabled {
			w.WriteHeader(410)
			return
		}
		cfg := d.Config
		if !test {
			if err := json.Unmarshal([]byte(d.live), &cfg); err != nil {
				writeFailure(w, err)
				return
			}
		}
		if err := s.checkWebhookScope(ctx, cfg); err != nil {
			writeFailure(w, err)
			return
		}
		result, readErr := s.readWebhook(w, r, d, cfg, !test)
		result.Invalid = readErr != nil
		result, err = s.storeWebhookDelivery(ctx, d, test, expected, result)
		if err != nil {
			writeFailure(w, err)
			return
		}
		if readErr != nil {
			writeFailure(w, readErr)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		adminhttp.WriteJSON(w, result)
	}
}

func fieldAt(input any, path string) any {
	value := input
	for _, name := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok || name == "" {
			return nil
		}
		value = object[name]
	}
	return value
}

func (s *Server) readWebhook(w http.ResponseWriter, r *http.Request, d webhookSource, c webhookConfig, keepRecoveries bool) (webhookResult, error) {
	var result webhookResult
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		return result, httpError{415, "WEBHOOK_MEDIA_TYPE", "请发送 application/json。"}
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return result, httpError{413, "WEBHOOK_PAYLOAD_LIMIT", "单次投递不能超过 256 KiB。"}
		}
		return result, webhookInvalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, webhookInvalid
	}
	items := []any{payload}
	if path := c.Mapping["array"]; path != "" {
		var ok bool
		items, ok = fieldAt(payload, path).([]any)
		if !ok {
			return result, webhookInvalid
		}
	}
	if len(items) == 0 || len(items) > 100 {
		return result, webhookInvalid
	}
	for _, item := range items {
		str := func(key string) string {
			value := fieldAt(item, c.Mapping[key])
			if k, ok := value.(string); ok {
				return strings.TrimSpace(k)
			}
			if num, ok := value.(json.Number); ok && key == "id" {
				return num.String()
			}
			return ""
		}
		external, title, state, service := str("id"), str("title"), str("status"), str("service")
		sev := map[string]string{"critical": "critical", "high": "critical", "warning": "warning", "warn": "warning", "info": "info"}[strings.ToLower(str("severity"))]
		start, err := time.Parse(time.RFC3339Nano, str("startedAt"))
		updated := start
		if err == nil && state == "resolved" {
			updated, err = time.Parse(time.RFC3339Nano, str("endedAt"))
		}
		if external == "" || len(external) > 256 || title == "" || len(title) > 512 || len(service) > 128 || sev == "" ||
			(state != "firing" && state != "resolved") || err != nil || updated.Before(start) || updated.After(nowUTC().Add(10*time.Minute)) {
			return webhookResult{}, webhookInvalid
		}
		// The configured data scope is authoritative. Reject conflicting sender labels.
		for key, expected := range map[string]string{"environmentId": c.Scope.EnvironmentID, "businessId": c.Scope.BusinessID, "clusterId": c.Scope.ClusterID, "namespace": c.Scope.Namespace} {
			for _, path := range []string{key, "labels." + key} {
				if got := fieldAt(item, path); got != nil && got != expected {
					return webhookResult{}, webhookInvalid
				}
			}
		}
		alert := WebhookAlert{SourceID: d.ID, SourceName: c.Name, ID: hashWebhook(d.ID + "\x00" + external + "\x00" + start.UTC().Format(time.RFC3339Nano)),
			ExternalID: external, Title: title, State: state, Severity: sev, Service: service, StartedAt: start.UTC(), UpdatedAt: updated.UTC(), Scope: c.Scope}
		matches := (c.MinSeverity == "" || c.MinSeverity == sev || c.MinSeverity == "warning" && sev == "critical") && (c.Service == "" || c.Service == service)
		if !matches && (!keepRecoveries || state != "resolved") {
			result.Filtered++
			continue
		}
		result.Items = append(result.Items, alert)
	}
	result.Accepted = len(result.Items)
	return result, nil
}

func (s *Server) storeWebhookDelivery(ctx context.Context, d webhookSource, test bool, token string, result webhookResult) (webhookResult, error) {
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	now := nowUTC()
	// Take the write lock and revalidate the exact configuration and credential used to parse the payload.
	guard := "UPDATE diagnostic_webhook SET enabled=enabled WHERE id=? AND enabled=1 AND token=? AND live=?"
	args := []any{d.ID, token, d.live}
	if test {
		guard = "UPDATE diagnostic_webhook SET enabled=enabled WHERE id=? AND test_token=? AND revision=? AND test_until>?"
		args = []any{d.ID, token, d.Revision, now.UnixMilli()}
	}
	res, err := tx.ExecContext(ctx, guard, args...)
	if err != nil {
		return result, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return result, err
	}
	if count == 0 {
		return result, ErrVersion
	}
	var recent int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM diagnostic_webhook_delivery WHERE source_id=? AND received>=?", d.ID, now.Add(-time.Minute).UnixMilli()).Scan(&recent); err != nil {
		return result, err
	}
	if recent >= 120 {
		return result, httpError{429, "WEBHOOK_RATE_LIMIT", "此来源投递频率超过上限。"}
	}
	if !test {
		cfg := webhookConfig{}
		if err := json.Unmarshal([]byte(d.live), &cfg); err != nil {
			return result, err
		}
		accepted := make([]WebhookAlert, 0, len(result.Items))
		result.Accepted = 0
		for _, item := range result.Items {
			matches := (cfg.MinSeverity == "" || cfg.MinSeverity == item.Severity || cfg.MinSeverity == "warning" && item.Severity == "critical") && (cfg.Service == "" || cfg.Service == item.Service)
			if !matches {
				var known bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM diagnostic_webhook_alert WHERE id=?)", item.ID).Scan(&known); err != nil {
					return result, err
				}
				if !known {
					result.Filtered++
					continue
				}
			}
			doc, _ := json.Marshal(item)
			res, err := tx.ExecContext(ctx, `INSERT INTO diagnostic_webhook_alert(id,source_id,started,updated,state,document)
			 VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET updated=excluded.updated,state=excluded.state,document=excluded.document
			 WHERE diagnostic_webhook_alert.state='firing' AND excluded.state='resolved' AND excluded.updated>=diagnostic_webhook_alert.updated`,
				item.ID, d.ID, item.StartedAt.UnixMilli(), item.UpdatedAt.UnixMilli(), item.State, doc)
			if err != nil {
				return result, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return result, err
			}
			if n == 0 {
				result.Duplicate++
			} else {
				accepted = append(accepted, item)
			}
		}
		result.Items = accepted
		result.Accepted = len(accepted)
	} else if !result.Invalid {
		if _, err := tx.ExecContext(ctx, "UPDATE diagnostic_webhook SET test_revision=revision WHERE id=?", d.ID); err != nil {
			return result, err
		}
	}
	summary := result
	summary.Items = nil
	doc, _ := json.Marshal(summary)
	if _, err := tx.ExecContext(ctx, "INSERT INTO diagnostic_webhook_delivery(source_id,received,test,result) VALUES(?,?,?,?)", d.ID, now.UnixMilli(), test, doc); err != nil {
		return result, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM diagnostic_webhook_delivery WHERE received < ?", now.AddDate(0, 0, -7).UnixMilli()); err != nil {
		return result, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM diagnostic_webhook_alert WHERE started < ? AND state='resolved'", now.AddDate(0, 0, -90).UnixMilli()); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Server) listWebhookDeliveries(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	d, err := s.webhookFor(r, p, ConnectorRead)
	if err != nil {
		return err
	}
	rows, err := s.Store.db.QueryContext(r.Context(), "SELECT received,test,result FROM diagnostic_webhook_delivery WHERE source_id=? ORDER BY received DESC,id DESC LIMIT 30", d.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type delivery struct {
		ReceivedAt time.Time     `json:"receivedAt"`
		Test       bool          `json:"test"`
		Result     webhookResult `json:"result"`
	}
	items := []delivery{}
	for rows.Next() {
		var received int64
		var raw string
		var item delivery
		if err := rows.Scan(&received, &item.Test, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &item.Result); err != nil {
			return err
		}
		item.ReceivedAt = time.UnixMilli(received).UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items, "testRevision": d.TestRevision})
	return nil
}

func (s *Server) listWebhookAlerts(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	sources, err := s.visibleWebhookSources(ctx, p)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	ids := []string{}
	for _, source := range sources {
		scope := source.Config.Scope
		if id := q.Get("sourceId"); id != "" && id != source.ID {
			continue
		}
		if (q.Get("clusterId") != "" && q.Get("clusterId") != scope.ClusterID) ||
			(q.Get("environmentId") != "" && q.Get("environmentId") != scope.EnvironmentID) ||
			(q.Get("businessId") != "" && q.Get("businessId") != scope.BusinessID) {
			continue
		}
		ids = append(ids, source.ID)
	}
	scope, _ := json.Marshal(ids)
	rows, err := s.Store.db.QueryContext(ctx, `SELECT document FROM diagnostic_webhook_alert
		WHERE started>=? AND source_id IN (SELECT value FROM json_each(?)) ORDER BY started DESC,id LIMIT 5001`,
		nowUTC().AddDate(0, 0, -90).UnixMilli(), string(scope))
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []WebhookAlert{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var item WebhookAlert
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	truncated := len(items) > 5000
	if truncated {
		items = items[:5000]
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items, "truncated": truncated})
	return nil
}
