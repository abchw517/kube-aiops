package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

const mcpPath = "/api/v1/mcp"
const mcpProtocol = "2025-06-18"

type mcpGrant struct {
	Actor       string    `json:"actor,omitempty"`
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Environment string    `json:"environmentId"`
	Business    string    `json:"businessId"`
	Tools       []string  `json:"tools"`
	Expires     time.Time `json:"expiresAt"`
	Digest      string    `json:"digest,omitempty"`
}

type mcpPublication struct {
	Enabled bool       `json:"enabled"`
	Tools   []string   `json:"tools"`
	Grants  []mcpGrant `json:"grants"`
}

type exposedTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

var mcpCatalogue = []exposedTool{
	{"investigate_alert", "创建或复用告警调查，消耗取证与模型资源，需要绑定运维账号。"},
	{"list_incidents", "查询授权范围内的最近故障事件摘要，最多 20 条。"},
	{"search_alerts_v2", "按授权业务读取活动 Webhook 和 Alertmanager 告警摘要，最多 20 条。"},
	{"list_alerts", "查询近 90 天的已接收 Webhook 告警摘要，最多 20 条。"},
	{"get_investigation", "按调查 ID 查询事件、任务状态和候选支持度，不返回证据原文。"},
	{"get_incident_summary", "按故障 ID 查询授权范围内的故障摘要。"},
}

var mcpCalls = make(chan struct{}, 8)

type mcpPortal struct {
	canDelegate func(context.Context, string) bool
	start       func(context.Context, mcpGrant, incident.ExternalAlert) (any, error)
	store       *identitystore.Store
	read        func(context.Context, string, string, string, string) (any, error)
	origin      string
	audit       func(context.Context, string, string, string, string)
}

