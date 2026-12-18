package incident

import (
	"context"
	"encoding/json"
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
		if _, e = s.rcaIncident(ctx, p, v["incidentId"].(string), RCARead); e != nil {
			return "", e
		}
		result, _ := json.Marshal(v)
		return string(result), nil
	}
	return "请发送「分析 告警ID」或「进度 调查ID」。", nil
}
