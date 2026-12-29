package incident

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/assetmeta"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// Only the server can issue this resource key. Existing cluster-bound Host
// incidents retain their Kubernetes scope and model binding.
func (i Incident) ZabbixSourceID() string {
	parts := strings.Split(i.ResourceID, ":")
	if i.Source == "zabbix" && i.Resource.Kind == "Host" && i.Scope.ClusterID == "" && i.Scope.Namespace == "" && len(parts) == 4 && parts[0] == "zbx" && validID(parts[1]) {
		return parts[1]
	}
	return ""
}

type hostAlert struct {
	source  zabbixSourceRecord
	row     zabbixProblemRow
	trigger string
	hosts   []string
}

func (s *Server) hostAlert(ctx context.Context, p identity.Principal, a alertRef) (hostAlert, error) {
	var h hostAlert
	if s.Zabbix == nil || a.Source != "zabbix" || !validID(a.SourceID) || !validID(a.ID) || a.Occurrence.IsZero() {
		return h, badInput
	}
	if err := s.require(ctx, p, ConnectorRead, Scope{}, true); err != nil {
		return h, err
	}
	d, err := s.sourceZabbix(ctx, p, a.SourceID, ConnectorRead)
	if err != nil {
		return h, err
	}
	if err = s.requireZabbix(ctx, p, "diagnosis.health.investigate", d.Scope); err != nil {
		return h, err
	}
	now := nowUTC()
	if !d.Enabled || d.snapshot == nil || d.SyncedAt == nil || d.SyncedAt.After(now) || d.lastHealth != "available" || now.Sub(*d.SyncedAt) > 3*zabbixInterval {
		return h, httpError{409, "ZABBIX_NOT_CURRENT", "数据源已停用、同步失败或快照过期，请同步 Zabbix 后重试。"}
	}
	for _, row := range projectZabbix(d, d.snapshot.Problems, false) {
		if row.ID != a.ID || !row.StartedAt.Equal(a.Occurrence) || row.StartedAt.After(*d.SyncedAt) || len(row.Hosts) == 0 {
			continue
		}
		h.source, h.row = d, row
		for _, problem := range d.snapshot.Problems {
			if problem.ID == row.EventID {
				h.trigger = problem.TriggerID
				break
			}
		}
		for _, host := range row.Hosts {
			if !validID(host.ID) || !slices.ContainsFunc(d.snapshot.Hosts, func(x assetmeta.ZabbixHost) bool { return x.ID == host.ID }) {
				return h, ErrConflict
			}
			h.hosts = append(h.hosts, host.ID)
		}
		slices.Sort(h.hosts)
		return h, nil
	}
	return h, httpError{409, "ZABBIX_EVENT_CHANGED", "告警已恢复、受抑制或主机归属已变更，请刷新当前告警。"}
}

func (h hostAlert) incident() Incident {
	names := []string{}
	for _, host := range h.row.Hosts {
		names = append(names, host.Name)
	}
	slices.Sort(names)
	hosts, _ := json.Marshal(h.hosts)
	occurrence, _ := json.Marshal([]any{h.row.ID, h.trigger, h.row.StartedAt})
	now := nowUTC()
	return Incident{
		Scope:      Scope{EnvironmentID: h.source.Scope.Environment, BusinessID: h.source.Scope.Business},
		Resource:   finding.ResourceRef{Kind: "Host", Name: cleanText(strings.Join(names, "、"), 200)},
		ResourceID: fmt.Sprintf("zbx:%s:%x:%x", h.source.ID, sha256.Sum256(hosts), sha256.Sum256(occurrence)),
		Title:      cleanText(h.row.Title, 240), Description: "Zabbix 事件 #" + h.row.EventID,
		Severity: map[string]string{"critical": "P1", "warning": "P2", "info": "P3"}[h.row.Severity],
		Status:   Pending, Source: "zabbix", FirstSeen: h.row.StartedAt, LastSeen: h.row.StartedAt, AnchorAt: h.row.StartedAt, CreatedAt: now, UpdatedAt: now,
	}
}

func (s *Server) currentHostAlert(ctx context.Context, p identity.Principal, i Incident) (hostAlert, error) {
	var raw []byte
	var a alertRef
	if err := s.Store.db.QueryRowContext(ctx, "SELECT alert FROM diagnostic_investigation WHERE incident_id=?", i.ID).Scan(&raw); err != nil || json.Unmarshal(raw, &a) != nil {
		return hostAlert{}, ErrConflict
	}
	h, err := s.hostAlert(ctx, p, a)
	if err != nil {
		return hostAlert{}, err
	}
	if current := h.incident(); current.ResourceID != i.ResourceID || current.Scope != i.Scope || current.Resource != i.Resource {
		return hostAlert{}, ErrConflict
	}
	return h, nil
}

type zabbixMetricReader interface {
	ZabbixMetrics(context.Context, string, assetmeta.ZabbixCredential, []string, []string, string) ([]assetmeta.ZabbixMetric, error)
}

