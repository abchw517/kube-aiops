package portal

import (
	"context"
	"database/sql"
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var javaRuleNamespace = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type javaRuleQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type javaRuleSnapshot struct {
	Version      int64                 `json:"version"`
	ScopeVersion int64                 `json:"scopeVersion"`
	Inherited    bool                  `json:"inherited"`
	Config       *kubernetes.JavaRules `json:"config,omitempty"`
}

func loadJavaRuleSnapshot(ctx context.Context, db javaRuleQuery, cluster, namespace string) (javaRuleSnapshot, error) {
	snapshot := javaRuleSnapshot{Inherited: cluster != ""}
	rows, err := db.QueryContext(ctx, `SELECT version,cluster,document FROM java_discovery_revisions WHERE version IN (
  COALESCE((SELECT MAX(version) FROM java_discovery_revisions WHERE cluster=? AND namespace=?),0),
  COALESCE((SELECT MAX(version) FROM java_discovery_revisions WHERE cluster='' AND namespace=''),0)
 ) ORDER BY cluster DESC`, cluster, namespace)
	if err != nil {
		return snapshot, err
	}
	defer rows.Close()
	for rows.Next() {
		var version int64
		var scope string
		var doc []byte
		if err = rows.Scan(&version, &scope, &doc); err != nil {
			return snapshot, err
		}
		var config *kubernetes.JavaRules
		if err = json.Unmarshal(doc, &config); err != nil {
			return snapshot, err
		}
		if scope == cluster {
			snapshot.ScopeVersion = version
		}
		if config != nil && snapshot.Config == nil {
			snapshot.Config = config
			snapshot.Version = version
			snapshot.Inherited = scope != cluster
		}
	}
	return snapshot, rows.Err()
}

type javaRulesRequest struct {
	GlobalDraft  bool                  `json:"globalDraft,omitempty"`
	Inherit      bool                  `json:"inherit,omitempty"`
	Version      int64                 `json:"version"`
	ScopeVersion int64                 `json:"scopeVersion"`
	Config       *kubernetes.JavaRules `json:"config,omitempty"`
}

func ruleDisplay(snapshot javaRuleSnapshot) javaRuleSnapshot {
	if snapshot.Config == nil {
		rules := kubernetes.DefaultJavaRules()
		snapshot.Config = &rules
	}
	return snapshot
}

func (o *onboarding) javaDiscoverySnapshot(ctx context.Context, cluster, namespace string) (javaRuleSnapshot, error) {
	if o.store == nil {
		return javaRuleSnapshot{}, nil
	}
	return loadJavaRuleSnapshot(ctx, o.store, cluster, namespace)
}

func javaScopeAllowed(ctx context.Context, admin *permissions.Admin, p identity.Principal, cluster, namespace string) bool {
	ok, err := admin.AuthorizeOperation(ctx, p, catalog.JavaRuntimeRead, authorization.CapabilityResourcesRead, authorization.NamespaceScope(cluster, namespace), false)
	return err == nil && ok
}

func registerJavaRuleRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, o *onboarding) {
	if o == nil || o.store == nil || o.registry == nil {
		return
	}
	access := javaSessionRoutes{admin: admin, sessions: sessions}
	handler := func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !permissions.IsAdministrator(p) {
			http.Error(w, "forbidden", 403)
			return
		}
		cluster, namespace := r.URL.Query().Get("cluster"), r.URL.Query().Get("namespace")
		global := cluster == "" && namespace == ""
		if !global {
			if !javaRuleNamespace.MatchString(namespace) || cluster == "" || len(cluster) > 180 {
				http.Error(w, "invalid scope", 400)
				return
			}
			if !javaScopeAllowed(r.Context(), admin, p, cluster, namespace) {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("defaults") == "true" {
				adminhttp.WriteJSON(w, ruleDisplay(javaRuleSnapshot{}))
				return
			}
			if strings.HasSuffix(r.URL.Path, "/versions") {
				listJavaRuleVersions(w, r, o.store, cluster, namespace)
				return
			}
			version, err := o.javaDiscoverySnapshot(r.Context(), cluster, namespace)
			if err != nil {
				http.Error(w, "rules unavailable", 503)
				return
			}
			adminhttp.WriteJSON(w, ruleDisplay(version))
			return
		}
		var input javaRulesRequest
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "JSON required", 415)
			return
		}
		if !adminhttp.Decode(w, r, &input) {
			http.Error(w, "invalid JSON", 400)
			return
		}
		if input.Inherit != (input.Config == nil) {
			http.Error(w, "provide either a rule set or explicit inheritance", 400)
			return
		}
		if input.Config != nil {
			if err := input.Config.Validate(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		if strings.HasSuffix(r.URL.Path, "/preview") {
			if global || input.Config == nil {
				http.Error(w, "preview requires scope and draft", 400)
				return
			}
			previewJavaRules(w, r, o, cluster, namespace, input.Config, input.GlobalDraft)
			return
		}
		if global && input.Config == nil {
			http.Error(w, "global rules cannot inherit", 400)
			return
		}
		next, err := saveJavaRuleRevision(r.Context(), o.store, cluster, namespace, p.Subject, input)
		if err != nil {
			http.Error(w, "rules unavailable", 503)
			return
		}
		if next == 0 {
			http.Error(w, "规则版本已变化，请重新加载", 409)
			return
		}
		admin.RecordOperation(r.Context(), p.Subject, "发布 Java 发现规则", "中", cluster+"/"+namespace+" · v"+strconv.FormatInt(next, 10))
		adminhttp.WriteJSON(w, map[string]int64{"version": next})
	}
	mux.HandleFunc("GET /api/v1/diagnostics/java/discovery-rules", access.withSession(handler))
	mux.HandleFunc("POST /api/v1/diagnostics/java/discovery-rules", access.withSession(handler))
	mux.HandleFunc("POST /api/v1/diagnostics/java/discovery-rules/preview", access.withSession(handler))
	mux.HandleFunc("GET /api/v1/diagnostics/java/discovery-rules/versions", access.withSession(handler))
}

