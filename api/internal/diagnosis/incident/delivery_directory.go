package incident

import (
	"context"
	"net/http"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type DeliveryEntry struct {
	Delivery       Delivery `json:"delivery"`
	IncidentID     string   `json:"incidentId"`
	DisplayKey     string   `json:"displayKey"`
	Title          string   `json:"title"`
	Scope          Scope    `json:"scope"`
	CanAcknowledge bool     `json:"canAcknowledge"`
}

func (s *Server) deliveryDirectory(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	if err := s.require(ctx, p, ListPermission, Scope{}, true); err != nil {
		return err
	}
	q := r.URL.Query()
	page, err := positiveParam(q, "page", 1, 2147483647)
	if err != nil {
		return err
	}
	limit, err := positiveParam(q, "limit", 10, 100)
	if err != nil {
		return err
	}
	channel, state, ack := q.Get("channel"), q.Get("state"), q.Get("ack")
	switch channel {
	case "", "local", "wecom", "dingtalk", "email", "sms", "voice":
	default:
		return badInput
	}
	switch state {
	case "", "local", "pending", "delegated", "sending", "accepted", "failed", "blocked":
	default:
		return badInput
	}
	switch ack {
	case "", "yes", "no":
	default:
		return badInput
	}

	out, err := s.Store.numberedDeliveries(ctx, page, limit, channel, state, ack, func(scope Scope) (bool, bool, error) {
		for _, action := range []string{ListPermission, ReadPermission} {
			ok, err := s.Authorize(ctx, p, action, scope, false)
			if !ok || err != nil {
				return false, false, err
			}
		}
		canUpdate, err := s.Authorize(ctx, p, UpdatePermission, scope, false)
		return true, canUpdate, err
	})
	if err != nil {
		return err
	}
	adminhttp.WriteJSON(w, out)
	return nil
}

type deliveryAccess func(Scope) (read, update bool, err error)

func (s *Store) numberedDeliveries(ctx context.Context, page, limit int, channel, state, ack string, access deliveryAccess) (Page[DeliveryEntry], error) {
	from := " FROM diagnostic_delivery d JOIN diagnostic_incident i ON i.id=d.incident_id WHERE 1=1"
	var args []any
	if channel != "" {
		// Match routeChannel, including the original unprefixed WeCom routes.
		from += ` AND CASE WHEN d.route='' THEN 'local' WHEN instr(d.route,':')=0 THEN 'wecom' ELSE substr(d.route,1,instr(d.route,':')-1) END=?`
		args = append(args, channel)
	}
	if state != "" {
		from += " AND d.state=?"
		args = append(args, state)
	}
	if ack == "yes" {
		from += " AND d.ack_at<>0"
	} else if ack == "no" {
		from += " AND d.ack_at=0"
	}
	updates := map[Scope]bool{}
	scopes, err := s.allowedScopes(ctx, from, args, func(scope Scope) (bool, error) {
		read, update, err := access(scope)
		if read {
			updates[scope] = update
		}
		return read, err
	})
	if err != nil {
		return Page[DeliveryEntry]{}, err
	}
	from += scopePredicate
	args = append(args, scopes)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Page[DeliveryEntry]{}, err
	}
	defer tx.Rollback()
	var total int
	if err = tx.QueryRowContext(ctx, "SELECT count(*)"+from, args...).Scan(&total); err != nil {
		return Page[DeliveryEntry]{}, err
	}
	out := Page[DeliveryEntry]{Items: []DeliveryEntry{}, Pagination: numberedPage(page, limit, total)}
	rows, err := tx.QueryContext(ctx, "SELECT d.id,d.kind,d.state,d.attempts,d.created,d.ack_by,d.ack_at,d.route,i.id,i.number,i.created_at,i.title,i.environment,i.business,i.cluster,i.namespace"+from+" ORDER BY d.created DESC,d.id DESC LIMIT ? OFFSET ?", append(args, limit, (out.Pagination.Page-1)*limit)...)
	if err != nil {
		return Page[DeliveryEntry]{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry DeliveryEntry
		d := &entry.Delivery
		var created, ack, number, incidentCreated int64
		var route string
		if err = rows.Scan(&d.ID, &d.Kind, &d.State, &d.Attempts, &created, &d.AckBy, &ack, &route, &entry.IncidentID, &number, &incidentCreated, &entry.Title, &entry.Scope.EnvironmentID, &entry.Scope.BusinessID, &entry.Scope.ClusterID, &entry.Scope.Namespace); err != nil {
			return Page[DeliveryEntry]{}, err
		}
		entry.DisplayKey = displayKey(time.UnixMilli(incidentCreated).UTC().Year(), number)
		d.Channel = routeChannel(route)
		d.Created = time.UnixMilli(created).UTC()
		if ack != 0 {
			at := time.UnixMilli(ack).UTC()
			d.AckAt = &at
		}

		entry.CanAcknowledge = updates[entry.Scope] && d.AckAt == nil
		out.Items = append(out.Items, entry)
	}
	if err = rows.Err(); err != nil {
		return Page[DeliveryEntry]{}, err
	}
	return out, tx.Commit()
}
