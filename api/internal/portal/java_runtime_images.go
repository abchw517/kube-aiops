package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var javaImageCluster = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type javaApprovedImage struct {
	Image         string   `json:"image"`
	ArthasVersion string   `json:"arthasVersion"`
	JDK           string   `json:"jdk"`
	Architectures []string `json:"architectures"`
}

func approvedJavaImages() ([]javaApprovedImage, error) {
	path := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE"))
	if path == "" {
		return []javaApprovedImage{}, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 64 << 10
	payload, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > limit {
		return nil, errors.New("Java image catalog too large")
	}
	var entries []javaApprovedImage
	if err := json.Unmarshal(payload, &entries); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if !(kubernetes.JavaDebugConfig{Image: entry.Image}).Valid() || seen[entry.Image] ||
			strings.TrimSpace(entry.ArthasVersion) == "" || strings.TrimSpace(entry.JDK) == "" || len(entry.Architectures) == 0 {
			return nil, errors.New("invalid Java image catalog entry")
		}
		for _, architecture := range entry.Architectures {
			if strings.TrimSpace(architecture) == "" {
				return nil, errors.New("empty Java image architecture")
			}
		}
		seen[entry.Image] = true
	}
	if entries == nil {
		entries = []javaApprovedImage{}
	}
	return entries, nil
}

func knownJavaImage(entries []javaApprovedImage, image string) bool {
	for _, entry := range entries {
		if entry.Image == image {
			return true
		}
	}
	return false
}

type javaImageRow struct {
	ID          int64  `json:"id"`
	Image       string `json:"image"`
	BaseVersion int64  `json:"baseVersion"`
	Author      string `json:"author"`
	Reviewer    string `json:"reviewer"`
	State       string `json:"state"`
	CreatedAt   int64  `json:"createdAt"`
}

type javaEffectiveImage struct {
	javaruntime.ImageSelection
	Source string `json:"source"`
}

type javaImageReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func resolveJavaImage(ctx context.Context, db javaRuleQuery, cluster, namespace string) (javaEffectiveImage, error) {
	selected := javaEffectiveImage{ImageSelection: javaruntime.ImageSelection{Image: strings.TrimSpace(os.Getenv("JAVA_RUNTIME_DEBUG_IMAGE"))}, Source: "deployment"}
	rows, err := db.QueryContext(ctx, `SELECT id, image, cluster, namespace FROM java_runtime_image_revisions
		WHERE id IN (
			SELECT MAX(id) FROM java_runtime_image_revisions WHERE state='PUBLISHED'
			AND ((cluster=? AND namespace IN (?,'')) OR (cluster='' AND namespace=''))
			GROUP BY cluster, namespace
		) ORDER BY (namespace<>'') DESC, (cluster<>'') DESC`, cluster, namespace)
	if err != nil {
		return selected, err
	}
	defer rows.Close()
	for rows.Next() {
		var revision int64
		var image, chosenCluster, chosenNamespace string
		if err := rows.Scan(&revision, &image, &chosenCluster, &chosenNamespace); err != nil {
			return selected, err
		}
		selected.PolicyRevision = max(selected.PolicyRevision, revision)
		if image == "" {
			continue
		}
		selected.Revision, selected.Image = revision, image
		selected.Source = "global"
		if chosenNamespace != "" {
			selected.Source = "namespace"
		} else if chosenCluster != "" {
			selected.Source = "cluster"
		}
		break
	}
	return selected, rows.Err()
}

