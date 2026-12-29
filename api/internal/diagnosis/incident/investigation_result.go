package incident

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type investigationView struct {
	investigation
	display    string
	revision   int64
	stale      bool
	comparison *RCAComparison
}

func (s *Server) loadResult(ctx context.Context, id string, allowed func(Incident) bool) (investigationView, error) {
	var x investigationView
	if !validID(id) {
		return x, ErrNotFound
	}
	if err := s.Store.db.QueryRowContext(ctx, investigationQuery+" WHERE v.id=?", id).Scan(&x.ID, &x.IncidentID, &x.State, &x.RunID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return x, ErrNotFound
		}
		return x, err
	}
	item, err := s.Store.Get(ctx, x.IncidentID)
	if err != nil {
		return x, err
	}
	if !allowed(item) {
		return x, ErrNotFound
	}
	x.display = item.DisplayKey
	if x.RunID == "" || x.State != "succeeded" {
		return x, nil
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	current, err := get(ctx, tx, item.ID)
	if err != nil || current.Scope != item.Scope || current.Version != item.Version {
		return x, ErrNotFound
	}
	var latest string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM diagnostic_rca_run WHERE incident_id=? ORDER BY created_at DESC,rowid DESC LIMIT 1", item.ID).Scan(&latest); err != nil {
		return x, err
	}
	if latest != x.RunID {
		return x, ErrConflict
	}
	job, err := readRun(ctx, tx, item.ID, x.RunID)
	if err != nil {
		return x, err
	}
	if err = evidenceCurrent(ctx, tx, job); err != nil {
		return x, err
	}
	revisions, err := recentRevisions(ctx, tx, job.ID, 1)
	if err != nil {
		return x, err
	}
	if len(revisions) > 0 {
		x.revision = revisions[0].Version
		c := revisions[0].Conclusion.Comparison
		x.stale = c == nil || c.IncidentVersion != item.Version || item.MergedInto != ""
		if !x.stale {
			if !receiptInWindow(c.Receipt, item.FirstSeen) {
				c.Receipt = nil
			}
			x.comparison = c
		}
	}
	return x, nil
}
func (s *Server) investigationResult(ctx context.Context, p identity.Principal, env, biz, id string) (investigationView, error) {
	return s.loadResult(ctx, id, func(item Incident) bool {
		if item.Scope.EnvironmentID != env || item.Scope.BusinessID != biz {
			return false
		}
		if s.ValidateActor != nil && s.ValidateActor(ctx, p) != nil {
			return false
		}
		if item.Scope.ClusterID != "" {
			if s.IngressScopeAllowed == nil {
				return false
			}
			ok, err := s.IngressScopeAllowed(ctx, item.Scope)
			if err != nil || !ok {
				return false
			}
		}
		if item.ZabbixSourceID() != "" {
			d, e := s.sourceZabbix(ctx, p, item.ZabbixSourceID(), ConnectorRead)
			if e != nil || !d.Enabled || d.Scope.Environment != env || d.Scope.Business != biz {
				return false
			}
		}
		_, err := s.rcaIncident(ctx, p, item.ID, RCARead)
		return err == nil
	})
}
func (x investigationView) pending() bool {
	switch x.State {
	case "pending", "collecting", "queued", "running":
		return true
	}
	return false
}
func (x investigationView) version() string {
	return fmt.Sprintf("%s/%d/%s", x.RunID, x.revision, x.State)
}
func (x investigationView) scores() map[string]int {
	out := map[string]int{}
	if x.comparison != nil {
		for _, c := range x.comparison.Candidates {
			out[c.ID] = c.Score.Total
		}
	}
	return out
}
func (x investigationView) summary() map[string]any {
	v := map[string]any{"investigationId": x.ID, "incidentId": x.IncidentID, "state": x.State, "runId": x.RunID}
	if x.stale {
		v["stale"] = true
	}
	if c := x.comparison; c != nil {
		v["support"] = x.scores()
		v["rule"] = c.Rule
		if c.Review != nil {
			v["review"] = c.Review.Decision
		}
		if c.Receipt != nil {
			v["receipt"] = c.Receipt.Outcome
		}
	}
	return v
}
func (x investigationView) text() string {
	prefix := x.display + " · "
	if x.stale {
		return prefix + "事件或证据已变更，请在控制台重新核对。"
	}
	c := x.comparison
	if c != nil {
		if c.Review != nil {
			switch c.Review.Decision {
			case "return":
				return prefix + "已退回补证，原候选未采纳，请补充现场证据。"
			case "inconclusive":
				return prefix + "人工复核未确认根因。"
			case "confirm":
				status := "已采纳，待人工验证"
				if c.Receipt != nil {
					switch c.Receipt.Outcome {
					case "verified":
						status = "人工验证通过，监控恢复状态请另行核对"
					case "failed":
						return prefix + "验证失败，请重新调查。"
					case "rolled_back":
						return prefix + "已回退，请补充证据。"
					}
				}
				for _, a := range c.Candidates {
					if a.ID == c.Review.CandidateID {
						return prefix + status + " · " + safeLine(a.Title, 96)
					}
				}
				return prefix + status
			}
		}
		if len(c.Candidates) == 0 {
			return prefix + "证据不足，尚无可复核候选。"
		}
		return botSummary(prefix+"待复核 · 支持度为规则分，满分 80", c.Candidates, x.scores())
	}
	state := map[string]string{"pending": "等待调查", "collecting": "采集证据中", "queued": "排队中", "running": "正在分析", "succeeded": "分析完成，请查看控制台", "failed": "调查失败，请在控制台核对", "timed_out": "分析超时，可在控制台重试", "canceled": "已取消", "stopped": "已停止", "needs_evidence": "证据不足，请补采近期关联指标", "unavailable": "证据采集失败，请核对来源", "model_unavailable": "模型不可用，请核对当前范围的 Holmes 绑定", "event_changed": "事件已变更，请重新核对", "access_changed": "告警或权限已变化，请重新核对"}[x.State]
	if state == "" {
		state = "请到控制台查看进度"
	}
	return prefix + state + "（" + x.State + "）"
}
