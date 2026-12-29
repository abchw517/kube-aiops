package incident

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// The occurrence key is shared across clients. A request key is private to a principal.
const investigationSchema = `
CREATE TABLE IF NOT EXISTS diagnostic_investigation (
 id TEXT PRIMARY KEY, occurrence TEXT NOT NULL UNIQUE, incident_id TEXT NOT NULL UNIQUE,
 alert BLOB NOT NULL, actor BLOB NOT NULL, state TEXT NOT NULL, run_id TEXT NOT NULL DEFAULT '',
 created INTEGER NOT NULL, lease_until INTEGER NOT NULL DEFAULT 0, lease TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS investigation_queue ON diagnostic_investigation(state,lease_until,created);
CREATE TABLE IF NOT EXISTS diagnostic_investigation_key (
 requester TEXT NOT NULL, key TEXT NOT NULL, occurrence TEXT NOT NULL, PRIMARY KEY(requester,key)
);
`

type alertRef struct {
	Source     string    `json:"source"`
	SourceID   string    `json:"sourceId"`
	ID         string    `json:"id"`
	Occurrence time.Time `json:"occurrence"`
}

type investigation struct {
	ID         string `json:"investigationId"`
	IncidentID string `json:"incidentId"`
	RunID      string `json:"runId,omitempty"`
	State      string `json:"state"`
	Reused     bool   `json:"reused"`
}

func (s *Server) registerInvestigations(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/diagnostics/investigations", s.protect(s.startInvestigation))
	mux.HandleFunc("GET /api/v1/diagnostics/investigations/{id}", s.protect(s.getInvestigation))
}

func (s *Server) investigationAccess(ctx context.Context, p identity.Principal, scope Scope, host bool) error {
	if s.InvestigationEnabled != nil && !s.InvestigationEnabled(scope) {
		return httpError{403, "INVESTIGATION_DISABLED", "当前业务未启用一键分析。"}
	}
	if !fullScope(scope) && !(host && scope.EnvironmentID != "" && scope.BusinessID != "" && scope.ClusterID == "" && scope.Namespace == "") {
		return httpError{409, "SCOPE_UNRESOLVED", "当前告警缺少业务、集群或命名空间归属，请先核对来源映射。"}
	}
	for _, code := range []string{CreatePermission, ReadPermission, EvidencePermission, CorrelatePermission, RCARead, RCARun} {
		if err := s.require(ctx, p, code, scope, false); err != nil {
			return err
		}
	}
	return nil
}

// Resolve the original alert under the current permission set. Clients never supply a cluster or a pod.
func (s *Server) resolveAlert(ctx context.Context, p identity.Principal, a alertRef) (Incident, error) {
	var empty Incident
	if a.Source == "zabbix" {
		h, err := s.hostAlert(ctx, p, a)
		if err != nil {
			return empty, err
		}
		item := h.incident()
		if item.Title == "" || item.Resource.Name == "" {
			return empty, ErrConflict
		}
		return item, s.investigationAccess(ctx, p, item.Scope, true)
	}
	if a.Source != "alertmanager" && a.Source != "webhook" || a.Occurrence.IsZero() {
		return empty, badInput
	}
	scope, raw, err := s.healthSnapshot(ctx, p, a.Source, a.SourceID, a.ID, true)
	if err != nil {
		return empty, err
	}
	target := Scope{EnvironmentID: scope.Environment, BusinessID: scope.Business, ClusterID: scope.Cluster, Namespace: scope.Namespace}
	if err = s.investigationAccess(ctx, p, target, false); err != nil {
		return empty, err
	}
	req := CreateRequest{Scope: target}
	var name, sev string
	var ts time.Time
	switch row := raw.(type) {
	case ObservabilityAlert:
		if row.State != "active" {
			return empty, ErrConflict
		}
		name, sev = row.Title, row.Severity
		ts, _ = time.Parse(time.RFC3339Nano, row.StartedAt)
		if row.TargetPod != "" {
			req.Resource.Kind = "Pod"
			req.Resource.Name = row.TargetPod
		}
	case WebhookAlert:
		if row.State != "firing" {
			return empty, ErrConflict
		}
		var enabled bool
		if err = s.Store.db.QueryRowContext(ctx, "SELECT enabled FROM diagnostic_webhook WHERE id=?", a.SourceID).Scan(&enabled); err != nil || !enabled {
			return empty, ErrNotFound
		}
		name, sev, ts = row.Title, row.Severity, row.StartedAt
	default:
		return empty, ErrNotFound
	}
	if !ts.Equal(a.Occurrence) || ts.After(nowUTC().Add(10*time.Minute)) {
		return empty, ErrConflict
	}
	item, err := s.Resolve(ctx, p, req)
	if err != nil {
		return empty, err
	}
	if item.Scope != target {
		return empty, ErrBadScope
	}
	item.Title = cleanText(name, 240)
	if item.Title == "" {
		return empty, badInput
	}
	item.Severity = "P2"
	switch sev {
	case "critical":
		item.Severity = "P1"
	case "info":
		item.Severity = "P3"
	}
	item.Status = Pending
	item.Source = a.Source
	item.FirstSeen = ts.UTC().Truncate(time.Millisecond)
	item.LastSeen, item.AnchorAt = item.FirstSeen, item.FirstSeen
	item.CreatedAt = nowUTC()
	item.UpdatedAt = item.CreatedAt
	return item, nil
}

