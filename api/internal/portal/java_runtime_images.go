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
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var javaImageCluster = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

type javaCatalogImage struct {
	Image         string   `json:"image"`
	ArthasVersion string   `json:"arthasVersion"`
	JDK           string   `json:"jdk"`
	Architectures []string `json:"architectures"`
	Name          string   `json:"name,omitempty"`
	Note          string   `json:"note"`
	Author        string   `json:"author"`
	CreatedAt     int64    `json:"createdAt"`
}

func legacyJavaImages() ([]javaCatalogImage, error) {
	path := strings.TrimSpace(os.Getenv("JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE"))
	if path == "" {
		return []javaCatalogImage{}, nil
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
	var entries []javaCatalogImage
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
	return entries, nil
}

func importLegacyJavaImages(ctx context.Context, store *identitystore.Store) error {
	entries, err := legacyJavaImages()
	if err != nil || len(entries) == 0 {
		return err
	}
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, entry := range entries {
		architectures, err := json.Marshal(entry.Architectures)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertJavaImage+" ON CONFLICT(image) DO NOTHING",
			entry.Image, entry.ArthasVersion, entry.JDK, string(architectures), entry.Name, "", "部署配置导入", time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const insertJavaImage = `INSERT INTO java_runtime_image_catalog(image,arthas_version,jdk,architectures,name,note,author,created_at)
	VALUES(?,?,?,?,?,?,?,?)`

type javaImageRow struct {
	ID           int64  `json:"id"`
	Image        string `json:"image"`
	BaseVersion  int64  `json:"baseVersion"`
	Author       string `json:"author"`
	CreatedAt    int64  `json:"createdAt"`
	Note         string `json:"note"`
	RollbackFrom int64  `json:"rollbackFrom"`
	Operation    string `json:"operation,omitempty"`
	DeletedAt    int64  `json:"deletedAt,omitempty"`
	DeletedBy    string `json:"deletedBy,omitempty"`
}

type javaEffectiveImage struct {
	javaruntime.ImageSelection
	Source string `json:"source"`
}

type javaImageReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type javaImageWriter interface {
	javaImageReader
	ExecContext(context.Context, string, ...any) (sql.Result, error)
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

type javaImageAccess struct {
	Read     bool
	Register bool
	Publish  bool
	Rollback bool
	Delete   bool
}

func javaImagePermissions(ctx context.Context, admin *permissions.Admin, p identity.Principal, cluster, namespace string) (access javaImageAccess, err error) {
	access.Register, err = admin.AuthorizeOperation(ctx, p, catalog.JavaImageRegister, "", authorization.GlobalScope(), false)
	if err != nil {
		return access, err
	}
	if permissions.IsAdministrator(p) {
		access.Read, access.Publish, access.Rollback, access.Delete = true, true, true, true
		return access, nil
	}
	scope := authorization.NamespaceScope(cluster, namespace)
	publish, rollback, deleteVersion := catalog.JavaImagePublish, catalog.JavaImageRollback, catalog.JavaImageDelete
	switch {
	case cluster == "":
		scope = authorization.GlobalScope()
		publish, rollback, deleteVersion = catalog.JavaImageGlobalPublish, catalog.JavaImageGlobalRollback, catalog.JavaImageGlobalDelete
	case namespace == "":
		publish, rollback, deleteVersion = catalog.JavaImageClusterPublish, catalog.JavaImageClusterRollback, catalog.JavaImageClusterDelete
	default:
		access.Read, err = admin.AuthorizeOperation(ctx, p, catalog.JavaRuntimeRead, authorization.CapabilityResourcesRead, scope, false)
		if err != nil || !access.Read {
			return access, err
		}
	}
	access.Publish, err = admin.AuthorizeOperation(ctx, p, publish, "", scope, false)
	if err != nil {
		return access, err
	}
	access.Rollback, err = admin.AuthorizeOperation(ctx, p, rollback, "", scope, false)
	if err != nil {
		return access, err
	}
	access.Delete, err = admin.AuthorizeOperation(ctx, p, deleteVersion, "", scope, false)
	access.Read = access.Read || access.Publish || access.Rollback || access.Delete
	return access, err
}

type javaImageChange struct {
	Action           string   `json:"action"`
	Image            string   `json:"image"`
	Version          *int64   `json:"version"`
	Target           int64    `json:"target"`
	Note             string   `json:"note"`
	ArthasVersion    string   `json:"arthasVersion"`
	JDK              string   `json:"jdk"`
	Architectures    []string `json:"architectures"`
	Name             string   `json:"name,omitempty"`
	LegacyCapability bool     `json:"authenticated,omitempty"` // Decode requests from older consoles.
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
		access, err := javaImagePermissions(ctx, admin, p, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		if r.Method == http.MethodGet {
			if !access.Read && !(access.Register && cluster == "") {
				writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
				return
			}
			viewJavaImages(w, r, store, cluster, namespace, access)
			return
		}
		var input javaImageChange
		if !decodeJavaSession(w, r, &input) {
			return
		}
		input.Note = strings.TrimSpace(input.Note)
		var allowed bool
		switch input.Action {
		case "register":
			allowed = access.Register && cluster == ""
		case "publish", "inherit":
			allowed = access.Publish
		case "register-publish":
			allowed = access.Register && access.Publish
		case "rollback":
			allowed = access.Rollback
		case "delete":
			allowed = access.Delete
		default:
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_ACTION")
			return
		}
		if !allowed {
			writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
			return
		}
		switch input.Action {
		case "register":
			if !registerJavaCatalogImage(w, ctx, store, p.Subject, input) {
				return
			}
		case "register-publish":
			tx, err := store.BeginTx(ctx, nil)
			if err != nil {
				respondJavaSessionError(w, err)
				return
			}
			defer tx.Rollback()
			if !registerJavaCatalogImage(w, ctx, tx, p.Subject, input) ||
				!publishJavaImage(w, ctx, tx, cluster, namespace, p.Subject, input) {
				return
			}
			if err := tx.Commit(); err != nil {
				respondJavaSessionError(w, err)
				return
			}
		case "delete":
			if !deleteJavaImageVersion(w, ctx, store, cluster, namespace, p.Subject, input) {
				return
			}
		default:
			if !publishJavaImage(w, ctx, store, cluster, namespace, p.Subject, input) {
				return
			}
		}
		reference := input.Image
		if input.Action == "rollback" || input.Action == "delete" {
			reference = "v" + strconv.FormatInt(input.Target, 10)
		}
		admin.RecordOperation(ctx, p.Subject, "Java 调试镜像 "+input.Action, "高", cluster+"/"+namespace+" · "+reference)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/diagnostics/java/runtime-images", handler)
	mux.HandleFunc("POST /api/v1/diagnostics/java/runtime-images", handler)
}

func javaImageCatalogEntry(ctx context.Context, db javaImageReader, image string) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM java_runtime_image_catalog WHERE image=?)", image).Scan(&exists)
	return exists, err
}

func registerJavaCatalogImage(w http.ResponseWriter, ctx context.Context, store javaImageWriter, author string, input javaImageChange) bool {
	input.ArthasVersion, input.JDK = strings.TrimSpace(input.ArthasVersion), strings.TrimSpace(input.JDK)
	input.Name = strings.TrimSpace(input.Name)
	if !(kubernetes.JavaDebugConfig{Image: input.Image}).Valid() {
		writeJavaSessionError(w, http.StatusUnprocessableEntity, "INVALID_IMAGE_DIGEST")
		return false
	}
	slices.Sort(input.Architectures)
	if input.ArthasVersion == "" || utf8.RuneCountInString(input.ArthasVersion) > 40 ||
		input.JDK == "" || utf8.RuneCountInString(input.JDK) > 40 || utf8.RuneCountInString(input.Note) > 240 ||
		utf8.RuneCountInString(input.Name) > 60 || (input.Action == "register-publish" && input.Name == "") ||
		len(input.Architectures) == 0 || len(input.Architectures) > 2 ||
		len(slices.Compact(input.Architectures)) != len(input.Architectures) ||
		slices.ContainsFunc(input.Architectures, func(arch string) bool { return arch != "amd64" && arch != "arm64" }) {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_METADATA")
		return false
	}
	architectures, err := json.Marshal(input.Architectures)
	if err != nil {
		respondJavaSessionError(w, err)
		return false
	}
	result, err := store.ExecContext(ctx, insertJavaImage+" ON CONFLICT(image) DO NOTHING",
		input.Image, input.ArthasVersion, input.JDK, string(architectures), input.Name, input.Note, author, time.Now().UnixMilli())
	return javaImageMutation(w, result, err, "IMAGE_ALREADY_REGISTERED")
}

func publishJavaImage(w http.ResponseWriter, ctx context.Context, store javaImageWriter, cluster, namespace, author string, input javaImageChange) bool {
	if input.Version == nil || *input.Version < 0 || input.Note == "" || utf8.RuneCountInString(input.Note) > 240 ||
		(input.Action == "rollback" && (input.Target < 1 || input.Target == *input.Version)) ||
		(input.Action == "inherit" && (cluster == "" || *input.Version == 0)) {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_CHANGE")
		return false
	}
	image := ""
	switch input.Action {
	case "publish", "register-publish":
		image = input.Image
		if !(kubernetes.JavaDebugConfig{Image: image}).Valid() {
			writeJavaSessionError(w, http.StatusUnprocessableEntity, "INVALID_IMAGE_DIGEST")
			return false
		}
	case "rollback":
		err := store.QueryRowContext(ctx, `SELECT image FROM java_runtime_image_revisions
			WHERE id=? AND cluster=? AND namespace=? AND state='PUBLISHED'`, input.Target, cluster, namespace).Scan(&image)
		if errors.Is(err, sql.ErrNoRows) {
			writeJavaSessionError(w, http.StatusConflict, "IMAGE_CHANGE_UNAVAILABLE")
			return false
		}
		if err != nil {
			respondJavaSessionError(w, err)
			return false
		}
	}
	if image != "" {
		registered, err := javaImageCatalogEntry(ctx, store, image)
		if err != nil {
			respondJavaSessionError(w, err)
			return false
		}
		if !registered || !(kubernetes.JavaDebugConfig{Image: image}).Valid() {
			writeJavaSessionError(w, http.StatusUnprocessableEntity, "IMAGE_NOT_REGISTERED")
			return false
		}
	}
	rollbackFrom := int64(0)
	if input.Action == "rollback" {
		rollbackFrom = input.Target
	}
	// The version precondition and the new, effective history row are written together.
	result, err := store.ExecContext(ctx, `INSERT INTO java_runtime_image_revisions(cluster,namespace,image,base_version,author,state,created_at,note,rollback_from,operation)
		SELECT ?,?,?,?,?,'PUBLISHED',?,?,?,? WHERE ?=(SELECT COALESCE(MAX(id),0)
			FROM java_runtime_image_revisions WHERE cluster=? AND namespace=? AND state='PUBLISHED')
		AND NOT EXISTS(SELECT 1 FROM java_runtime_image_revisions WHERE id=? AND image=?)
		AND (?=0 OR EXISTS(SELECT 1 FROM java_runtime_image_revisions
			WHERE id=? AND cluster=? AND namespace=? AND state='PUBLISHED'))`,
		cluster, namespace, image, *input.Version, author, time.Now().UnixMilli(), input.Note, rollbackFrom, input.Action,
		*input.Version, cluster, namespace, *input.Version, image, rollbackFrom, rollbackFrom, cluster, namespace)
	return javaImageMutation(w, result, err, "IMAGE_CHANGE_UNAVAILABLE")
}

func deleteJavaImageVersion(w http.ResponseWriter, ctx context.Context, store javaImageWriter, cluster, namespace, author string, input javaImageChange) bool {
	if input.Version == nil || *input.Version < 1 || input.Target < 1 {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_IMAGE_CHANGE")
		return false
	}
	// Keep the immutable revision and its references, while excluding it from published
	// selections even when an older API binary reads the same database.
	result, err := store.ExecContext(ctx, `UPDATE java_runtime_image_revisions
		SET state='REJECTED', deleted_at=?, deleted_by=?
		WHERE id=? AND cluster=? AND namespace=? AND state='PUBLISHED' AND id<?
		AND ?=(SELECT MAX(id) FROM java_runtime_image_revisions WHERE cluster=? AND namespace=? AND state='PUBLISHED')`,
		time.Now().UnixMilli(), author, input.Target, cluster, namespace, *input.Version, *input.Version, cluster, namespace)
	return javaImageMutation(w, result, err, "IMAGE_DELETE_UNAVAILABLE")
}

func viewJavaImages(w http.ResponseWriter, r *http.Request, store *identitystore.Store, cluster, namespace string, access javaImageAccess) {
	ctx := r.Context()
	tx, err := store.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	defer tx.Rollback()
	entries, err := listJavaCatalogImages(ctx, tx)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	var version int64
	var effective, inherited *javaEffectiveImage
	history, deletedHistory := []javaImageRow{}, []javaImageRow{}
	if access.Read {
		image, err := resolveJavaImage(ctx, tx, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		effective = &image
		revisions, err := listJavaImageHistory(ctx, tx, cluster, namespace)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		for _, revision := range revisions {
			if revision.DeletedAt != 0 {
				deletedHistory = append(deletedHistory, revision)
			} else {
				history = append(history, revision)
			}
		}
		if cluster != "" && slices.ContainsFunc(history, func(revision javaImageRow) bool { return revision.Image == "" }) {
			parentCluster := ""
			if namespace != "" {
				parentCluster = cluster
			}
			parent, err := resolveJavaImage(ctx, tx, parentCluster, "")
			if err != nil {
				respondJavaSessionError(w, err)
				return
			}
			inherited = &parent
		}
		if len(history) > 0 {
			version = history[0].ID
		}
	}
	view := map[string]any{
		"version": version, "history": history, "deletedHistory": deletedHistory, "catalog": entries,
		"canRegister": access.Register, "canPublish": access.Publish, "canRollback": access.Rollback, "canDelete": access.Delete,
	}
	if effective != nil {
		view["effective"] = effective
	}
	if inherited != nil {
		view["inherited"] = inherited
	}
	if err := tx.Commit(); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, view)
}

func listJavaCatalogImages(ctx context.Context, db javaRuleQuery) ([]javaCatalogImage, error) {
	rows, err := db.QueryContext(ctx, `SELECT image,arthas_version,jdk,architectures,name,note,author,created_at
		FROM java_runtime_image_catalog ORDER BY created_at DESC,image`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []javaCatalogImage{}
	for rows.Next() {
		var entry javaCatalogImage
		var architectures string
		if err := rows.Scan(&entry.Image, &entry.ArthasVersion, &entry.JDK, &architectures, &entry.Name, &entry.Note, &entry.Author, &entry.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(architectures), &entry.Architectures); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func listJavaImageHistory(ctx context.Context, db javaRuleQuery, cluster, namespace string) ([]javaImageRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,image,base_version,author,created_at,note,rollback_from,operation,deleted_at,deleted_by
		FROM java_runtime_image_revisions WHERE cluster=? AND namespace=? AND (state='PUBLISHED' OR deleted_at>0) ORDER BY id DESC`, cluster, namespace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []javaImageRow{}
	for rows.Next() {
		var row javaImageRow
		if err := rows.Scan(&row.ID, &row.Image, &row.BaseVersion, &row.Author, &row.CreatedAt, &row.Note, &row.RollbackFrom, &row.Operation, &row.DeletedAt, &row.DeletedBy); err != nil {
			return nil, err
		}
		history = append(history, row)
	}
	return history, rows.Err()
}

func javaImageMutation(w http.ResponseWriter, result sql.Result, err error, conflict string) bool {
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
		writeJavaSessionError(w, http.StatusConflict, conflict)
		return false
	}
	return true
}
