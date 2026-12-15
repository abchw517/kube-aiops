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

type javaOperationPaging struct {
	page, limit int
	numbered    bool
}

func readJavaOperationPaging(r *http.Request) (javaOperationPaging, error) {
	q := r.URL.Query()
	paging := javaOperationPaging{page: 1, limit: 50, numbered: q.Has("page") || q.Has("limit")}
	if !paging.numbered {
		return paging, nil
	}
	paging.limit = 10
	if q.Has("before") {
		return paging, errors.New("mixed pagination modes")
	}
	for _, field := range []struct {
		name  string
		value *int
		max   int
	}{{"page", &paging.page, 1_000_000}, {"limit", &paging.limit, 100}} {
		if !q.Has(field.name) {
			continue
		}
		value, err := strconv.Atoi(q.Get(field.name))
		if err != nil || value < 1 || value > field.max {
			return paging, errors.New("invalid pagination")
		}
		*field.value = value
	}
	return paging, nil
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
	paging, err := readJavaOperationPaging(r)
	if err != nil {
		writeJavaSessionError(w, 400, "INVALID_LIMIT")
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
	where := ` FROM java_runtime_operations WHERE 1=1`
	if !full {
		where += " AND cluster=? AND namespace=?"
		args = append(args, cluster, namespace)
	}
	if len(bindings) > 0 {
		data, err := json.Marshal(bindings)
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		where += " AND EXISTS (SELECT 1 FROM json_each(java_runtime_operations.businesses) WHERE value IN (SELECT value FROM json_each(?)))"
		args = append(args, string(data))
	}
	if before > 0 {
		where += " AND id<?"
		args = append(args, before)
	}
	if action != "" {
		where += " AND action=?"
		args = append(args, action)
	}
	if result != "" {
		where += " AND result=?"
		args = append(args, result)
	}
	if search != "" {
		where += " AND instr(lower(actor || ' ' || pod || ' ' || command || ' ' || session_id), lower(?))>0"
		args = append(args, search)
	}
	// Count and rows use one read snapshot and exactly the same authorized predicate.
	tx, err := a.store.BeginTx(ctx, nil)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	defer tx.Rollback()
	var total int
	if paging.numbered {
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*)"+where, args...).Scan(&total); err != nil {
			respondJavaSessionError(w, err)
			return
		}
		pages := max(1, (total+paging.limit-1)/paging.limit)
		paging.page = min(paging.page, pages)
	}
	args = append(args, paging.limit+1, (paging.page-1)*paging.limit)
	rows, err := tx.QueryContext(ctx, "SELECT id,at,actor,action,cluster,namespace,pod,pod_uid,container,pid,session_id,command,result"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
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
	if len(items) > paging.limit {
		items = items[:paging.limit]
		next = items[len(items)-1].ID
	}
	response := map[string]any{"items": items, "next": next}
	if paging.numbered {
		response["total"], response["page"], response["limit"] = total, paging.page, paging.limit
	}
	adminhttp.WriteJSON(w, response)
}
