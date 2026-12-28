package incident

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type DecisionVersion struct {
	Version int64          `json:"version"`
	Rules   []DecisionRule `json:"rules"`
	Actor   string         `json:"actor"`
	At      *time.Time     `json:"at,omitempty"`
	Reason  string         `json:"reason"`
}
type DecisionCatalog struct {
	HostCases []hostCase        `json:"hostCases,omitempty"`
	Quality   DecisionQuality   `json:"quality"`
	History   []DecisionVersion `json:"history"`
	CanWrite  bool              `json:"canWrite"`
}
type DecisionChange struct {
	Rules  []DecisionRule `json:"rules"`
	Reason string         `json:"reason"`
}

// Development and test namespaces may be intentionally unassigned.
func ruleScopeReady(i Incident) bool {
	s := i.Scope
	return s.Validate() == nil && i.Resource.Kind != "" && (fullScope(s) || s.EnvironmentID == "development" || s.EnvironmentID == "testing")
}
func decisionScope(i Incident) string {
	raw, _ := json.Marshal([]string{i.Scope.EnvironmentID, i.Scope.BusinessID, i.Scope.ClusterID, i.Scope.Namespace, i.Resource.Kind})
	return string(raw)
}
func builtinDecision() DecisionVersion {
	return DecisionVersion{Version: 1, Rules: defaultRules(), Actor: "system", Reason: "内置分支"}
}
func decisionHistory(ctx context.Context, db queryRows, i Incident, limit int) ([]DecisionVersion, error) {
	if i.ZabbixSourceID() != "" {
		v := builtinDecision()
		v.Rules = []DecisionRule{
			{Title: "CPU 负载", Source: "zabbix", Match: "cpu", Next: "核对利用率、运行队列和高占用进程，区分计算压力与等待。"},
			{Title: "内存压力", Source: "zabbix", Match: "memory", Next: "核对可用内存、交换活动和占用增长最快的进程。"},
			{Title: "磁盘性能与容量", Source: "zabbix", Match: "disk", Next: "先核实监控项和设备。读写延迟升高时核对队列、吞吐与备份窗口，空间不足时核查挂载点、剩余容量和 inode。"},
			{Title: "网络可达性", Source: "zabbix", Match: "icmp", Next: "核查丢包、延迟和同网段其他主机，排除采集端故障。"},
			{Title: "触发器核验", Source: "zabbix", Match: "Zabbix 主机", Next: "对照触发器表达式、采样时间和历史基线，确认指标是否持续异常。"},
		}
		return []DecisionVersion{v}, nil
	}
	if !ruleScopeReady(i) {
		return []DecisionVersion{builtinDecision()}, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT body FROM diagnostic_decision_version WHERE scope=? ORDER BY version DESC LIMIT ?", decisionScope(i), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DecisionVersion
	for rows.Next() {
		var raw []byte
		var item DecisionVersion
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if len(out) < limit || limit > 1 {
		out = append(out, builtinDecision())
	}
	return out, rows.Err()
}

func freezeDecision(ctx context.Context, tx *sql.Tx, i Incident, id string) error {
	history, err := decisionHistory(ctx, tx, i, 1)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(history[0])
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO diagnostic_decision_run(run_id,body) VALUES(?,?)", id, raw)
	return err
}
func frozenDecision(ctx context.Context, db queryer, id string) (DecisionVersion, error) {
	var raw []byte
	var v DecisionVersion
	err := db.QueryRowContext(ctx, "SELECT body FROM diagnostic_decision_run WHERE run_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return builtinDecision(), nil
	} // queued before migration
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err
}

func validDecisionRules(rules []DecisionRule) bool {
	if len(rules) < 1 || len(rules) > 10 {
		return false
	}
	seen := map[string]bool{}
	for _, r := range rules {
		if r.Title == "" || r.Next == "" || r.Match == "" || r.Title != cleanText(r.Title, 120) || r.Next != cleanText(r.Next, 480) || r.Match != cleanText(r.Match, 96) || seen[r.Title] {
			return false
		}
		seen[r.Title] = true
		switch r.Source {
		case "prometheus":
			if r.Minimum == nil || *r.Minimum < 0 || !slices.Contains([]string{"ratio", "percent", "count", "bytes", "cores", "seconds", "milliseconds", "bytes_per_second", "requests_per_second"}, r.Unit) || r.Unit == "ratio" && *r.Minimum > 1 || r.Unit == "percent" && *r.Minimum > 100 {
				return false
			}
		case "victorialogs", "kubernetes-events":
			if r.Minimum != nil || r.Unit != "" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (s *Server) decisionTree(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	i, err := s.rcaIncident(ctx, p, r.PathValue("id"), RCARead)
	if err != nil {
		return err
	}
	canWrite := ruleScopeReady(i) && i.MergedInto == "" && i.Status != Closed && s.require(ctx, p, PolicyWrite, i.Scope, false) == nil
	if r.Method == http.MethodGet {
		history, err := decisionHistory(ctx, s.Store.db, i, 20)
		if err != nil {
			return err
		}
		quality, err := decisionQuality(ctx, s.Store.db, i.ID)
		if err != nil {
			return err
		}
		var cases []hostCase
		if i.ZabbixSourceID() != "" && s.require(ctx, p, ListPermission, i.Scope, false) == nil {
			cases, err = verifiedHostCases(ctx, s.Store.db, i)
			if err != nil {
				return err
			}
		}
		setVersion(w, history[0].Version)
		adminhttp.WriteJSON(w, DecisionCatalog{HostCases: cases, Quality: quality, History: history, CanWrite: canWrite})
		return nil
	}
	if !canWrite {
		return ErrForbidden
	}
	if s.ResolveScope != nil {
		current, err := s.ResolveScope(ctx, i.Scope)
		if err != nil || current != i.Scope {
			return ErrBadScope
		}
	}
	version, err := requestedVersion(r)
	if err != nil {
		return err
	}
	var change DecisionChange
	if !adminhttp.Decode(w, r, &change) || !validDecisionRules(change.Rules) || strings.TrimSpace(change.Reason) == "" || change.Reason != cleanText(change.Reason, 360) {
		return badInput
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := lockedIncident(ctx, tx, i.ID, i.Version)
	if err != nil {
		return err
	}
	if decisionScope(cur) != decisionScope(i) {
		return ErrConflict
	}
	history, err := decisionHistory(ctx, tx, i, 1)
	if err != nil {
		return err
	}
	if history[0].Version != version {
		return ErrVersion
	}
	now := nowUTC()
	next := DecisionVersion{Version: version + 1, Rules: change.Rules, Actor: p.Subject, At: &now, Reason: change.Reason}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO diagnostic_decision_version(scope,version,body) VALUES(?,?,?)", decisionScope(i), next.Version, raw); err != nil {
		return err
	}
	cur.UpdatedAt = now
	if err = s.Store.record(ctx, tx, cur, p.Subject, "decision_published", change.Reason, strconv.FormatInt(version, 10), fmt.Sprint(next.Version)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	setVersion(w, next.Version)
	adminhttp.WriteJSON(w, next)
	return nil
}
