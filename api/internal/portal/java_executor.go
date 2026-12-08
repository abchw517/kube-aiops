package portal

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

var errJavaExecutorConflict = errors.New("Java executor revision conflict")

type javaExecutorConfig struct {
	Mode        string `json:"mode"`
	Revision    int64  `json:"revision"`
	Enabled     bool   `json:"enabled"`
	Subject     string `json:"subject,omitempty"`
	VerifiedAt  int64  `json:"verifiedAt,omitempty"`
	fingerprint string
	credential  string
}

type javaExecutorChange struct {
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
	Actor    string `json:"actor"`
	At       int64  `json:"at"`
}

func (o *onboarding) assignedJavaNamespace(ctx context.Context, cluster, namespace string) bool {
	if _, ok := o.scopedCluster(cluster); !ok {
		return false
	}
	var assigned bool
	return o.store.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM namespace_business WHERE cluster=? AND namespace=?)`, cluster, namespace).Scan(&assigned) == nil && assigned
}

func (o *onboarding) javaExecutorSource(cluster string) *kubernetes.Client {
	entry, ok := o.scopedCluster(cluster)
	if !ok {
		return nil
	}
	switch backend := entry.Backend.(type) {
	case directoryBackend:
		if backend.spec.Mode == "pull" || (cluster == "local" && backend.spec.Mode == "local") {
			return backend.remote
		}
	case *kubernetes.Client:
		// Deployment-registered clusters also carry a direct client. The caller
		// still checks ownership and verifies this client's identity and RBAC.
		return backend
	}
	return nil
}

func (o *onboarding) javaExecutorConfig(ctx context.Context, cluster, namespace string) (javaExecutorConfig, error) {
	var entry javaExecutorConfig
	err := o.store.QueryRowContext(ctx, `SELECT revision,enabled,fingerprint,subject,credential,verified_at,identity_mode
		FROM java_executor_config WHERE cluster=? AND namespace=?`, cluster, namespace).
		Scan(&entry.Revision, &entry.Enabled, &entry.fingerprint, &entry.Subject, &entry.credential, &entry.VerifiedAt, &entry.Mode)
	if errors.Is(err, sql.ErrNoRows) {
		entry.Mode = "inherit"
		err = nil
	}
	return entry, err
}

func (o *onboarding) javaExecutorState(cluster string, entry javaExecutorConfig) string {
	if entry.Revision == 0 && entry.credential == "" {
		return "unconfigured"
	}
	if !entry.Enabled {
		return "disabled"
	}
	if o.javaExecutorConnectionMatches(cluster, entry) {
		return "verified"
	}
	return "stale"
}

func (o *onboarding) javaExecutorConnectionMatches(cluster string, entry javaExecutorConfig) bool {
	source := o.javaExecutorSource(cluster)
	if source == nil || entry.fingerprint == "" {
		return false
	}
	fingerprint, err := javaExecutorFingerprint(source, entry.Mode)
	return err == nil && fingerprint == entry.fingerprint
}

func javaExecutorFingerprint(source *kubernetes.Client, mode string) (string, error) {
	if mode == "inherit" {
		return source.JavaConnectionFingerprint()
	}
	_, fingerprint, err := source.JavaExecutor("")
	return fingerprint, err
}

func javaExecutorCredentialContext(cluster, namespace, fingerprint string) []byte {
	associatedData, _ := json.Marshal([4]string{"kube-aiops/java-executor/v1", cluster, namespace, fingerprint})
	return associatedData
}

func (o *onboarding) saveJavaExecutor(ctx context.Context, cluster, namespace, actor, action string, entry javaExecutorConfig) error {
	tx, err := o.store.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if entry.Mode == "" {
		entry.Mode = "custom"
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO java_executor_config
		(cluster,namespace,revision,enabled,fingerprint,subject,credential,verified_at,identity_mode) VALUES (?,?,?+1,?,?,?,?,?,?)
		ON CONFLICT(cluster,namespace) DO UPDATE SET
			(revision, enabled, fingerprint, subject, credential, verified_at, identity_mode) =
			(excluded.revision, excluded.enabled, excluded.fingerprint, excluded.subject, excluded.credential, excluded.verified_at, excluded.identity_mode)
		WHERE java_executor_config.revision=excluded.revision-1`,
		cluster, namespace, entry.Revision, entry.Enabled, entry.fingerprint, entry.Subject, entry.credential, entry.VerifiedAt, entry.Mode)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return errJavaExecutorConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO java_executor_history VALUES (?,?,?,?,?,?)`,
		cluster, namespace, entry.Revision+1, action, actor, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func invalidateUnassignedJavaExecutors(ctx context.Context, tx *sql.Tx, cluster string) error {
	const unassigned = `cluster=? AND (fingerprint<>'' OR credential<>'') AND NOT EXISTS (
		SELECT 1 FROM namespace_business WHERE cluster=java_executor_config.cluster AND namespace=java_executor_config.namespace)`
	if _, err := tx.ExecContext(ctx, `INSERT INTO java_executor_history
		SELECT cluster,namespace,revision+1,'unassign','system',? FROM java_executor_config WHERE `+unassigned,
		time.Now().Unix(), cluster); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE java_executor_config SET revision=revision+1,enabled=0,
		credential='',fingerprint='',subject='',verified_at=0,identity_mode='inherit' WHERE `+unassigned, cluster)
	return err
}

