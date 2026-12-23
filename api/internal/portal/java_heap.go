package portal

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

func (a javaSessionRoutes) heapPath(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ctx := r.Context()
	target := javaruntime.Target{Cluster: r.URL.Query().Get("cluster"), Namespace: r.URL.Query().Get("namespace")}
	if !javaImageCluster.MatchString(target.Cluster) || !javaRuleNamespace.MatchString(target.Namespace) {
		writeJavaSessionError(w, 400, "INVALID_RUNTIME_POLICY_SCOPE")
		return
	}
	if err := a.authorize(ctx, p, target, catalog.JavaRuntimeRead); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	lines, editErr := a.businesses(ctx, p, target, catalog.JavaHeapPathManage)
	edit := editErr == nil
	if r.Method == http.MethodPost {
		if !edit {
			respondJavaSessionError(w, editErr)
			return
		}
		var req struct {
			Path     string `json:"path"`
			Revision *int64 `json:"revision"`
		}
		if !decodeJavaSession(w, r, &req) {
			return
		}
		if !javaruntime.ValidHeapPath(req.Path) || req.Revision == nil || *req.Revision < 0 {
			writeJavaSessionError(w, 400, "INVALID_HEAP_PATH")
			return
		}
		scope := javaruntime.Session{CreatedBy: p.Subject, Target: target, BusinessScope: lines}
		entry, ok := a.startOperation(w, r, scope, "修改默认快照路径", req.Path, 0)
		if !ok {
			return
		}
		if err := a.store.SaveJavaHeapPath(ctx, target.Cluster, target.Namespace, req.Path, *req.Revision); err != nil {
			a.finishOperation(ctx, entry, "", "失败")
			respondJavaSessionError(w, err)
			return
		}
		a.finishOperation(ctx, entry, "", "成功")
	}
	current, err := a.store.JavaHeapPath(ctx, target.Cluster, target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	current.CanEdit = edit
	adminhttp.WriteJSON(w, current)
}

func (a javaSessionRoutes) heapSnapshots(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := a.store.ReconcileJavaHeaps(ctx, s.ID); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	items, err := a.store.JavaHeaps(ctx, s.ID)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	defaults, err := a.store.JavaHeapPath(ctx, s.Target.Cluster, s.Target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	policy, err := a.store.JavaConsolePolicy(ctx, s.Target.Cluster, s.Target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	active := s.Authenticated && s.State == javaruntime.StateActive && s.ExpiresAt.After(time.Now()) &&
		a.orchestrator != nil && a.orchestrator.HasSessionWorker(s.ID)
	adminhttp.WriteJSON(w, map[string]any{
		"items": items, "defaultPath": defaults.Path,
		"canCreate":            active && a.canUseSession(ctx, p, s, catalog.JavaHeapCreate),
		"canDownload":          active && a.canUseSession(ctx, p, s, catalog.JavaHeapDownload),
		"consolePolicy":        policy,
		"canEditConsolePolicy": a.canUseSession(ctx, p, s, catalog.JavaConsolePolicyManage),
		"canConsole":           active && a.canUseSession(ctx, p, s, catalog.JavaConsoleExecute),
	})
}

func (a javaSessionRoutes) startHeap(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req struct {
		Path      string `json:"path"`
		Live      *bool  `json:"live"`
		Confirmed bool   `json:"confirmed"`
	}
	if !decodeJavaSession(w, r, &req) {
		return
	}
	if !javaruntime.ValidHeapPath(req.Path) || req.Live == nil || !req.Confirmed {
		writeJavaSessionError(w, 400, "INVALID_HEAP_REQUEST")
		return
	}
	s, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	ctx := r.Context()
	lines, err := a.sessionBusinesses(ctx, p, s, catalog.JavaHeapCreate)
	if err != nil {
		a.recordDenied(r, s, "创建堆快照", req.Path, 0, err)
		respondJavaSessionError(w, err)
		return
	}
	if !s.Authenticated || s.State != javaruntime.StateActive || !a.orchestrator.HasSessionWorker(s.ID) {
		writeJavaSessionError(w, 409, "SESSION_STATE_CONFLICT")
		return
	}
	s.BusinessScope = lines
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	file := javaruntime.HeapSnapshot{ID: hex.EncodeToString(bytes[:]), Path: req.Path, Live: *req.Live, State: "collecting", CreatedAt: time.Now().UTC()}
	audit, ok := a.startOperation(w, r, s, "创建堆快照", req.Path, 0)
	if !ok {
		return
	}
	err = a.store.ReconcileJavaHeaps(ctx, s.ID)
	if err == nil {
		err = a.store.StartJavaHeap(ctx, s.ID, file)
	}
	if err != nil {
		a.finishOperation(ctx, audit, s.ID, "失败")
		respondJavaSessionError(w, err)
		return
	}
	go func() {
		background, cancel := context.WithTimeout(context.WithoutCancel(ctx), 155*time.Second)
		defer cancel()
		_, err := a.sessionBusinesses(background, p, s, catalog.JavaHeapCreate)
		var size int64
		var token string
		if err == nil {
			size, token, err = a.orchestrator.CaptureHeap(background, s.ID, p.Subject, file)
		}
		state, code, result := "ready", "", "成功"
		if err != nil {
			state, code, result = "failed", heapErrorCode(err), "失败"
		}
		finish, release := context.WithTimeout(context.WithoutCancel(background), 5*time.Second)
		defer release()
		if err := a.store.FinishJavaHeap(finish, file.ID, state, size, token, code); err != nil {
			slog.Error("could not finalize JVM heap snapshot", "snapshot", file.ID, "error", err)
			result = "失败"
		}
		a.finishOperation(finish, audit, s.ID, result)
	}()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	adminhttp.WriteJSON(w, file)
}

func heapErrorCode(err error) string {
	switch {
	case errors.Is(err, javaruntime.ErrHeapRunnerMissing):
		return "HEAP_RUNNER_MISSING"
	case errors.Is(err, javaruntime.ErrHeapPathUnavailable):
		return "HEAP_PATH_UNAVAILABLE"
	case errors.Is(err, javaruntime.ErrSessionBusy):
		return "SESSION_BUSY"
	default:
		return "HEAP_FILE_UNAVAILABLE"
	}
}

type heapDownload struct {
	w       http.ResponseWriter
	file    javaruntime.HeapSnapshot
	written int64
}

func (d *heapDownload) Write(data []byte) (int, error) {
	if int64(len(data)) > d.file.Size-d.written {
		return 0, io.ErrShortWrite
	}
	if d.written == 0 {
		h := d.w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(d.file.Path)}))
		h.Set("Content-Length", strconv.FormatInt(d.file.Size, 10))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Accel-Buffering", "no")
	}
	n, err := d.w.Write(data)
	d.written += int64(n)
	return n, err
}

