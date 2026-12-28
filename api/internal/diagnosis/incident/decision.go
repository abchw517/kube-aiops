package incident

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// Rules are data, never expressions, tool names, or model instructions.
type DecisionRule struct {
	Title   string   `json:"title"`
	Source  string   `json:"source"`
	Match   string   `json:"match"`
	Unit    string   `json:"unit,omitempty"`
	Minimum *float64 `json:"minimum,omitempty"`
	Next    string   `json:"next"`
}

type DecisionBranch struct {
	Rule    DecisionRule `json:"rule"`
	Matched []string     `json:"matched"`
	Below   []string     `json:"below"`
}
type DecisionTrace struct {
	Version  int64            `json:"version"`
	At       time.Time        `json:"at"`
	Excluded []string         `json:"excluded"`
	Branches []DecisionBranch `json:"branches"`
}

func defaultRules() []DecisionRule {
	cpu, restarts := 0.20, 1.0
	return []DecisionRule{
		{Title: "CPU 限流", Source: "prometheus", Match: "pod_cpu_throttled_ratio", Unit: "ratio", Minimum: &cpu, Next: "核对 5 分钟限流周期占比与 P99 变化，检查容器 CPU 限额。"},
		{Title: "JVM 停顿", Source: "victorialogs", Match: "Pause Full", Next: "对照 GC 日志和已有 Arthas 快照，核查暂停时间与堆占用。"},
		{Title: "Redis 连接异常", Source: "victorialogs", Match: "JedisConnectionException", Next: "区分连接池等待、网络超时与服务端连接上限。"},
		{Title: "容器重启", Source: "prometheus", Match: "pod_restarts_5m", Unit: "count", Minimum: &restarts, Next: "检查上次退出原因、探针和同一时段的发布记录。"},
		{Title: "探针异常", Source: "kubernetes-events", Match: "Unhealthy", Next: "区分就绪和存活探针，核查后端端点变化。"},
	}
}

func decisionKeyword(r DecisionRule, text string) bool {
	if strings.Contains(strings.ToLower(text), strings.ToLower(r.Match)) {
		return true
	}
	if r.Source == "zabbix" {
		for _, word := range map[string][]string{"memory": {"内存"}, "cpu": {"处理器"}, "disk": {"磁盘", "文件系统", "filesystem", "inode"}, "icmp": {"丢包", "不可达"}}[r.Match] {
			if strings.Contains(strings.ToLower(text), word) {
				return true
			}
		}
	}
	return false
}

func traceDecision(i Incident, snapshots []rcaEvidence, now time.Time, version int64, rules []DecisionRule) *DecisionTrace {
	out := &DecisionTrace{Version: version, At: now, Excluded: []string{}}
	for _, r := range rules {
		out.Branches = append(out.Branches, DecisionBranch{Rule: r, Matched: []string{}, Below: []string{}})
	}
	eligible := eligibleEvidence(i, snapshots, now)
	for _, e := range snapshots {
		if _, ok := eligible[e.ID]; !ok || !primaryEvidence(e) {
			out.Excluded = append(out.Excluded, e.ID)
			continue
		}
		var sig correlation.CorrelationSignal
		if json.Unmarshal(e.Signal, &sig) != nil {
			continue
		}
		for n := range out.Branches {
			b := &out.Branches[n]
			r := b.Rule
			if e.Source != r.Source {
				continue
			}
			if r.Minimum != nil {
				if sig.Name != r.Match || sig.Value == nil || string(sig.Unit) != r.Unit {
					continue
				}
				if *sig.Value < *r.Minimum {
					b.Below = append(b.Below, e.ID)
					continue
				}
			} else if !decisionKeyword(r, sig.Name+" "+sig.Summary+" "+e.Summary) {
				continue
			}
			b.Matched = append(b.Matched, e.ID)
		}
	}
	return out
}

func (s *Server) previewDecision(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	i, err := s.rcaIncident(ctx, p, r.PathValue("id"), RCARead)
	if err != nil {
		return err
	}
	var in struct {
		EvidenceIDs []string       `json:"evidenceIds"`
		Rules       []DecisionRule `json:"rules"`
	}
	if !adminhttp.Decode(w, r, &in) || len(in.EvidenceIDs) == 0 || len(in.EvidenceIDs) > maxRCAEvidence {
		return badInput
	}
	if in.Rules != nil {
		if !ruleScopeReady(i) || s.require(ctx, p, PolicyWrite, i.Scope, false) != nil {
			return ErrForbidden
		}
		if !validDecisionRules(in.Rules) {
			return badInput
		}
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := nowUTC()
	var ev []rcaEvidence
	seen := map[string]bool{}
	for _, id := range in.EvidenceIDs {
		if !validID(id) || seen[id] {
			return badInput
		}
		seen[id] = true
		v, err := snapshot(ctx, tx, i.ID, id, now)
		if err != nil {
			return err
		}
		ev = append(ev, v)
	}
	history, err := decisionHistory(ctx, tx, i, 1)
	if err != nil {
		return err
	}
	v := history[0]
	if in.Rules != nil {
		v.Version = 0
		v.Rules = in.Rules
	}
	adminhttp.WriteJSON(w, traceDecision(i, ev, now, v.Version, v.Rules))
	return nil
}
