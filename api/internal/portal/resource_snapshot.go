package portal

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

type resourceSnapshot struct {
	Version    int                     `json:"version"`
	Nodes      []kubernetes.NodeStatus `json:"nodes"`
	Namespaces []kubernetes.Namespace  `json:"namespaces"`
}

var nativeName = regexp.MustCompile("^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$")

func (d resourceSnapshot) valid() bool {
	if d.Version != 2 || len(d.Nodes) == 0 || len(d.Namespaces) == 0 || len(d.Nodes) > 10000 || len(d.Namespaces) > 10000 {
		return false
	}
	seen := map[string]bool{}
	for _, n := range d.Nodes {
		if len(n.Name) > 253 || !nativeName.MatchString(n.Name) || seen[n.Name] || n.Ready != "True" && n.Ready != "False" && n.Ready != "Unknown" {
			return false
		}
		seen[n.Name] = true
	}
	clear(seen)
	for _, n := range d.Namespaces {
		if len(n.Name) > 63 || !clusterIDPattern.MatchString(n.Name) || seen[n.Name] {
			return false
		}
		seen[n.Name] = true
	}
	return true
}

// Capture time, credential, configuration and both collections advance together.
func (o *onboarding) acceptNative(w http.ResponseWriter, r *http.Request, id, hash, config string, d resourceSnapshot, captured, now time.Time) {
	ctx := r.Context()
	tx, err := o.store.BeginTx(ctx, nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer tx.Rollback()
	raw, _ := json.Marshal(collectionData{Version: 2, Nodes: d.Nodes, Namespaces: d.Namespaces, CheckedAtNanos: captured.UnixNano(), NodeSampleAt: captured.Unix()})
	result, err := tx.ExecContext(ctx, "UPDATE managed_clusters SET reported_at=?,captured_at=? WHERE id=? AND document=? AND token_hash=? AND captured_at<?", now.Unix(), captured.UnixNano(), id, config, hash, captured.UnixNano())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		var found int
		if tx.QueryRowContext(ctx, "SELECT 1 FROM managed_clusters m JOIN cluster_collection c ON m.id=c.id WHERE m.id=? AND m.document=? AND token_hash=? AND captured_at=? AND c.document=?", id, config, hash, captured.UnixNano(), string(raw)).Scan(&found) == nil {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(409)
		return
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cluster_collection(id,first_at,validated_at,checked_at,document) VALUES (?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET first_at=CASE WHEN first_at=0 THEN excluded.first_at ELSE first_at END,
 validated_at=excluded.validated_at,checked_at=excluded.checked_at,document=excluded.document`, id, now.Unix(), now.Unix(), now.Unix(), string(raw))
	if err != nil || tx.Commit() != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}