func (s *Server) collectHost(ctx context.Context, p identity.Principal, i Incident) ([]Signal, []correlation.SourceStatus, error) {
	h, err := s.currentHostAlert(ctx, p, i)
	if err != nil {
		return nil, nil, err
	}
	d, row := h.source, h.row
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	signals := []Signal{{Key: row.ID, State: "observed", First: row.StartedAt, Last: *d.SyncedAt,
		Value: correlation.CorrelationSignal{ID: row.ID, Source: "zabbix", Type: "alert", Resource: &i.Resource, Name: row.Title,
			FirstSeen: stamp(row.StartedAt), LastSeen: stamp(*d.SyncedAt), Summary: fmt.Sprintf("Zabbix 事件 #%s · %s · %s", row.EventID, i.Resource.Name, row.Title)}}}
	sources := []correlation.SourceStatus{{Source: "zabbix", State: correlation.SourcePartial}}
	reader, ok := s.Zabbix.Collector.(zabbixMetricReader)
	if !ok || !validID(h.trigger) || s.Zabbix.Open == nil {
		return signals, sources, nil
	}
	cred, err := s.Zabbix.Open(d.ID, d.Endpoint, d.credential)
	if err != nil {
		return signals, sources, nil
	}
	query, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	metrics, err := reader.ZabbixMetrics(query, d.Endpoint, cred, zabbixGroupIDs(d.Groups), h.hosts, h.trigger)
	if err != nil {
		return signals, sources, nil
	}
	now := nowUTC()
	for _, m := range metrics {
		if len(signals) >= maxRCAEvidence || !slices.Contains(h.hosts, m.Host) || !validID(m.ID) || m.Observed.After(now) || now.Sub(m.Observed) > 30*time.Minute {
			continue
		}
		name := cleanText(m.Name, 160)
		if name == "" {
			continue
		}
		key := "item-" + m.ID
		unit := map[string]correlation.SignalUnit{"%": "percent", "B": "bytes", "s": "seconds", "ms": "milliseconds", "Bps": "bytes_per_second"}[m.Units]
		signals = append(signals, Signal{Key: key, State: "observed", First: m.Observed, Last: m.Observed, Value: correlation.CorrelationSignal{
			ID: key, Source: "zabbix", Type: "metric", Resource: &i.Resource, FirstSeen: stamp(m.Observed), LastSeen: stamp(m.Observed), Name: name, Value: &m.Value, Unit: unit,
			Summary: fmt.Sprintf("Zabbix 主机 #%s · %s = %g %s", m.Host, name, m.Value, cleanText(m.Units, 20)),
		}})
	}
	if len(signals) > 1 {
		sources[0].State = correlation.SourceAvailable
	}
	return signals, sources, nil
}

type hostCase struct {
	IncidentID string `json:"incidentId"`
	RunID      string `json:"runId"`
	Summary    string `json:"summary"`
}

// A host has no namespace. Keep verified cases in the incident store and
// constrain recall to the same business, connector, host and symptom.
func verifiedHostCases(ctx context.Context, db queryRows, i Incident) ([]hostCase, error) {
	if i.ZabbixSourceID() == "" {
		return nil, ErrBadScope
	}
	prefix := i.ResourceID[:strings.LastIndex(i.ResourceID, ":")+1]
	rows, err := db.QueryContext(ctx, `SELECT i.id,r.id,v.conclusion
 FROM diagnostic_incident i JOIN diagnostic_investigation a ON a.incident_id=i.id
 JOIN diagnostic_rca_run r ON r.incident_id=i.id
 JOIN diagnostic_rca_comparison c ON c.run_id=r.id
 JOIN diagnostic_rca_revision v ON v.run_id=r.id
 WHERE i.environment=? AND i.business=? AND i.cluster='' AND i.namespace='' AND i.source='zabbix'
 AND instr(i.resource_id,?)=1 AND i.id<>? AND i.title=? AND i.merged_into='' AND json_extract(CAST(i.resource AS TEXT),'$.name')=?
 AND json_extract(CAST(a.alert AS TEXT),'$.sourceId')=?
 AND r.state='succeeded' AND v.version=(SELECT MAX(version) FROM diagnostic_rca_revision WHERE run_id=r.id)
 AND json_extract(CAST(v.conclusion AS TEXT),'$.comparison.receipt.outcome')='verified'
 AND unixepoch(json_extract(CAST(v.conclusion AS TEXT),'$.comparison.receipt.endedAt'),'subsec')*1000 >= i.first_seen-300000
 AND NOT EXISTS(SELECT 1 FROM json_each(CAST(r.snapshots AS TEXT)) j WHERE NOT EXISTS
 (SELECT 1 FROM diagnostic_evidence e WHERE e.incident_id=i.id AND e.id=json_extract(j.value,'$.id')))
 ORDER BY r.created_at DESC,r.id DESC LIMIT 3`, i.Scope.EnvironmentID, i.Scope.BusinessID, prefix, i.ID, i.Title, i.Resource.Name, i.ZabbixSourceID())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hostCase
	for rows.Next() {
		var x hostCase
		var raw []byte
		if err = rows.Scan(&x.IncidentID, &x.RunID, &raw); err != nil {
			return nil, err
		}
		var c RCAConclusion
		if err = json.Unmarshal(raw, &c); err != nil {
			return nil, err
		}
		if c.Comparison != nil {
			x.Summary = c.KnowledgeSummary()
			if x.Summary != "" {
				out = append(out, x)
			}
		}
	}
	return out, rows.Err()
}
