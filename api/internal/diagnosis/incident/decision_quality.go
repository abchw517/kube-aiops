package incident

import (
	"context"
	"encoding/json"
)

type DecisionQuality struct {
	Runs       int `json:"runs"`
	Reviewed   int `json:"reviewed"`
	Accepted   int `json:"accepted"`
	First      int `json:"first"`
	Verified   int `json:"verified"`
	Failed     int `json:"failed"`
	RolledBack int `json:"rolledBack"`
}

// Only a run's newest revision counts. Exclude snapshots that became
// inaccessible after an incident split or merge, as getRCA does.
func decisionQuality(ctx context.Context, db queryRows, id string) (DecisionQuality, error) {
	var q DecisionQuality
	rows, err := db.QueryContext(ctx, `WITH recent AS (
 SELECT r.id,r.snapshots FROM diagnostic_rca_run r
 JOIN diagnostic_rca_comparison c ON c.run_id=r.id
 WHERE r.incident_id=? AND r.state='succeeded'
 ORDER BY r.created_at DESC,r.id DESC LIMIT 100)
 SELECT v.conclusion,i.first_seen FROM recent r JOIN diagnostic_incident i ON i.id=? JOIN diagnostic_rca_revision v ON v.run_id=r.id
 WHERE v.version=(SELECT MAX(version) FROM diagnostic_rca_revision WHERE run_id=r.id)
 AND NOT EXISTS(SELECT 1 FROM json_each(CAST(r.snapshots AS TEXT)) j
 WHERE NOT EXISTS(SELECT 1 FROM diagnostic_evidence e WHERE e.incident_id=? AND e.id=json_extract(j.value,'$.id')))`, id, id, id)
	if err != nil {
		return q, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var c RCAConclusion
		var first int64
		if err = rows.Scan(&raw, &first); err != nil {
			return q, err
		}
		if err = json.Unmarshal(raw, &c); err != nil {
			return q, err
		}
		x := c.Comparison
		if x == nil {
			continue
		}
		q.Runs++
		if x.Review == nil {
			continue
		}
		q.Reviewed++
		if x.Review.Decision != "confirm" {
			continue
		}
		q.Accepted++
		if len(x.Candidates) > 0 && x.Candidates[0].ID == x.Review.CandidateID {
			q.First++
		}
		if x.Receipt != nil && x.Receipt.EndedAt.UnixMilli() >= first-300000 {
			switch x.Receipt.Outcome {
			case "verified":
				q.Verified++
			case "failed":
				q.Failed++
			case "rolled_back":
				q.RolledBack++
			}
		}
	}
	return q, rows.Err()
}
