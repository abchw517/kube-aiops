package incident

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

const bridgeSchema = `CREATE TABLE IF NOT EXISTS diagnostic_rca_context(run_id TEXT PRIMARY KEY, facts BLOB NOT NULL);`

// Fixed numeric vocabulary. Arbitrary log text, SQL and tool instructions never enter the model here.
var contextMetrics = map[string]string{"trace": "slowSpans", "topology": "impactedDependencies", "database": "waitingConnections", "queue": "consumerLag", "cache": "blockedClients", "change": "recentReleases"}

type contextBridge struct {
	Profile   *mcpProfile `json:"profile,omitempty"`
	Connector string      `json:"connectorId,omitempty"`
	Tool      string      `json:"tool,omitempty"`
	Scope     Scope       `json:"scope"`
	Kind      string      `json:"kind"`
	Endpoint  string      `json:"endpoint"`
	Bearer    string      `json:"bearer"`
}
type ContextFact struct {
	Kind       string     `json:"kind"`
	State      string     `json:"state"`
	Metric     string     `json:"metric"`
	Value      *int64     `json:"value,omitempty"`
	ObservedAt *time.Time `json:"observedAt,omitempty"`
}

var invalidConfig = errors.New("invalid diagnostic integration configuration")

func readConfig(path string, dst any) error {
	f, err := os.Open(path)
	if err != nil {
		return invalidConfig
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil || len(raw) >= 1<<20 {
		return invalidConfig
	}
	return strictDocument(raw, dst)
}
func strictDocument(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return invalidConfig
	}
	return nil
}
func fullScope(sc Scope) bool {
	return sc.EnvironmentID != "" && sc.BusinessID != "" && sc.ClusterID != "" && sc.Namespace != ""
}
func noRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
func (s *Server) LoadBridges(path string) error {
	if path == "" {
		return nil
	}
	var list []contextBridge
	if readConfig(path, &list) != nil || len(list) > 512 {
		return invalidConfig
	}
	type key struct {
		Scope
		Kind string
	}
	seen := map[key]bool{}
	for _, b := range list {
		u, err := url.Parse(b.Endpoint)
		k := key{b.Scope, b.Kind}
		if b.Connector != "" || b.Tool != "" {
			if !b.Profile.valid() || !validID(b.Connector) || !validID(b.Tool) || b.Endpoint != "" || b.Bearer != "" || !fullScope(b.Scope) || contextMetrics[b.Kind] == "" || seen[k] {
				return invalidConfig
			}
		} else if b.Profile != nil || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !fullScope(b.Scope) || b.Bearer == "" || contextMetrics[b.Kind] == "" || seen[k] {
			return invalidConfig
		}
		seen[k] = true
	}
	s.bridges = list
	return nil
}
func (s *Server) extensions(i Incident) []EvidenceExtension {
	slots := reservedExtensions()
	for n, slot := range slots {
		if slot.ID == "runtime" && s.RuntimeEvidence != nil && i.Resource.Kind == "Pod" && i.Scope.BusinessID != "" {
			slots[n].State = "configured"
			slots[n].Purpose = "仅对调查发起人匹配本人有效会话，快照不参与评分"
		}
		for _, b := range s.bridges {
			if b.Scope == i.Scope && b.Kind == slot.ID {
				slots[n].State = "configured"
				if b.Profile != nil {
					slots[n].Provider = mcpProviders[b.Profile.Provider] + " MCP"
				}
			}
		}
	}
	return slots
}
func (b contextBridge) collect(ctx context.Context, i Incident, transport http.RoundTripper) ContextFact {
	fact := ContextFact{Kind: b.Kind, Metric: contextMetrics[b.Kind], State: "unavailable"}
	payload, _ := json.Marshal(map[string]any{"scope": i.Scope, "kind": b.Kind, "resourceId": i.ResourceID, "resource": i.Resource, "anchor": i.AnchorAt})
	req, err := http.NewRequestWithContext(ctx, "POST", b.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return fact
	}
	req.Header.Set("Authorization", "Bearer "+b.Bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: transport, CheckRedirect: noRedirect, Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return fact
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fact
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	return b.project(i, data, err)
}
func (b contextBridge) project(i Incident, data []byte, err error) ContextFact {
	fact := ContextFact{Kind: b.Kind, Metric: contextMetrics[b.Kind], State: "unavailable"}
	var doc struct {
		Scope    Scope     `json:"scope"`
		Resource string    `json:"resourceId"`
		Metric   string    `json:"metric"`
		Observed time.Time `json:"observedAt"`
		Value    *int64    `json:"value"`
	}
	now := nowUTC()
	if err != nil || len(data) > 8192 || strictDocument(data, &doc) != nil || doc.Scope != i.Scope || doc.Resource == "" || doc.Resource != i.ResourceID || doc.Metric != fact.Metric || doc.Value == nil || *doc.Value < 0 || *doc.Value > 1<<53 || doc.Observed.After(now) || now.Sub(doc.Observed) > 30*time.Minute {
		return fact
	}
	fact.State = "observed"
	fact.Value = doc.Value
	fact.ObservedAt = &doc.Observed
	return fact
}

func (s *Server) collectContext(ctx context.Context, j rcaJob, i Incident) ([]ContextFact, error) {
	if len(s.bridges) == 0 || j.PolicyID != "" || i.Status == Closed || i.MergedInto != "" || s.require(ctx, j.ActorContext.principal(), CorrelatePermission, i.Scope, false) != nil {
		return nil, nil
	}
	budget, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var facts []ContextFact
	for _, b := range s.bridges {
		if b.Scope != i.Scope {
			continue
		}
		if err := s.workerAccess(ctx, j, i); err != nil {
			return nil, err
		}
		if b.Connector != "" {
			var raw []byte
			e := invalidConfig
			if s.MCPContext != nil {
				raw, e = s.MCPContext(budget, i, b.Connector, b.Tool, b.Profile.arguments(i))
				if e == nil && b.Profile != nil {
					raw, e = b.Profile.normalize(raw, contextMetrics[b.Kind])
				}
			}
			facts = append(facts, b.project(i, raw, e))
		} else {
			facts = append(facts, b.collect(budget, i, s.bridgeTransport))
		}
	}
	if len(facts) == 0 {
		return nil, nil
	}
	if s.workerAccess(ctx, j, i) != nil || s.require(ctx, j.ActorContext.principal(), CorrelatePermission, i.Scope, false) != nil {
		return nil, ErrForbidden
	}
	raw, _ := json.Marshal(facts)
	res, err := s.Store.db.ExecContext(ctx, `INSERT INTO diagnostic_rca_context SELECT id,? FROM diagnostic_rca_run WHERE id=? AND state='running' AND lease=?`, raw, j.ID, j.Lease)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrConflict
	}
	return facts, nil
}
func loadContext(ctx context.Context, tx *sql.Tx, j *rcaJob) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT facts FROM diagnostic_rca_context WHERE run_id=?", j.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &j.ContextFacts)
}