func registerJavaExecutorRoutes(mux *http.ServeMux, admin *permissions.Admin, sessions *identity.Sessions, o *onboarding) {
	a := javaSessionRoutes{admin: admin, sessions: sessions, store: o.store}
	handler := a.withSession(func(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
		ctx := r.Context()
		cluster, namespace := r.URL.Query().Get("cluster"), r.URL.Query().Get("namespace")
		target := javaruntime.Target{Cluster: cluster, Namespace: namespace}
		if !javaImageCluster.MatchString(cluster) || !javaRuleNamespace.MatchString(namespace) ||
			!permissions.IsAdministrator(actor) || a.authorize(ctx, actor, target, catalog.JavaRuntimeRead) != nil ||
			!o.assignedJavaNamespace(ctx, cluster, namespace) {
			writeJavaExecutorError(w, http.StatusForbidden, "FORBIDDEN", "当前账号或范围不可管理诊断执行器")
			return
		}
		entry, err := o.javaExecutorConfig(ctx, cluster, namespace)
		if err != nil {
			writeJavaExecutorError(w, http.StatusServiceUnavailable, "EXECUTOR_READ_FAILED", "无法读取诊断执行器")
			return
		}
		if r.Method == http.MethodGet {
			history, err := o.javaExecutorHistory(ctx, cluster, namespace)
			if err != nil {
				writeJavaExecutorError(w, http.StatusServiceUnavailable, "EXECUTOR_HISTORY_FAILED", "无法读取执行器配置记录")
				return
			}
			adminhttp.WriteJSON(w, map[string]any{"config": entry, "state": o.javaExecutorState(cluster, entry), "history": history})
			return
		}
		var input struct {
			Revision int64  `json:"revision"`
			Action   string `json:"action"`
			Mode     string `json:"mode"`
			Token    string `json:"token"`
		}
		if !decodeJavaSession(w, r, &input) {
			return
		}
		if input.Revision != entry.Revision {
			writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_REVISION_CONFLICT", "执行器配置已更新，请刷新后重试")
			return
		}
		switch input.Action {
		case "test", "enable":
			token := strings.TrimSpace(input.Token)
			mode := input.Mode
			if mode == "" {
				mode = entry.Mode
				if token != "" {
					mode = "custom"
				}
			}
			if (mode != "custom" && mode != "inherit") || (mode == "inherit" && token != "") {
				writeJavaExecutorError(w, http.StatusBadRequest, "EXECUTOR_IDENTITY_MODE_INVALID", "执行身份与凭据不匹配")
				return
			}
			if !o.verifyJavaExecutor(w, ctx, cluster, namespace, mode, token, &entry, input.Action == "enable") {
				return
			}
			if input.Action == "test" {
				adminhttp.WriteJSON(w, map[string]string{"subject": entry.Subject})
				return
			}
			entry.Enabled = true
		case "disable":
			if !entry.Enabled {
				writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_ALREADY_DISABLED", "该范围没有启用的执行器配置")
				return
			}
			entry.Enabled = false
		default:
			writeJavaExecutorError(w, http.StatusBadRequest, "EXECUTOR_ACTION_INVALID", "无效的执行器操作")
			return
		}
		o.mu.Lock()
		if !o.assignedJavaNamespace(ctx, cluster, namespace) || (input.Action == "enable" && !o.javaExecutorConnectionMatches(cluster, entry)) {
			o.mu.Unlock()
			writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_SCOPE_CHANGED", "集群连接或命名空间归属已变更，请重新核验")
			return
		}
		err = o.saveJavaExecutor(ctx, cluster, namespace, actor.Subject, input.Action, entry)
		o.mu.Unlock()
		if err != nil {
			if errors.Is(err, errJavaExecutorConflict) {
				writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_REVISION_CONFLICT", "执行器配置已更新，请刷新后重试")
			} else {
				writeJavaExecutorError(w, http.StatusServiceUnavailable, "EXECUTOR_SAVE_FAILED", "无法保存执行器配置")
			}
			return
		}
		admin.RecordOperation(ctx, actor.Subject, "更新 Java 诊断执行器配置", "高", cluster+"/"+namespace)
		adminhttp.WriteJSON(w, map[string]string{"subject": entry.Subject})
	})
	mux.HandleFunc("GET /api/v1/diagnostics/java/executor", handler)
	mux.HandleFunc("POST /api/v1/diagnostics/java/executor", handler)
}