func occurrenceKey(a alertRef, i Incident) string {
	a.Occurrence = a.Occurrence.UTC()
	key, _ := json.Marshal([]any{a, i.Scope, i.ResourceID})
	return fmt.Sprintf("%x", sha256.Sum256(key))
}

func (s *Server) startInvestigation(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	var ref alertRef
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !validID(keys[0]) || len(keys[0]) > 128 || !adminhttp.Decode(w, r, &ref) {
		return badInput
	}
	if err := s.require(ctx, p, CreatePermission, Scope{}, true); err != nil {
		return err
	}
	item, err := s.resolveAlert(ctx, p, ref)
	if err != nil {
		return err
	}
	x, err := s.Store.acceptInvestigation(ctx, p, keys[0], ref, item)
	if err != nil {
		return err
	}
	w.Header().Set("Location", base+"/investigations/"+x.ID)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	adminhttp.WriteJSON(w, x)
	return nil
}

func (s *Store) acceptInvestigation(ctx context.Context, p identity.Principal, key string, a alertRef, item Incident) (investigation, error) {
	return s.acceptFrom(ctx, p, key, a, item, false)
}
func (s *Store) acceptFrom(ctx context.Context, p identity.Principal, key string, a alertRef, item Incident, bot bool) (investigation, error) {
	var x investigation
	occ := occurrenceKey(a, item)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	// Lock before reading. Competing requests, including those from other users, share one event.
	who := p.Provider + "\x00" + p.Subject
	var previous string
	if err = tx.QueryRowContext(ctx, `INSERT INTO diagnostic_investigation_key VALUES(?,?,?)
 ON CONFLICT(requester,key) DO UPDATE SET occurrence=occurrence RETURNING occurrence`, who, key, occ).Scan(&previous); err != nil {
		return x, err
	}
	if previous != occ {
		return x, ErrConflict
	}
	raw, _ := json.Marshal(a)
	actor, err := json.Marshal(actorFor(p))
	if err != nil {
		return x, err
	}
	item.ID = rand.Text()
	result, err := tx.ExecContext(ctx, `INSERT INTO diagnostic_investigation(id,occurrence,incident_id,alert,actor,state,created) VALUES (?,?,?,?,?,'pending',?) ON CONFLICT(occurrence) DO NOTHING`, rand.Text(), occ, item.ID, raw, actor, item.CreatedAt.UnixMilli())
	if err != nil {
		return x, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return x, err
	}
	if n > 0 {
		if bot {
			if _, err = tx.ExecContext(ctx, "INSERT INTO diagnostic_bot_origin(incident_id) VALUES(?)", item.ID); err != nil {
				return x, err
			}
		}
		item, err = insert(ctx, tx, item)
		if err != nil {
			return x, err
		}
		if err = s.record(ctx, tx, item, p.Subject, "created", "告警一键调查 · "+a.Source, "", item.Status); err != nil {
			return x, err
		}
	}
	x.Reused = n == 0
	if err = tx.QueryRowContext(ctx, investigationQuery+" WHERE v.occurrence=?", occ).Scan(&x.ID, &x.IncidentID, &x.State, &x.RunID); err != nil {
		return x, err
	}
	return x, tx.Commit()
}

const investigationQuery = `SELECT v.id,v.incident_id,COALESCE(j.state,v.state),COALESCE(j.id,'') FROM diagnostic_investigation v
 LEFT JOIN diagnostic_rca_run j ON j.id=(SELECT r.id FROM diagnostic_rca_run r WHERE r.incident_id=v.incident_id ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1)`

