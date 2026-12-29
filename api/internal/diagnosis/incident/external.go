package incident

import (
	"context"
	"fmt"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type ExternalAlert struct {
	Source     string `json:"source"`
	SourceID   string `json:"sourceId"`
	ID         string `json:"id"`
	Occurrence string `json:"occurrence"`
	RequestID  string `json:"requestId"`
}

func (s *Server) StartExternal(ctx context.Context, p identity.Principal, env, biz string, in ExternalAlert) (any, error) {
	return s.startExternal(ctx, p, env, biz, in, false)
}

func (s *Server) startExternal(ctx context.Context, p identity.Principal, env, biz string, in ExternalAlert, bot bool) (investigation, error) {
	if env == "" || biz == "" || p.Subject == "" || !validID(in.RequestID) || len(in.RequestID) > 128 {
		return investigation{}, badInput
	}
	if s.ValidateActor != nil && s.ValidateActor(ctx, p) != nil {
		return investigation{}, ErrForbidden
	}
	ref := alertRef{Source: in.Source, SourceID: in.SourceID, ID: in.ID}
	if ref.Occurrence.UnmarshalText([]byte(in.Occurrence)) != nil {
		return investigation{}, badInput
	}
	if err := s.require(ctx, p, CreatePermission, Scope{}, true); err != nil {
		return investigation{}, err
	}
	// Check the integration grant before resolving live cluster resources.
	scope, _, err := s.healthSnapshot(ctx, p, ref.Source, ref.SourceID, ref.ID, false)
	if err != nil || scope.Environment != env || scope.Business != biz {
		return investigation{}, ErrNotFound
	}
	item, err := s.resolveAlert(ctx, p, ref)
	if err != nil || item.Scope.EnvironmentID != env || item.Scope.BusinessID != biz {
		return investigation{}, ErrNotFound
	}
	return s.Store.acceptFrom(ctx, p, in.RequestID, ref, item, bot)
}

// BotQuery is restricted to the bound business and to the operator's live permissions.
func (s *Server) BotQuery(ctx context.Context, p identity.Principal, env, biz, command, id, key string) (string, error) {
	switch command {
	case "分析":
		x, e := s.startIncoming(ctx, p, env, biz, id, key, false)
		if e != nil {
			return "", e
		}
		return "已受理调查 " + x.ID + "。回复「进度 " + x.ID + "」查询。", nil
	case "进度":
		result, e := s.investigationResult(ctx, p, env, biz, id)
		if e != nil {
			return "", e
		}
		return result.text(), nil
	}
	return "请发送「分析 告警ID」或「进度 调查ID」。", nil
}

// The encrypted application response is addressed only to the authorized
// operator. Raw evidence and executable remediation steps stay in the Portal.
func botSummary(text string, candidates []RCACandidate, scores map[string]int) string {
	clean := func(s string, limit int) string {
		return strings.Join(strings.Fields(safeLine(s, limit)), " ")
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