func (a javaSessionRoutes) downloadHeap(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !javaSessionID.MatchString(r.PathValue("snapshot")) {
		writeJavaSessionError(w, 404, "HEAP_FILE_UNAVAILABLE")
		return
	}
	s, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	ctx := r.Context()
	lines, err := a.sessionBusinesses(ctx, p, s, catalog.JavaHeapDownload)
	if err != nil {
		a.recordDenied(r, s, "下载堆快照", "", 0, err)
		respondJavaSessionError(w, err)
		return
	}
	file, err := a.store.JavaHeap(ctx, s.ID, r.PathValue("snapshot"))
	if errors.Is(err, sql.ErrNoRows) {
		writeJavaSessionError(w, 404, "HEAP_FILE_UNAVAILABLE")
		return
	}
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	s.BusinessScope = lines
	entry, ok := a.startOperation(w, r, s, "下载堆快照", file.Path, 0)
	if !ok {
		return
	}
	result := "失败"
	defer func() {
		finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		a.finishOperation(finish, entry, s.ID, result)
	}()
	if file.State != "ready" {
		writeJavaSessionError(w, 409, "HEAP_FILE_UNAVAILABLE")
		return
	}
	out := &heapDownload{w: w, file: file}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	err = a.orchestrator.ReadHeap(ctx, s.ID, p.Subject, file, out)
	if err != nil || out.written != file.Size {
		if out.written > 0 {
			panic(http.ErrAbortHandler)
		}
		writeJavaSessionError(w, 409, heapErrorCode(err))
		return
	}
	result = "成功"
}

