package incident

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
)

const comparePrompt = `
另输出 candidates 数组。通常给出 2 至 3 个互异的待证假设，不凑数。没有可靠证据则返回空数组。
每项提供 title、support（支持证据 ID，首项必须是同资源的 Kubernetes 事件、Prometheus 指标、Zabbix 数值指标或 VictoriaLogs 日志，告警仅作为现象，单次采样不能证明因果）、against（反证 ID，无则为空数组）、
steps（只读排查与人工处置建议）、verify（验证标准）、risk（风险与停止条件）、rollback（回退办法）。
只能引用本次 evidence 内当前且同资源的证据，不能引用其他编号，不打分，不确认处置。`

type RCAOption struct {
	Title    string   `json:"title"`
	Support  []string `json:"support"`
	Against  []string `json:"against"`
	Steps    string   `json:"steps"`
	Verify   string   `json:"verify"`
	Risk     string   `json:"risk"`
	Rollback string   `json:"rollback"`
}

type RCAScore struct {
	Mechanism   int `json:"mechanism"`
	Independent int `json:"independent"`
	Timing      int `json:"timing"`
	Resource    int `json:"resource"`
	Penalty     int `json:"penalty"`
	Total       int `json:"total"`
}

type RCACandidate struct {
	RCAOption
	ID    string   `json:"id"`
	Score RCAScore `json:"score"`
}

type RCAComparison struct {
	Decision        *DecisionTrace `json:"decision,omitempty"`
	Rule            string         `json:"rule"`
	IncidentVersion int64          `json:"incidentVersion"`
	Candidates      []RCACandidate `json:"candidates"`
	Rejected        int            `json:"rejected"`
	Review          *RCAReview     `json:"review,omitempty"`
	Receipt         *RCAReceipt    `json:"receipt,omitempty"`
}

// The model can suggest associations only. Eligibility, attribution and points
// are derived from the immutable snapshot, never from a supplied score.
func rankOptions(i Incident, version int64, snapshots []rcaEvidence, options []RCAOption, now time.Time) *RCAComparison {
	out := &RCAComparison{Rule: "snapshot-v1", IncidentVersion: version, Candidates: []RCACandidate{}}
	if len(options) > 3 {
		out.Rejected = len(options)
		return out
	}
	eligible := eligibleEvidence(i, snapshots, now)
	seen := map[string]bool{}
	for n, opt := range options {
		out.Rejected++
		if !optionText(&opt) || len(opt.Support) == 0 || len(opt.Support)+len(opt.Against) > maxRCAEvidence || opt.Against == nil {
			continue
		}
		key := strings.ToLower(opt.Title)
		if seen[key] {
			continue
		}
		used := map[string]bool{}
		sources := func(ids []string) map[string]bool {
			groups := map[string]bool{}
			for _, id := range ids {
				v, ok := eligible[id]
				if !ok || used[id] {
					return nil
				}
				used[id] = true
				group := strings.ToLower(v.Source)
				switch group {
				case "victoriametrics", "prometheus", "alertmanager", "vmagent":
					group = "metrics"
				case "kubernetes-events", "victorialogs", "zabbix":
					// Separate first-party collectors.
				default:
					// Unknown forwarders never earn extra support.
					group = "forwarded"
				}
				groups[group] = true
			}
			return groups
		}
		support := sources(opt.Support)
		contra := sources(opt.Against)
		if support == nil || contra == nil {
			continue
		}
		primary := eligible[opt.Support[0]]
		// A notification on its own is a symptom, not a mechanism.
		if !primaryEvidence(primary) {
			continue
		}
		delete(support, "forwarded")
		score := RCAScore{Mechanism: 20, Independent: min(20, 10*max(0, len(support)-1)), Timing: 10, Resource: 20, Penalty: min(30, 10*len(contra))}
		// Until a typed mechanism can be proven, even a precise metric is indirect.
		if i.Source != "manual" && !i.AnchorAt.IsZero() && primary.ObservedAt.Before(i.AnchorAt) && i.AnchorAt.Sub(primary.ObservedAt) <= 30*time.Minute {
			score.Timing = 20
		}
		score.Total = score.Mechanism + score.Independent + score.Timing + score.Resource - score.Penalty
		out.Candidates = append(out.Candidates, RCACandidate{RCAOption: opt, ID: []string{"H1", "H2", "H3"}[n], Score: score})
		seen[key] = true
		out.Rejected--
	}
	slices.SortStableFunc(out.Candidates, func(a, b RCACandidate) int { return b.Score.Total - a.Score.Total })
	return out
}

func optionText(o *RCAOption) bool {
	for _, s := range []*string{&o.Title, &o.Steps, &o.Verify, &o.Risk, &o.Rollback} {
		limit := 1600
		if s == &o.Title {
			limit = 240
		}
		if len(*s) > limit {
			return false
		}
		*s = cleanText(*s, limit)
		if *s == "" {
			return false
		}
	}
	return true
}

func primaryEvidence(primary rcaEvidence) bool {
	if primary.Source == "zabbix" {
		var sig correlation.CorrelationSignal
		return primary.Kind == "metric" && json.Unmarshal(primary.Signal, &sig) == nil && sig.Value != nil && sig.Type == "metric" && sig.Source == "zabbix"
	}
	return primary.Source == "kubernetes-events" && primary.Kind == "event" ||
		primary.Source == "victorialogs" && primary.Kind == "log" ||
		primary.Source == "prometheus" && primary.Kind == "metric"
}
func eligibleEvidence(i Incident, snapshots []rcaEvidence, now time.Time) map[string]rcaEvidence {
	eligible := map[string]rcaEvidence{}
	for _, v := range snapshots {
		if v.Historical || v.State == "resolved" || v.ObservedAt.After(now) || now.Sub(v.ObservedAt) > 30*time.Minute {
			continue
		}
		var sig correlation.CorrelationSignal
		if json.Unmarshal(v.Signal, &sig) != nil || sig.Resource == nil || sig.Resource.Name == "" || sig.Resource.Kind == "" ||
			sig.Resource.Name != i.Resource.Name || sig.Resource.Namespace != i.Resource.Namespace ||
			!strings.EqualFold(sig.Resource.Kind, i.Resource.Kind) || v.Source == "" || string(sig.Source) != v.Source || string(sig.Type) != v.Kind {
			continue
		}
		eligible[v.ID] = v
	}
	return eligible
}