func saveJavaRuleRevision(ctx context.Context, store *identitystore.Store, cluster, namespace, actor string, input javaRulesRequest) (int64, error) {
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	current, err := loadJavaRuleSnapshot(ctx, tx, cluster, namespace)
	if err != nil {
		return 0, err
	}
	if current.Version != input.Version || current.ScopeVersion != input.ScopeVersion {
		return 0, nil
	}
	document, err := json.Marshal(input.Config)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO java_discovery_revisions(cluster,namespace,document,actor,created_at) VALUES(?,?,?,?,?)`, cluster, namespace, document, actor, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

type javaRuleRevision struct {
	Version   int64                 `json:"version"`
	CreatedAt int64                 `json:"createdAt"`
	Config    *kubernetes.JavaRules `json:"config,omitempty"`
}

func listJavaRuleVersions(w http.ResponseWriter, r *http.Request, store *identitystore.Store, cluster, namespace string) {
	rows, err := store.QueryContext(r.Context(), `SELECT version,created_at,document FROM java_discovery_revisions WHERE cluster=? AND namespace=? ORDER BY version DESC LIMIT 20`, cluster, namespace)
	if err != nil {
		http.Error(w, "rules unavailable", 503)
		return
	}
	defer rows.Close()
	revisions := []javaRuleRevision{}
	for rows.Next() {
		var revision javaRuleRevision
		var doc []byte
		if err = rows.Scan(&revision.Version, &revision.CreatedAt, &doc); err != nil {
			break
		}
		if err = json.Unmarshal(doc, &revision.Config); err != nil {
			break
		}
		revisions = append(revisions, revision)
	}
	if err != nil || rows.Err() != nil {
		http.Error(w, "rules unavailable", 503)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"items": revisions})
}

func previewJavaRules(w http.ResponseWriter, r *http.Request, o *onboarding, cluster, namespace string, config *kubernetes.JavaRules, globalDraft bool) {
	target, exists := o.registry.Lookup(cluster)
	if cluster == "local" {
		target, exists = o.registry.Local()
	}
	lister, ok := target.Backend.(javaRuntimeCandidateLister)
	if !exists || !ok {
		http.Error(w, "cluster does not expose Kubernetes Pod discovery", 409)
		return
	}
	snapshot, err := o.javaDiscoverySnapshot(r.Context(), cluster, namespace)
	if err != nil {
		http.Error(w, "rules unavailable", 503)
		return
	}
	override := globalDraft && !snapshot.Inherited && snapshot.Config != nil
	if override {
		config = snapshot.Config
	}
	ctx := kubernetes.WithJavaDiscoverySettings(r.Context(), kubernetes.JavaDiscoverySettings{Rules: snapshot.Config, Preview: config})
	page, err := lister.ListJavaRuntimeCandidates(ctx, namespace, 20, "")
	if err != nil {
		http.Error(w, "Pod preview unavailable", 503)
		return
	}
	rows := page.Preview
	if rows == nil {
		rows = []kubernetes.JavaPreviewRow{}
	}
	adminhttp.WriteJSON(w, map[string]any{"items": rows, "scannedPods": page.ScannedPods, "truncated": page.ContinueToken != "", "scopeOverride": override})
}
