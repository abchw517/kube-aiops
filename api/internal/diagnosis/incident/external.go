package incident

import (
	"context"
	"fmt"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

type ExternalAlert struct {
	Source     string `json:"source"`
	SourceID   string `json:"sourceId"`
	ID         string `json:"id"`
	Occurrence string `json:"occurrence"`
	RequestID  string `json:"requestId"`
}

func (s *Server) StartExternal(ctx context.Context, p identity.Principal, env, biz string, in ExternalAlert) (any, error) {
	if env == "" || biz == "" || p.Subject == "" || !validID(in.RequestID) || len(in.RequestID) > 128 {
		return nil, badInput
	}
	if s.ValidateActor != nil && s.ValidateActor(ctx, p) != nil {
		return nil, ErrForbidden
	}
	ref := alertRef{Source: in.Source, SourceID: in.SourceID, ID: in.ID}
	if ref.Occurrence.UnmarshalText([]byte(in.Occurrence)) != nil {
		return nil, badInput
	}
	if err := s.require(ctx, p, CreatePermission, Scope{}, true); err != nil {
		return nil, err
	}
	// Check the integration grant before resolving live cluster resources.
	scope, _, err := s.healthSnapshot(ctx, p, ref.Source, ref.SourceID, ref.ID, false)
	if err != nil || scope.Environment != env || scope.Business != biz {
		return nil, ErrNotFound
	}
	item, err := s.resolveAlert(ctx, p, ref)
	if err != nil || item.Scope.EnvironmentID != env || item.Scope.BusinessID != biz {
		return nil, ErrNotFound
	}
	return s.Store.acceptInvestigation(ctx, p, in.RequestID, ref, item)
}

// BotQuery is restricted to the bound business and to the operator's live permissions.
func (s *Server) BotQuery(ctx context.Context, p identity.Principal, env, biz, command, id, key string) (string, error) {
	switch command {
	case "分析":
		list, e := s.MCPRead(ctx, "search_alerts_v2", env, biz, "")
		if e != nil {
			return "", e
		}
		var pick *activeAlert
		for _, a := range list.(map[string]any)["items"].([]activeAlert) {
			if a.ID == id {
				if pick != nil {
					return "", ErrConflict
				}
				pick = &a
			}
		}
		if pick == nil {
			return "", ErrNotFound
		}
		v, e := s.StartExternal(ctx, p, env, biz, ExternalAlert{pick.Source, pick.SourceID, id, pick.StartedAt.Format("2006-01-02T15:04:05.999999999Z07:00"), key})
		if e != nil {
			return "", e
		}
		x := v.(investigation)
		return "已受理调查 " + x.ID + "。回复「进度 " + x.ID + "」查询。", nil
	case "进度":
		view, e := s.MCPRead(ctx, "get_investigation", env, biz, id)
		if e != nil {
			return "", e
		}
		v := view.(map[string]any)
		item, e := s.rcaIncident(ctx, p, v["incidentId"].(string), RCARead)
		if e != nil || item.Scope.EnvironmentID != env || item.Scope.BusinessID != biz {
			return "", ErrForbidden
		}
		state, _ := v["state"].(string)
		status := map[string]string{"pending": "等待调查", "collecting": "采集证据中", "queued": "排队中", "running": "正在分析", "succeeded": "分析完成", "failed": "调查失败", "stopped": "已停止"}[state]
		if status == "" {
			status = "调查状态"
		}
		text := fmt.Sprintf("%s · %s（%s）", item.DisplayKey, status, state)
		if v["stale"] == true {
			return text + "。事件已变更，请在控制台重新核对。", nil
		}
		scores, ok := v["support"].(map[string]int)
		if !ok || len(scores) == 0 {
			return text, nil
		}
		run := v["runId"].(string)
		job, e := readRun(ctx, s.Store.db, item.ID, run)
		if e != nil || evidenceCurrent(ctx, s.Store.db, job) != nil {
			return "", ErrNotFound
		}
		versions, e := runRevisions(ctx, s.Store.db, run)
		if e != nil || len(versions) == 0 {
			return "", ErrNotFound
		}
		comparison := versions[0].Conclusion.Comparison
		if comparison == nil || comparison.IncidentVersion != item.Version {
			return "", ErrConflict
		}
		return botSummary(text, comparison.Candidates, scores), nil
	}
	return "请发送「分析 告警ID」或「进度 调查ID」。", nil
}

// The encrypted application response is addressed only to the authorized
// operator. Raw evidence and executable remediation steps stay in the Portal.
func botSummary(text string, candidates []RCACandidate, scores map[string]int) string {
	clean := func(s string, limit int) string {
		return strings.Join(strings.Fields(sanitizer.WikiText(s, limit)), " ")
	}
	for n, c := range candidates {
		if score, ok := scores[c.ID]; ok && n < 3 {
			line := fmt.Sprintf("\n%d. %s · 支持度 %d 分\n验证建议　%s", n+1, clean(c.Title, 54), score, clean(c.Verify, 72))
			if len(text)+len(line) > 1750 {
				break
			}
			text += line
		}
	}
	return text + "\n请在事件 RCA 核对证据和处置风险后人工复核。"
}
