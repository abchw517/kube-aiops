package portal

import (
	"errors"
	"net/http"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
)

// Registered under the existing administrator-only AI service endpoint.
func serveTimeoutPolicy(w http.ResponseWriter, r *http.Request, actor string) {
	ctx := r.Context()
	workspace := holmes.WorkspaceFrom(ctx)
	if workspace == nil {
		http.Error(w, "调查策略存储不可用", 503)
		return
	}
	var entry holmes.Entry[holmes.TimeoutPolicy]
	var err error
	switch r.Method {
	case http.MethodGet:
		entry, err = holmes.LoadTimeoutPolicy(ctx, workspace)
	case http.MethodPost:
		var input struct {
			Version *int `json:"version"`
			Config  struct {
				SyncSeconds     int  `json:"syncSeconds"`
				RCAModelSeconds int  `json:"rcaModelSeconds"`
				RCATaskSeconds  int  `json:"rcaTaskSeconds"`
				RCALeaseSeconds int  `json:"rcaLeaseSeconds"`
				SlotWaitSeconds *int `json:"slotWaitSeconds"`
				Concurrency     int  `json:"concurrency"`
			} `json:"config"`
		}
		if !adminhttp.Decode(w, r, &input) || input.Version == nil || *input.Version < 0 || input.Config.SlotWaitSeconds == nil {
			http.Error(w, "请求格式或版本无效", 400)
			return
		}
		p := holmes.TimeoutPolicy{SyncSeconds: input.Config.SyncSeconds, RCAModelSeconds: input.Config.RCAModelSeconds,
			RCATaskSeconds: input.Config.RCATaskSeconds, RCALeaseSeconds: input.Config.RCALeaseSeconds,
			SlotWaitSeconds: *input.Config.SlotWaitSeconds, Concurrency: input.Config.Concurrency}
		if e := p.Validate(); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		entry, err = holmes.SaveTimeoutPolicy(ctx, workspace, *input.Version, p, actor, permissions.RecordDiagnosticOperation)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "不支持此方法", 405)
		return
	}
	if errors.Is(err, holmes.ErrConflict) {
		http.Error(w, "调查策略已被其他管理员修改，请刷新后重试", 409)
		return
	}
	if err != nil {
		http.Error(w, "调查策略暂不可用", 503)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"version": entry.Version, "config": entry.Data, "defaults": holmes.DefaultTimeoutPolicy()})
}
