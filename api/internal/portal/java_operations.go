package portal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type javaOperation struct {
	ID        int64  `json:"id"`
	At        int64  `json:"at"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	PodUID    string `json:"podUid"`
	Container string `json:"container"`
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	Result    string `json:"result"`
}

func (a javaSessionRoutes) recordOperation(ctx context.Context, s javaruntime.Session, action, command string, pid int, result string) (int64, error) {
	bindings, err := json.Marshal(s.BusinessScope)
	if err != nil {
		return 0, err
	}
	if pid == 0 && s.SelectedJVM != nil {
		pid = s.SelectedJVM.PID
	}
	row, err := a.store.ExecContext(ctx, `INSERT INTO java_runtime_operations(at,actor,action,cluster,namespace,businesses,pod,pod_uid,container,pid,session_id,command,result)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, time.Now().UnixMilli(), s.CreatedBy, action, s.Target.Cluster, s.Target.Namespace, string(bindings),
		s.Target.Pod, s.Target.PodUID, s.Target.Container, pid, s.ID, command, result)
	if err != nil {
		return 0, err
	}
	return row.LastInsertId()
}

func (a javaSessionRoutes) startOperation(w http.ResponseWriter, r *http.Request, s javaruntime.Session, action, command string, pid int) (int64, bool) {
	id, err := a.recordOperation(r.Context(), s, action, command, pid, "处理中")
	if err != nil {
		respondJavaSessionError(w, err)
	}
	return id, err == nil
}

func (a javaSessionRoutes) finishOperation(ctx context.Context, id int64, session, result string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, err := a.store.ExecContext(ctx, `UPDATE java_runtime_operations SET result=?, session_id=? WHERE id=? AND result='处理中'`, result, session, id); err != nil {
		slog.Error("could not finalize Java diagnostic audit", "record", id, "error", err)
	}
}

func (a javaSessionRoutes) recordDenied(r *http.Request, s javaruntime.Session, action, command string, pid int, cause error) {
	if !errors.Is(cause, javaruntime.ErrSessionForbidden) || s.CreatedBy == "" {
		return
	}
	// Denials without a verified binding are visible only to administrators.
	s.BusinessScope = nil
	if _, err := a.recordOperation(r.Context(), s, action, command, pid, "拒绝"); err != nil {
		slog.Error("could not record denied Java diagnostic operation", "error", err)
	}
}

func (a javaSessionRoutes) operations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ctx := r.Context()
	query := r.URL.Query()
	cluster, namespace := query.Get("cluster"), query.Get("namespace")
	full := permissions.IsAdministrator(p) && cluster == "" && namespace == ""
	if !full && (!javaImageCluster.MatchString(cluster) || !javaRuleNamespace.MatchString(namespace)) {
		writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
		return
	}
	var before int64
	if raw := query.Get("before"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 {
			writeJavaSessionError(w, 400, "INVALID_LIMIT")
			return
		}
		before = value
	}
	search := strings.TrimSpace(query.Get("q"))
	action, result := query.Get("action"), query.Get("result")
	if len(search) > 240 || len(action) > 48 || len(result) > 24 {
		writeJavaSessionError(w, 400, "INVALID_AUDIT_FILTER")
		return
	}
	var bindings []string
	if !permissions.IsAdministrator(p) {
		var err error
		bindings, err = a.businesses(ctx, p, javaruntime.Target{Cluster: cluster, Namespace: namespace}, catalog.JavaOperationRead)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
	}
	args := []any{}
	sql := `SELECT id,at,actor,action,cluster,namespace,pod,pod_uid,container,pid,session_id,command,result FROM java_runtime_operations WHERE 1=1`
	if !full {
		sql += " AND cluster=? AND namespace=?"
		args = append(args, cluster, namespace)
	}
	if len(bindings) > 0 {
		data, err := json.Marshal(bindings)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		sql += " AND EXISTS (SELECT 1 FROM json_each(java_runtime_operations.businesses) WHERE value IN (SELECT value FROM json_each(?)))"
		args = append(args, string(data))
	}
	if before > 0 {
		sql += " AND id<?"
		args = append(args, before)
	}
	if action != "" {
		sql += " AND action=?"
		args = append(args, action)
	}
	if result != "" {
		sql += " AND result=?"
		args = append(args, result)
	}
	if search != "" {
		sql += " AND instr(lower(actor || ' ' || pod || ' ' || command || ' ' || session_id), lower(?))>0"
		args = append(args, search)
	}
	rows, err := a.store.QueryContext(ctx, sql+" ORDER BY id DESC LIMIT 51", args...)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	defer rows.Close()
	items := []javaOperation{}
	for rows.Next() {
		var item javaOperation
		if err := rows.Scan(&item.ID, &item.At, &item.Actor, &item.Action, &item.Cluster, &item.Namespace,
			&item.Pod, &item.PodUID, &item.Container, &item.PID, &item.SessionID, &item.Command, &item.Result); err != nil {
			respondJavaSessionError(w, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	var next int64
	if len(items) > 50 {
		items = items[:50]
		next = items[len(items)-1].ID
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items, "next": next})
}
