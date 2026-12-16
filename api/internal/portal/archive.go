package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/k8sgpt"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

// Import only from an offline export or the retained v1 snapshot. No cluster credentials are used.
func importArchive() error {
	path, id := os.Getenv("AUTH_SQLITE_PATH"), os.Getenv("ARCHIVE_CLUSTER")
	if _, err := os.Stat(path); err != nil || !clusterIDPattern.MatchString(id) {
		return errors.New("existing AUTH_SQLITE_PATH and ARCHIVE_CLUSTER required")
	}
	db, err := identitystore.Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var items []finding.Finding
	switch os.Getenv("ARCHIVE_SOURCE") {
	case "snapshot":
		var raw []byte
		if err = db.QueryRow("SELECT snapshot FROM managed_clusters WHERE id=? AND json_extract(document,'$.mode')='push'", id).Scan(&raw); err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &items); err != nil {
			return err
		}
	case "", "export":
		ns, name := os.Getenv("ARCHIVE_ENGINE_NAMESPACE"), os.Getenv("ARCHIVE_ENGINE_NAME")
		if ns == "" || name == "" {
			return errors.New("specify original ARCHIVE_ENGINE_NAMESPACE and ARCHIVE_ENGINE_NAME")
		}
		var list k8sgpt.ResultList
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, (64<<20)+1))
		if err != nil || len(raw) > 64<<20 || json.Unmarshal(raw, &list) != nil || list.Items == nil || list.Metadata.Continue != "" {
			return errors.New("expected complete ResultList up to 64 MiB")
		}
		for _, v := range list.Items {
			if v.Metadata.Namespace != ns || v.Metadata.Labels["k8sgpts.k8sgpt.ai/name"] != name || v.Metadata.Labels["k8sgpts.k8sgpt.ai/namespace"] != ns || v.Metadata.UID == "" {
				return errors.New("unexpected archive origin")
			}
			items = append(items, finding.FromResult(v))
		}
	default:
		return errors.New("unknown archive source")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	n, err := archiveItems(context.Background(), tx, id, items)
	if err != nil {
		return err
	}
	var unmatched, ambiguous int
	if err = tx.QueryRow("SELECT count(DISTINCT finding_key) FROM finding_reviews WHERE NOT EXISTS (SELECT 1 FROM diagnostic_archive WHERE review_key=finding_key)").Scan(&unmatched); err != nil {
		return err
	}
	if err = tx.QueryRow("SELECT count(*) FROM (SELECT id FROM diagnostic_archive WHERE cluster=? GROUP BY id HAVING count(*)>1)", id).Scan(&ambiguous); err != nil {
		return err
	}
	if err = permissions.RecordDiagnosticOperation(context.Background(), tx, "archive-import", "archive_imported", fmt.Sprintf("%s added=%d ambiguous_ids=%d", id, n, ambiguous)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("cluster=%s records=%d added=%d ambiguous_ids=%d unmatched_review_keys_global=%d\n", id, len(items), n, ambiguous, unmatched)
	return nil
}

func archiveItems(ctx context.Context, tx *sql.Tx, cluster string, items []finding.Finding) (int64, error) {
	var added int64
	for _, item := range items {
		item.Cluster = cluster
		if item.ID == "" || item.Source != finding.SourceK8sGPT || item.Resource.Namespace != "" && item.Resource.Namespace != item.Namespace {
			return 0, errors.New("invalid archive identity")
		}
		key := diagnosis.ReviewKey(item)
		item.ReviewRevision = 0
		item.OriginalDetails = nil
		safe, err := sanitizer.Default().Finding(item)
		if err != nil {
			return 0, err
		}
		data, err := json.Marshal(safe)
		if err != nil {
			return 0, err
		}
		result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO diagnostic_archive(cluster,id,review_key,document) VALUES(?,?,?,?)", cluster, item.ID, key, string(data))
		if err != nil {
			return 0, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		added += n
		if n == 0 {
			var old string
			if err = tx.QueryRowContext(ctx, "SELECT document FROM diagnostic_archive WHERE cluster=? AND id=? AND review_key=?", cluster, item.ID, key).Scan(&old); err != nil || old != string(data) {
				return 0, errors.New("archive key collision; reconcile versions before importing")
			}
		}
	}
	return added, nil
}

func registerArchive(mux *http.ServeMux, a *permissions.Admin, s *identity.Sessions, o *onboarding) {
	mux.HandleFunc("GET /api/v1/history/diagnoses", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		p, err := s.Authenticate(ctx, r)
		if err != nil {
			http.Error(w, "authentication required", 401)
			return
		}
		cluster, id := r.URL.Query().Get("cluster"), r.URL.Query().Get("id")
		if _, ok := o.scopedCluster(cluster); !ok || permissions.MustChangePassword(p) || id == "" || len(id) > 253 {
			http.NotFound(w, r)
			return
		}
		var key string
		var raw []byte
		var item finding.Finding
		err = o.store.QueryRowContext(ctx, "SELECT review_key,document FROM diagnostic_archive WHERE cluster=? AND id=? GROUP BY cluster,id HAVING count(*)=1", cluster, id).Scan(&key, &raw)
		if err != nil || json.Unmarshal(raw, &item) != nil || item.ID != id || item.Cluster != cluster || item.Namespace == "" && !permissions.IsAdministrator(p) {
			http.NotFound(w, r)
			return
		}
		scope := authorization.NamespaceScope(cluster, item.Namespace)
		allowed, err := a.AuthorizeOperation(ctx, p, catalog.FindingRead, authorization.CapabilityFindingsRead, scope, false)
		if err != nil || !allowed {
			http.NotFound(w, r)
			return
		}
		type revision struct {
			Revision   int    `json:"revision"`
			Conclusion string `json:"conclusion"`
		}
		history := []revision{}
		if ok, err := a.AuthorizeOperation(ctx, p, catalog.ReviewRead, "", scope, false); err == nil && ok {
			rows, err := o.store.QueryContext(ctx, "SELECT revision,conclusion FROM finding_reviews WHERE finding_key=? ORDER BY revision DESC LIMIT 50", key)
			if err != nil {
				http.Error(w, "archive unavailable", 503)
				return
			}
			for rows.Next() {
				var v revision
				if rows.Scan(&v.Revision, &v.Conclusion) != nil {
					rows.Close()
					http.Error(w, "archive unavailable", 503)
					return
				}
				v.Conclusion = sanitizer.WikiText(v.Conclusion, 8192)
				history = append(history, v)
			}
			rows.Close()
			if rows.Err() != nil {
				http.Error(w, "archive unavailable", 503)
				return
			}
		}
		a.RecordOperation(ctx, p.Subject, "查看历史诊断", "低", key)
		adminhttp.WriteJSON(w, map[string]any{"item": item, "history": history})
	})
}