func (o *onboarding) verifyJavaExecutor(w http.ResponseWriter, ctx context.Context, cluster, namespace, mode, token string, entry *javaExecutorConfig, save bool) bool {
	source := o.javaExecutorSource(cluster)
	if source == nil {
		writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_DIRECT_CONNECTION_REQUIRED", "当前集群没有可用的 Kubernetes 直连客户端，请核对集群接入方式及直连配置。")
		return false
	}
	fingerprint, err := javaExecutorFingerprint(source, mode)
	if err != nil {
		writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_CONNECTION_INVALID", "集群直连配置不完整。请核对 Kubernetes API 的 HTTPS 地址和 CA。")
		return false
	}
	if mode == "inherit" {
		probe, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		subject, err := source.CheckJavaExecutor(probe, namespace, "")
		if err != nil {
			writeJavaExecutorProbeError(w, err, "集群连接身份未通过诊断权限核验。请选择已授权的自定义身份，或检查目标命名空间的 RoleBinding。")
			return false
		}
		entry.Subject, entry.Mode = subject, mode
		if save {
			entry.fingerprint, entry.VerifiedAt, entry.credential = fingerprint, time.Now().Unix(), ""
		}
		return true
	}
	associated := javaExecutorCredentialContext(cluster, namespace, fingerprint)
	if token == "" && entry.credential != "" && entry.fingerprint == fingerprint {
		token, _ = o.javaExecutorToken(ctx, cluster, namespace, *entry)
	}
	if token == "" || len(token) > 7000 || strings.ContainsAny(token, "\r\n") {
		writeJavaExecutorError(w, http.StatusBadRequest, "EXECUTOR_TOKEN_INVALID", "请录入独立的诊断 ServiceAccount Token")
		return false
	}
	client, checkedFingerprint, err := source.JavaExecutor(token)
	if err != nil || checkedFingerprint != fingerprint {
		writeJavaExecutorError(w, http.StatusConflict, "EXECUTOR_CUSTOM_CONNECTION_INVALID", "请检查集群 CA 并使用独立的诊断凭据")
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	discoveryIdentity, err := source.KubernetesIdentity(probe)
	if err != nil {
		writeJavaExecutorProbeError(w, err, "无法核验集群连接身份，请重新检查直连配置。")
		return false
	}
	subject, err := client.CheckJavaExecutor(probe, namespace, discoveryIdentity)
	if err != nil {
		writeJavaExecutorProbeError(w, err, "诊断凭据未通过核验，请核对 ServiceAccount 与 RoleBinding。")
		return false
	}
	entry.Subject, entry.Mode = subject, mode
	if !save {
		return true
	}
	aead, err := o.storedClusterCipher(ctx, true)
	if err != nil {
		writeJavaExecutorError(w, http.StatusServiceUnavailable, "EXECUTOR_CREDENTIAL_SAVE_FAILED", "无法保存加密凭据")
		return false
	}
	entry.credential = base64.StdEncoding.EncodeToString(aead.Seal(nil, nil, []byte(token), associated))
	entry.fingerprint, entry.VerifiedAt = fingerprint, time.Now().Unix()
	return true
}

func (o *onboarding) javaExecutorToken(ctx context.Context, cluster, namespace string, entry javaExecutorConfig) (string, error) {
	aead, err := o.storedClusterCipher(ctx, false)
	if err != nil {
		return "", err
	}
	encrypted, err := base64.StdEncoding.DecodeString(entry.credential)
	if err != nil {
		return "", err
	}
	raw, err := aead.Open(nil, nil, encrypted, javaExecutorCredentialContext(cluster, namespace, entry.fingerprint))
	return string(raw), err
}

func writeJavaExecutorProbeError(w http.ResponseWriter, err error, message string) {
	code := "EXECUTOR_PROBE_FAILED"
	var denied *kubernetes.JavaExecutorPermissionError
	var review *kubernetes.JavaExecutorReviewError
	var apiErr *kubernetes.APIError
	switch {
	case errors.As(err, &denied):
		code = "EXECUTOR_RBAC_DENIED"
		message = denied.Error() + "。 " + message
	case errors.As(err, &review) && errors.As(err, &apiErr):
		code = "EXECUTOR_REVIEW_REJECTED"
		message = fmt.Sprintf("Kubernetes %s 接口返回 HTTP %d。%s", review.Kind, apiErr.StatusCode, message)
	case errors.Is(err, context.DeadlineExceeded):
		code = "EXECUTOR_PROBE_TIMEOUT"
		message = "Kubernetes 核验请求超时。请检查直连网络后重试。"
	}
	writeJavaExecutorError(w, http.StatusConflict, code, message)
}

func writeJavaExecutorError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	adminhttp.WriteJSON(w, map[string]string{"code": code, "message": message})
}

func (o *onboarding) javaExecutorHistory(ctx context.Context, cluster, namespace string) ([]javaExecutorChange, error) {
	rows, err := o.store.QueryContext(ctx, `SELECT revision,action,actor,changed_at FROM java_executor_history
		WHERE cluster=? AND namespace=? ORDER BY revision DESC LIMIT 30`, cluster, namespace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []javaExecutorChange{}
	for rows.Next() {
		var change javaExecutorChange
		if err := rows.Scan(&change.Revision, &change.Action, &change.Actor, &change.At); err != nil {
			return nil, err
		}
		history = append(history, change)
	}
	return history, rows.Err()
}