func (a javaSessionRoutes) console(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req struct {
		Command string `json:"command"`
	}
	if !decodeJavaSession(w, r, &req) {
		return
	}
	command, validation := javaruntime.ConsoleCommand(req.Command)
	if validation != nil {
		command = "未放行命令"
	}
	if _, ok := a.load(w, r, p, catalog.JavaSessionRead); !ok {
		return
	}
	var output, decision string
	// Command arguments may contain credentials or sensitive expressions.
	auditName, _, _ := strings.Cut(command, " ")
	if a.withOperation(w, r, p, catalog.JavaConsoleExecute, "执行控制窗口命令", auditName, 0, func(s javaruntime.Session) (string, error) {
		if validation != nil {
			return "拒绝", validation
		}
		var err error
		output, decision, err = a.orchestrator.RunConsole(r.Context(), s.ID, p.Subject, command)
		if errors.Is(err, javaruntime.ErrConsoleDenied) {
			return "拒绝", err
		}
		if err != nil {
			return "失败", err
		}
		return "成功", nil
	}) {
		adminhttp.WriteJSON(w, map[string]string{"output": output, "decision": decision})
	}
}

func (a javaSessionRoutes) consoleVersions(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, ok := a.load(w, r, p, catalog.JavaSessionRead)
	if !ok {
		return
	}
	query := r.URL.Query()
	var before int64
	var err error
	if query.Has("before") {
		before, err = strconv.ParseInt(query.Get("before"), 10, 64)
	}
	search := strings.TrimSpace(query.Get("search"))
	if err != nil || before < 0 || utf8.RuneCountInString(search) > 160 {
		respondJavaSessionError(w, javaruntime.ErrConsolePolicy)
		return
	}
	items, err := a.store.ConsoleVersions(r.Context(), s.Target.Cluster, s.Target.Namespace, search, before)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	result := map[string]any{"items": items}
	if len(items) > 20 {
		result["items"] = items[:20]
		result["before"] = items[19].Revision
	}
	adminhttp.WriteJSON(w, result)
}

func (a javaSessionRoutes) saveConsolePolicy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var req struct {
		Blacklist      []string `json:"blacklist"`
		Whitelist      []string `json:"whitelist"`
		Revision       *int64   `json:"revision"`
		Reason         string   `json:"reason"`
		SourceRevision *int64   `json:"sourceRevision"`
	}
	if !decodeJavaSession(w, r, &req) {
		return
	}
	if _, ok := a.load(w, r, p, catalog.JavaSessionRead); !ok {
		return
	}
	if req.Revision == nil || *req.Revision < 0 || (req.SourceRevision != nil && (req.Blacklist != nil || req.Whitelist != nil)) {
		respondJavaSessionError(w, javaruntime.ErrConsolePolicy)
		return
	}
	next := javaruntime.ConsolePolicy{Blacklist: req.Blacklist, Whitelist: req.Whitelist, Revision: *req.Revision}
	var saved javaruntime.ConsolePolicy
	summary := fmt.Sprintf("v%d → v%d", next.Revision, next.Revision+1)
	if req.SourceRevision != nil {
		summary += fmt.Sprintf(" 回滚至 v%d", *req.SourceRevision)
	} else {
		normalized, err := next.Normalize()
		if err != nil {
			respondJavaSessionError(w, err)
			return
		}
		next = normalized
		summary += fmt.Sprintf(" 黑名单 %v 白名单 %v", next.Blacklist, next.Whitelist)
	}
	if a.withOperation(w, r, p, catalog.JavaConsolePolicyManage, "修改控制窗口命令策略", summary, 0, func(s javaruntime.Session) (string, error) {
		var err error
		saved, err = a.store.SaveJavaConsolePolicy(r.Context(), s.Target.Cluster, s.Target.Namespace, identitystore.ConsoleVersion{
			ConsolePolicy: next, Actor: p.Subject, Reason: req.Reason, SourceRevision: req.SourceRevision,
		})
		if err != nil {
			return "失败", err
		}
		return "成功", nil
	}) {
		adminhttp.WriteJSON(w, saved)
	}
}
