package incident

import (
	"net/http"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// Configuration inventory only: no credentials, recipients, endpoints or live
// health assertion. Actual tool and transport outcomes are recorded per event.
type integrationStatus struct {
	Tools           map[string]int `json:"tools"`
	Channels        map[string]int `json:"channels"`
	RuntimeEvidence bool           `json:"runtimeEvidence"`
	BotConfigured   bool           `json:"botConfigured"`
	Relay           string         `json:"relay"`
	IncidentStorage string         `json:"incidentStorage"`
}

func (s *Server) integrationStatus(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	if !permissions.IsAdministrator(p) {
		return ErrForbidden
	}
	out := integrationStatus{Tools: map[string]int{}, Channels: map[string]int{}, RuntimeEvidence: s.RuntimeEvidence != nil, BotConfigured: s.bot != nil, Relay: "local", IncidentStorage: "sqlite"}
	for _, b := range s.bridges {
		out.Tools[b.Kind]++
	}
	for _, channels := range s.Store.channels {
		for _, ch := range channels {
			out.Channels[ch.Channel]++
		}
	}
	out.Channels["wecom"] = len(s.Store.wecom)
	if s.relay != nil {
		out.Relay = "mysql"
		if s.relay.pg {
			out.Relay = "postgres"
		}
	}
	adminhttp.WriteJSON(w, out)
	return nil
}