func (m mcpPortal) scopeActive(ctx context.Context, environment, business string) bool {
	if m.store == nil || !mcpName.MatchString(environment) || !mcpName.MatchString(business) {
		return false
	}
	var active bool
	err := m.store.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM resource_catalog WHERE kind='environments' AND id=?)
		AND EXISTS(SELECT 1 FROM resource_catalog WHERE kind='business-lines' AND id=?)`, environment, business).Scan(&active)
	return err == nil && active
}

func mcpState(ctx context.Context) (holmes.Entry[mcpPublication], error) {
	store := holmes.WorkspaceFrom(ctx)
	if store == nil {
		return holmes.Entry[mcpPublication]{}, holmes.ErrUnavailable
	}
	return holmes.GetEntry[mcpPublication](ctx, store, "mcp-server", "publication")
}

func (m mcpPortal) admin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	entry, err := mcpState(ctx)
	if err != nil {
		writeAIError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		grants := append([]mcpGrant{}, entry.Data.Grants...)
		for i := range grants {
			grants[i].Digest = ""
		}
		adminhttp.WriteJSON(w, map[string]any{"endpoint": mcpPath, "version": entry.Version, "enabled": entry.Data.Enabled,
			"tools": append([]string{}, entry.Data.Tools...), "catalogue": mcpCatalogue, "grants": grants})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(405)
		return
	}
	var input struct {
		Actor       string   `json:"actor"`
		Action      string   `json:"action"`
		Version     int      `json:"version"`
		Enabled     bool     `json:"enabled"`
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Environment string   `json:"environmentId"`
		Business    string   `json:"businessId"`
		Tools       []string `json:"tools"`
		Days        int      `json:"days"`
	}
	if !adminhttp.Decode(w, r, &input) {
		http.Error(w, "MCP 请求格式无效", 400)
		return
	}
	if entry.Version != input.Version {
		writeAIError(w, holmes.ErrConflict)
		return
	}
	var token string
	switch input.Action {
	case "toggle":
		entry.Data.Enabled = input.Enabled
	case "publish":
		if !validMCPTools(input.Tools, nil) {
			http.Error(w, "工具清单无效", 400)
			return
		}
		entry.Data.Tools = input.Tools
	case "issue":
		input.Actor = strings.TrimSpace(input.Actor)
		if slices.Contains(input.Tools, "investigate_alert") {
			if m.canDelegate == nil || !m.canDelegate(ctx, input.Actor) {
				http.Error(w, "请绑定有效的非管理员运维账号 ID", 400)
				return
			}
		} else {
			input.Actor = ""
		}
		name := strings.TrimSpace(input.Name)
		if name == "" || len(name) > 100 || input.Days < 1 || input.Days > 90 || !m.scopeActive(ctx, input.Environment, input.Business) ||
			len(input.Tools) == 0 || !validMCPTools(input.Tools, append([]string{}, entry.Data.Tools...)) {
			http.Error(w, "请输入有效名称、环境、业务、有效期和已发布的工具", 400)
			return
		}
		entry.Data.Grants = slices.DeleteFunc(entry.Data.Grants, func(g mcpGrant) bool { return !time.Now().Before(g.Expires) })
		if len(entry.Data.Grants) >= 128 {
			http.Error(w, "令牌数量已达上限，请先撤销不使用的令牌", 409)
			return
		}
		token = "mcp_" + rand.Text() + rand.Text()
		entry.Data.Grants = append(entry.Data.Grants, mcpGrant{
			Actor: input.Actor, ID: rand.Text(), Name: name, Environment: input.Environment, Business: input.Business, Tools: input.Tools,
			Expires: time.Now().UTC().Add(time.Duration(input.Days) * 24 * time.Hour), Digest: mcpDigest(token),
		})
	case "revoke":
		index := slices.IndexFunc(entry.Data.Grants, func(g mcpGrant) bool { return g.ID == input.ID })
		if index < 0 {
			http.NotFound(w, r)
			return
		}
		entry.Data.Grants = slices.Delete(entry.Data.Grants, index, index+1)
	default:
		http.Error(w, "MCP 操作无效", 400)
		return
	}
	if err := holmes.SaveEntry(ctx, holmes.WorkspaceFrom(ctx), "mcp-server", entry); err != nil {
		writeAIError(w, err)
		return
	}
	if token != "" {
		adminhttp.WriteJSON(w, map[string]string{"token": token})
		return
	}
	adminhttp.WriteJSON(w, map[string]bool{"saved": true})
}

func validMCPTools(names, allowed []string) bool {
	if len(names) > len(mcpCatalogue) {
		return false
	}
	for i, name := range names {
		if slices.Contains(names[:i], name) || !slices.ContainsFunc(mcpCatalogue, func(t exposedTool) bool { return name == t.Name }) ||
			(allowed != nil && !slices.Contains(allowed, name)) {
			return false
		}
	}
	return true
}

func mcpDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func mcpFailure(w http.ResponseWriter, id json.RawMessage, code int, message string) {
	adminhttp.WriteJSON(w, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func (m mcpPortal) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origins := r.Header.Values("Origin")
	if len(origins) > 0 && (len(origins) != 1 || origins[0] != m.origin || m.origin == "") {
		http.Error(w, "Origin not allowed", 403)
		return
	}
	ctx := r.Context()
	entry, err := mcpState(ctx)
	if err != nil || !entry.Data.Enabled || m.read == nil {
		http.Error(w, "MCP server unavailable", 503)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var grant mcpGrant
	if ok && len(token) == 56 && strings.HasPrefix(token, "mcp_") {
		digest := mcpDigest(token)
		for _, candidate := range entry.Data.Grants {
			if subtle.ConstantTimeCompare([]byte(digest), []byte(candidate.Digest)) == 1 {
				grant = candidate
			}
		}
	}
	if grant.ID == "" || !time.Now().Before(grant.Expires) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Bearer token required", 401)
		return
	}
	if !m.scopeActive(ctx, grant.Environment, grant.Business) {
		http.Error(w, "Scope unavailable", 403)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	protocol := r.Header.Get("MCP-Protocol-Version")
	if protocol != "" && protocol != "2025-03-26" && protocol != mcpProtocol {
		http.Error(w, "Unsupported MCP-Protocol-Version", 400)
		return
	}
	content, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if content != "application/json" {
		http.Error(w, "Expected application/json", 415)
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.JSONRPC != "2.0" || req.Method == "" {
		w.WriteHeader(400)
		mcpFailure(w, nil, -32600, "Invalid request")
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var id any
	_ = json.Unmarshal(req.ID, &id)
	switch id.(type) {
	case string, float64:
	default:
		mcpFailure(w, nil, -32600, "Invalid request ID")
		return
	}
	reply := func(result any) {
		adminhttp.WriteJSON(w, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	allowed := func(name string) bool {
		if name == "investigate_alert" && (grant.Actor == "" || m.start == nil || m.canDelegate == nil || !m.canDelegate(ctx, grant.Actor)) {
			return false
		}
		return slices.Contains(entry.Data.Tools, name) && slices.Contains(grant.Tools, name)
	}
	switch req.Method {
	case "initialize":
		var params struct {
			Protocol string `json:"protocolVersion"`
		}
		if json.Unmarshal(req.Params, &params) != nil || params.Protocol == "" {
			mcpFailure(w, req.ID, -32602, "Invalid initialization")
			return
		}
		version := mcpProtocol
		if params.Protocol == "2025-03-26" {
			version = params.Protocol
		}
		reply(map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]bool{"listChanged": false}},
			"serverInfo": map[string]string{"name": "kube-aiops", "version": "1"}})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		tools := []map[string]any{}
		for _, tool := range mcpCatalogue {
			if !allowed(tool.Name) {
				continue
			}
			fields := map[string]any{}
			schema := map[string]any{"type": "object", "additionalProperties": false, "properties": fields}
			if tool.Name == "get_incident_summary" || tool.Name == "get_investigation" {
				fields["id"] = map[string]string{"type": "string"}
				schema["required"] = []string{"id"}
			}
			if tool.Name == "investigate_alert" {
				names := []string{"source", "sourceId", "id", "occurrence", "requestId"}
				for _, k := range names {
					fields[k] = map[string]string{"type": "string"}
				}
				schema["required"] = names
			}
			tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "inputSchema": schema, "annotations": map[string]bool{"readOnlyHint": tool.Name != "investigate_alert"}})
		}
		reply(map[string]any{"tools": tools})
	case "tools/call":
		var params struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &params) != nil || !allowed(params.Name) {
			mcpFailure(w, req.ID, -32602, "Tool unavailable")
			return
		}
		var record string
		var ref incident.ExternalAlert
		if params.Name == "investigate_alert" {
			raw, _ := json.Marshal(params.Arguments)
			if len(params.Arguments) != 5 || json.Unmarshal(raw, &ref) != nil || ref.RequestID == "" || ref.ID == "" || ref.SourceID == "" || ref.Occurrence == "" || (ref.Source != "webhook" && ref.Source != "alertmanager") {
				mcpFailure(w, req.ID, -32602, "Invalid alert reference")
				return
			}
		} else if params.Name == "get_incident_summary" || params.Name == "get_investigation" {
			if len(params.Arguments) != 1 || json.Unmarshal(params.Arguments["id"], &record) != nil || !mcpName.MatchString(record) {
				mcpFailure(w, req.ID, -32602, "Invalid incident ID")
				return
			}
		} else if len(params.Arguments) != 0 {
			mcpFailure(w, req.ID, -32602, "Unexpected arguments")
			return
		}
		select {
		case mcpCalls <- struct{}{}:
			defer func() { <-mcpCalls }()
		default:
			mcpFailure(w, req.ID, -32000, "Service busy")
			return
		}
		limited, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var result any
		action := "调用 MCP 只读工具"
		if params.Name == "investigate_alert" {
			action = "发起 MCP 告警调查"
			result, err = m.start(limited, grant, ref)
		} else {
			result, err = m.read(limited, params.Name, grant.Environment, grant.Business, record)
		}
		if m.audit != nil {
			m.audit(context.WithoutCancel(ctx), "mcp:"+grant.ID, action, "中", params.Name)
		}
		if err != nil {
			message := "无法读取数据"
			if errors.Is(err, incident.ErrNotFound) {
				message = "在授权范围内未找到该故障"
			}
			reply(map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": message}}})
			return
		}
		data, err := json.Marshal(result)
		if err != nil {
			mcpFailure(w, req.ID, -32603, "Internal error")
			return
		}
		reply(map[string]any{"content": []map[string]string{{"type": "text", "text": string(data)}}})
	default:
		mcpFailure(w, req.ID, -32601, "Method not found")
	}
}