func javaImageVersion(ctx context.Context, db javaImageReader, cluster, namespace string) (int64, error) {
	var version int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM java_runtime_image_revisions
		WHERE cluster=? AND namespace=? AND state='PUBLISHED'`, cluster, namespace).Scan(&version)
	return version, err
}

func registerJavaImageRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, store *identitystore.Store) {
	a := javaSessionRoutes{admin: admin, sessions: sessions}
	handler := a.withSession(func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		ctx := r.Context()
		cluster, namespace := r.URL.Query().Get("cluster"), r.URL.Query().Get("namespace")
		if (cluster == "" && namespace != "") || (cluster != "" && !javaImageCluster.MatchString(cluster)) ||
			(namespace != "" && !javaRuleNamespace.MatchString(namespace)) {
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_SCOPE")
			return
		}
		adminRole := permissions.IsAdministrator(p)
		if (!adminRole && (r.Method != http.MethodGet || namespace == "")) ||
			(namespace != "" && !javaScopeAllowed(ctx, admin, p, cluster, namespace)) {
			writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
			return
		}
		entries, err := approvedJavaImages()
		if err != nil {
			writeJavaSessionError(w, http.StatusServiceUnavailable, "IMAGE_CATALOG_UNAVAILABLE")
			return
		}
		if r.Method == http.MethodGet {
			viewJavaImages(w, r, store, cluster, namespace, adminRole, p.Subject, entries)
			return
		}
		var input struct {
			Action  string `json:"action"`
			Image   string `json:"image"`
			Version int64  `json:"version"`
		}
		if !decodeJavaSession(w, r, &input) {
			return
		}
		switch input.Action {
		case "validate", "submit":
			if !(kubernetes.JavaDebugConfig{Image: input.Image}).Valid() || !knownJavaImage(entries, input.Image) {
				writeJavaSessionError(w, http.StatusUnprocessableEntity, "IMAGE_NOT_APPROVED")
				return
			}
			if input.Action == "validate" {
				adminhttp.WriteJSON(w, map[string]bool{"approved": true})
				return
			}
			fallthrough
		case "inherit":
			if input.Action == "inherit" {
				input.Image = ""
			}
			result, err := store.ExecContext(ctx, `INSERT INTO java_runtime_image_revisions(cluster,namespace,image,base_version,author,state,created_at)
				SELECT ?,?,?,?,?,'PENDING',? WHERE ?=(SELECT COALESCE(MAX(id),0) FROM java_runtime_image_revisions WHERE cluster=? AND namespace=? AND state='PUBLISHED')`,
				cluster, namespace, input.Image, input.Version, p.Subject, time.Now().UnixMilli(), input.Version, cluster, namespace)
			if !javaImageMutation(w, result, err) {
				return
			}
		case "publish", "reject":
			if !reviewJavaImage(w, r, store, cluster, namespace, p.Subject, input.Version, input.Action, entries) {
				return
			}
		default:
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_ACTION")
			return
		}
		reference := input.Image
		if reference == "" {
			reference = "v" + strconv.FormatInt(input.Version, 10)
		}
		admin.RecordOperation(ctx, p.Subject, "Java 调试镜像 "+input.Action, "高", cluster+"/"+namespace+" · "+reference)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/diagnostics/java/runtime-images", handler)
	mux.HandleFunc("POST /api/v1/diagnostics/java/runtime-images", handler)
}

func viewJavaImages(w http.ResponseWriter, r *http.Request, store *identitystore.Store, cluster, namespace string, admin bool, viewer string, entries []javaApprovedImage) {
	ctx := r.Context()
	effective, err := resolveJavaImage(ctx, store, cluster, namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	version, err := javaImageVersion(ctx, store, cluster, namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	history := []javaImageRow{}
	if admin {
		rows, err := store.QueryContext(ctx, `SELECT id,image,base_version,author,reviewer,state,created_at
			FROM java_runtime_image_revisions WHERE cluster=? AND namespace=? ORDER BY id DESC LIMIT 30`, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var row javaImageRow
			if err := rows.Scan(&row.ID, &row.Image, &row.BaseVersion, &row.Author, &row.Reviewer, &row.State, &row.CreatedAt); err != nil {
				respondJavaSessionError(w, err)
				return
			}
			history = append(history, row)
		}
		if err := rows.Err(); err != nil {
			respondJavaSessionError(w, err)
			return
		}
	} else {
		filtered := []javaApprovedImage{}
		for _, entry := range entries {
			if entry.Image == effective.Image {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	adminhttp.WriteJSON(w, map[string]any{"effective": effective, "version": version, "history": history, "catalog": entries, "canEdit": admin, "viewer": viewer})
}

func reviewJavaImage(w http.ResponseWriter, r *http.Request, store *identitystore.Store, cluster, namespace, reviewer string, id int64, action string, entries []javaApprovedImage) bool {
	ctx := r.Context()
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	defer tx.Rollback()
	var row javaImageRow
	err = tx.QueryRowContext(ctx, `SELECT image,base_version,author,state FROM java_runtime_image_revisions WHERE id=? AND cluster=? AND namespace=?`,
		id, cluster, namespace).Scan(&row.Image, &row.BaseVersion, &row.Author, &row.State)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (row.State != "PENDING" || row.Author == reviewer) {
		writeJavaSessionError(w, http.StatusConflict, "IMAGE_CHANGE_UNAVAILABLE")
		return false
	}
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	next := "REJECTED"
	if action == "publish" {
		if row.Image != "" && !knownJavaImage(entries, row.Image) {
			writeJavaSessionError(w, http.StatusUnprocessableEntity, "IMAGE_NOT_APPROVED")
			return false
		}
		version, err := javaImageVersion(ctx, tx, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return false
		}
		if version != row.BaseVersion {
			writeJavaSessionError(w, http.StatusConflict, "IMAGE_CHANGE_UNAVAILABLE")
			return false
		}
		next = "PUBLISHED"
	}
	result, err := tx.ExecContext(ctx, `UPDATE java_runtime_image_revisions SET state=?, reviewer=? WHERE id=? AND state='PENDING'`, next, reviewer, id)
	if !javaImageMutation(w, result, err) {
		return false
	}
	if err := tx.Commit(); err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	return true
}

func javaImageMutation(w http.ResponseWriter, result sql.Result, err error) bool {
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	count, err := result.RowsAffected()
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	if count != 1 {
		writeJavaSessionError(w, http.StatusConflict, "IMAGE_CHANGE_UNAVAILABLE")
		return false
	}
	return true
}
