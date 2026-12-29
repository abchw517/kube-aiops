package incident

import (
	"context"
	"errors"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

// Only fixed error categories and numeric HTTP status may leave the model boundary.
func classifyModelError(ctx context.Context, err error) (state, code string, status int) {
	var chat *holmes.ChatError
	if errors.As(err, &chat) {
		status = chat.UpstreamStatus
		if chat.Code == "HOLMES_CHAT_TIMEOUT" {
			return "timed_out", "model_timeout", status
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timed_out", "model_timeout", status
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		// A deliberate cancel is already persisted by cancelRun; the stale worker
		// cannot overwrite it. A process interruption can be explicitly retried.
		return "failed", "model_interrupted", status
	}
	if errors.Is(err, holmes.ErrUnconfigured) {
		return "failed", "model_unconfigured", status
	}
	if chat != nil {
		if code := map[string]string{
			"HOLMES_CHAT_BUSY":             "model_busy",
			"HOLMES_CHAT_CONNECT_FAILED":   "model_connect_failed",
			"HOLMES_CHAT_ENDPOINT_INVALID": "model_endpoint_invalid",
			"HOLMES_CHAT_AUTH_FAILED":      "model_auth_failed",
			"HOLMES_CHAT_ROUTE_NOT_FOUND":  "model_route_not_found",
			"HOLMES_CHAT_REQUEST_REJECTED": "model_request_rejected",
			"HOLMES_CHAT_RATE_LIMITED":     "model_rate_limited",
			"HOLMES_CHAT_UPSTREAM_ERROR":   "model_upstream_error",
			"HOLMES_CHAT_INVALID_RESPONSE": "invalid_model_response",
		}[chat.Code]; code != "" {
			return "failed", code, status
		}
	}
	return "failed", "model_unavailable", status
}
