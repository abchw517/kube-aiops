package incident

import (
	"context"
	"net/http"
	"strconv"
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

// Read batches before authorizing: auth queries may use the same SQLite pool.
func (s *Store) deliveryBatch(ctx context.Context, after cursor) ([]DeliveryEntry, error) {
	query := `SELECT d.id,d.kind,d.state,d.attempts,d.created,d.ack_by,d.ack_at,d.route,i.id,i.number,i.created_at,i.title,i.environment,i.business,i.cluster,i.namespace FROM diagnostic_delivery d JOIN diagnostic_incident i ON i.id=d.incident_id`
	args := []any{}
	if after.ID != "" {
		query += " WHERE (d.created,d.id)<(?,?)"
		args = append(args, after.Time, after.ID)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY d.created DESC,d.id DESC LIMIT 100", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DeliveryEntry, 0, 100)
	for rows.Next() {
		var entry DeliveryEntry
		d := &entry.Delivery
		var created, ack, number, incidentCreated int64
		var route string
		if err = rows.Scan(&d.ID, &d.Kind, &d.State, &d.Attempts, &created, &d.AckBy, &ack, &route, &entry.IncidentID, &number, &incidentCreated, &entry.Title, &entry.Scope.EnvironmentID, &entry.Scope.BusinessID, &entry.Scope.ClusterID, &entry.Scope.Namespace); err != nil {
			return nil, err
		}
		entry.DisplayKey = displayKey(time.UnixMilli(incidentCreated).UTC().Year(), number)
		d.Channel = routeChannel(route)
		d.Created = time.UnixMilli(created).UTC()
		if ack != 0 {
			at := time.UnixMilli(ack).UTC()
			d.AckAt = &at
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Server) deliveryDirectory(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	if err := s.require(ctx, p, ListPermission, Scope{}, true); err != nil {
		return err
	}
	q := r.URL.Query()
	page, limit := 1, 10
	for name, dest := range map[string]*int{"page": &page, "limit": &limit} {
		if raw, ok := q[name]; ok {
			if len(raw) != 1 {
				return badInput
			}
			v, e := strconv.ParseInt(raw[0], 10, 32)
			if e != nil || v < 1 || (name == "limit" && v > 100) {
				return badInput
			}
			*dest = int(v)
		}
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
	type access struct{ read, update bool }
	authorized := map[Scope]access{}
	out := Page[DeliveryEntry]{Items: []DeliveryEntry{}}
	var after cursor
	total := 0
	last := make([]DeliveryEntry, 0, limit)
	for {
		rows, err := s.Store.deliveryBatch(ctx, after)
		if err != nil {
			return err
		}
		for _, entry := range rows {
			d := entry.Delivery
			after = cursor{Time: d.Created.UnixMilli(), ID: d.ID}
			if channel != "" && channel != d.Channel || state != "" && state != d.State || ack == "yes" && d.AckAt == nil || ack == "no" && d.AckAt != nil {
				continue
			}
			a, ok := authorized[entry.Scope]
			if !ok {
				a.read, err = s.Authorize(ctx, p, ListPermission, entry.Scope, false)
				if err != nil {
					return err
				}
				if a.read {
					a.read, err = s.Authorize(ctx, p, ReadPermission, entry.Scope, false)
					if err != nil {
						return err
					}
				}
				if a.read {
					a.update, err = s.Authorize(ctx, p, UpdatePermission, entry.Scope, false)
					if err != nil {
						return err
					}
				}
				authorized[entry.Scope] = a
			}
			if !a.read {
				continue
			}
			entry.CanAcknowledge = a.update && d.AckAt == nil
			if total%limit == 0 {
				last = last[:0]
			}
			last = append(last, entry)
			if total/limit+1 == page {
				out.Items = append(out.Items, entry)
			}
			total++
		}
		if len(rows) < 100 {
			break
		}
	}
	if pages := max(1, (total+limit-1)/limit); page > pages {
		page = pages
		out.Items = last
	}
	out.Pagination = Pagination{Page: page, Limit: limit, Total: &total}
	adminhttp.WriteJSON(w, out)
	return nil
}