func (s *Server) getInvestigation(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	var x investigation
	if err := s.Store.db.QueryRowContext(r.Context(), investigationQuery+" WHERE v.id=?", r.PathValue("id")).Scan(&x.ID, &x.IncidentID, &x.State, &x.RunID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err := s.rcaIncident(r.Context(), p, x.IncidentID, RCARead); err != nil {
		return err
	}
	adminhttp.WriteJSON(w, x)
	return nil
}

func (s *Server) runInvestigations(ctx context.Context) {
	if s.bot != nil || s.smart != nil {
		go s.investigationLane(ctx, botLane)
		s.investigationLane(ctx, consoleLane)
		return
	}
	s.investigationLane(ctx, allLanes)
}
func (s *Server) investigationLane(ctx context.Context, lane queueLane) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		if s.processInvestigationLane(ctx, lane) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) processInvestigation(parent context.Context) bool {
	return s.processInvestigationLane(parent, allLanes)
}
func (s *Server) processInvestigationLane(parent context.Context, lane queueLane) bool {
	var id, incidentID, occ string
	var raw, actor []byte
	lease := rand.Text()
	now := nowUTC()
	err := s.Store.db.QueryRowContext(parent, `UPDATE diagnostic_investigation SET state='collecting',lease=?,lease_until=?
 WHERE id=(SELECT id FROM diagnostic_investigation WHERE state IN ('pending','collecting') AND lease_until<=? `+lane.filter(false)+` ORDER BY created LIMIT 1)
 RETURNING id,incident_id,occurrence,alert,actor`, lease, now.Add(time.Minute).UnixMilli(), now.UnixMilli()).Scan(&id, &incidentID, &occ, &raw, &actor)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var a alertRef
	var who taskActor
	state, run := "access_changed", ""
	if json.Unmarshal(raw, &a) == nil && json.Unmarshal(actor, &who) == nil {
		state, run = s.prepareInvestigation(ctx, id, incidentID, occ, a, who)
	}
	if parent.Err() == nil {
		_, err = s.Store.db.ExecContext(parent, `UPDATE diagnostic_investigation SET state=?,run_id=?,actor='{}',lease='',lease_until=0 WHERE id=? AND lease=?`, state, run, id, lease)
	}
	return err == nil
}

func (s *Server) prepareInvestigation(ctx context.Context, id, incidentID, occ string, a alertRef, who taskActor) (string, string) {
	p := who.principal()
	recheck := func() bool {
		if s.ValidateActor != nil && s.ValidateActor(ctx, p) != nil {
			return false
		}
		current, err := s.resolveAlert(ctx, p, a)
		return err == nil && occurrenceKey(a, current) == occ
	}
	if !recheck() {
		return "access_changed", ""
	}
	item, err := s.Store.Get(ctx, incidentID)
	if err != nil || item.Status == Closed || item.MergedInto != "" || occurrenceKey(a, item) != occ {
		return "event_changed", ""
	}
	// A completed enqueue survives a crash before the investigation row was updated.
	var existing string
	err = s.Store.db.QueryRowContext(ctx, `SELECT id FROM diagnostic_rca_run WHERE incident_id=? AND requester=? AND request_key=? AND digest=?`, item.ID, who.Provider+"\x00"+who.Subject, "investigation-"+id, occ).Scan(&existing)
	if err == nil {
		return "queued", existing
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "unavailable", ""
	}
	if item.Version != 1 {
		var collected bool
		// A recovered worker can resume after its own successful evidence transaction.
		if e := s.Store.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM diagnostic_rca_run WHERE incident_id=?)", item.ID).Scan(&collected); e != nil || collected {
			return "event_changed", ""
		}
	}
	signals, sources, err := s.collectSignals(ctx, p, item)
	if err != nil {
		return "unavailable", ""
	}
	if !recheck() {
		return "access_changed", ""
	}
	item, err = s.Store.Correlate(ctx, item.ID, p.Subject, item.Version, signals, sources, nowUTC())
	if err != nil {
		return "event_changed", ""
	}
	if item.ZabbixSourceID() != "" && len(signals) < 2 {
		return "needs_evidence", ""
	}
	if !s.RCAAccess(ctx, p, item)["compare"] {
		return "model_unavailable", ""
	}
	page, err := s.Store.Evidence(ctx, item.ID, cursor{}, 100)
	if err != nil {
		return "unavailable", ""
	}
	input := RCAInput{Compare: true}
	now := nowUTC()
	for _, e := range page.Items {
		if e.State == "resolved" || e.ObservedAt.After(now) || now.Sub(e.ObservedAt) > 30*time.Minute {
			continue
		}
		if e.Source == "zabbix" && (e.Kind == "metric" || e.Kind == "alert") || e.Source == "prometheus" && e.Kind == "metric" || e.Source == "victorialogs" && e.Kind == "log" || e.Source == "kubernetes-events" && e.Kind == "event" {
			input.EvidenceIDs = append(input.EvidenceIDs, e.ID)
			if len(input.EvidenceIDs) == maxRCAEvidence {
				break
			}
		}
	}
	if len(input.EvidenceIDs) == 0 {
		return "needs_evidence", ""
	}
	job, err := s.Store.queueRun(ctx, item, who, "investigation-"+id, occ, input, nil)
	if err != nil {
		return "event_changed", ""
	}
	return "queued", job.ID
}
