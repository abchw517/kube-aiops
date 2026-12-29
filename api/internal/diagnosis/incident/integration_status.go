package incident

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// No secrets, recipients or payloads. Connection authentication and a transport
// acknowledgement are distinct from an end-user read receipt.
type integrationStatus struct {
	SmartBot        map[string]int    `json:"smartBot,omitempty"`
	BotDeliveries   []BotDeliveryItem `json:"botDeliveries,omitempty"`
	Tools           map[string]int    `json:"tools"`
	Channels        map[string]int    `json:"channels"`
	RuntimeEvidence bool              `json:"runtimeEvidence"`
	BotConfigured   bool              `json:"botConfigured"`
	Relay           string            `json:"relay"`
	IncidentStorage string            `json:"incidentStorage"`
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
	if b := s.smart; b != nil {
		stats := map[string]int{"users": len(b.users), "rooms": len(b.rooms), "textScopes": len(b.TextScopes)}
		if b.connected.Load() {
			stats["connected"] = 1
		}
		if b.Send {
			stats["send"] = 1
		}
		if b.Receive {
			stats["receive"] = 1
		}
		for _, room := range b.rooms {
			if room.SummaryUntil.After(nowUTC()) {
				stats["summaries"]++
			}
		}
		out.SmartBot = stats
		ctx := r.Context()
		var queued, oldest int
		if err := s.Store.db.QueryRowContext(ctx, `SELECT count(*),coalesce(min(received),0) FROM diagnostic_bot_inbox WHERE bot=? AND state IN ('queued','waiting','analyzing')`, b.ID).Scan(&queued, &oldest); err != nil {
			return err
		}
		stats["queued"] = queued
		if queued > 0 {
			stats["oldest"] = int(time.Now().Unix()) - oldest
		}
		var p95, delivered, attention int
		// Terminal acknowledgements store the receive timestamp in due. Take
		// the first acknowledged reply per input, not each retry or status update.
		if err := s.Store.db.QueryRowContext(ctx, `WITH recent AS (
			SELECT i.id,i.received,o.state,o.due FROM diagnostic_bot_inbox i
			LEFT JOIN diagnostic_bot_outbox o ON o.request=i.id WHERE i.bot=? AND i.received>=?
		), delays AS (
			SELECT max(0,min(due)-received) AS elapsed FROM recent WHERE state='accepted' GROUP BY id
		) SELECT coalesce((SELECT elapsed FROM delays ORDER BY elapsed LIMIT 1 OFFSET (SELECT max(0,(count(*)*95+99)/100-1) FROM delays)),0),
		 (SELECT count(*) FROM delays),(SELECT count(*) FROM recent WHERE state IN ('failed','unknown','expired','blocked'))`, b.ID, time.Now().Unix()-86400).Scan(&p95, &delivered, &attention); err != nil {
			return err
		}
		stats["p95"], stats["delivered"], stats["attention"] = p95, delivered, attention
		rows, err := s.Store.db.QueryContext(ctx, `SELECT substr(i.id,1,12),i.received,coalesce(o.id,''),coalesce(o.kind,'input'),coalesce(o.state,i.state),coalesce(o.attempts,0)
   FROM diagnostic_bot_inbox i LEFT JOIN diagnostic_bot_outbox o ON o.request=i.id WHERE i.bot=? ORDER BY i.received DESC,i.rowid DESC,o.rowid DESC LIMIT 30`, b.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row BotDeliveryItem
			if err = rows.Scan(&row.Trace, &row.Received, &row.ID, &row.Kind, &row.State, &row.Attempts); err != nil {
				return err
			}
			out.BotDeliveries = append(out.BotDeliveries, row)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = s.Store.auditAttempt(ctx, p.Subject, "bot_view", "bot="+botHash(b.ID)[:12]); err != nil {
			return err
		}
	}
	adminhttp.WriteJSON(w, out)
	return nil
}

type BotDeliveryItem struct {
	ID       string `json:"id"`
	Trace    string `json:"trace"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Attempts int    `json:"attempts"`
	Received int64  `json:"received"`
}

func (s *Server) retryBotDelivery(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	if !permissions.IsAdministrator(p) {
		return ErrForbidden
	}
	if s.smart == nil || !s.smart.Send {
		return ErrConflict
	}
	id := r.PathValue("deliveryId")
	if !validID(id) {
		return badInput
	}
	attempt, err := requestedVersion(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var trace string
	now := time.Now().Unix()
	err = tx.QueryRowContext(ctx, `UPDATE diagnostic_bot_outbox SET state='pending',due=?
 WHERE id=? AND kind='final' AND attempts=? AND attempts<5 AND state IN ('unknown','failed')
 AND request IN (SELECT id FROM diagnostic_bot_inbox WHERE bot=? AND received>? AND state='done') RETURNING request`, now, id, attempt, s.smart.ID, now-1800).Scan(&trace)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if err = s.botAudit(ctx, tx, trace, p.Subject, "manual_retry · delivery="+id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	adminhttp.WriteJSON(w, map[string]bool{"acknowledged": true})
	return nil
}
