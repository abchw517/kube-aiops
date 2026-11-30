package portal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

type mcpTarget struct {
	ID          string   `json:"id"`
	URL         string   `json:"url"`
	Runtime     string   `json:"runtime"`
	Environment string   `json:"environmentId"`
	Business    string   `json:"businessId"`
	TokenEnv    string   `json:"tokenEnv,omitempty"`
	Allowed     []string `json:"allowedTools"`
}

type aiConnector struct {
	Name        string   `json:"name"`
	Provider    string   `json:"provider"`
	Target      string   `json:"target,omitempty"`
	Endpoint    string   `json:"endpoint,omitempty"`
	Environment string   `json:"environmentId"`
	Business    string   `json:"businessId"`
	Credential  string   `json:"credentialRef,omitempty"`
	Tools       []string `json:"tools,omitempty"`
	Runtime     string   `json:"runtime,omitempty"`
}

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)
var mcpTokenEnv = regexp.MustCompile(`^HOLMES_MCP_TOKEN_[A-Z0-9_]{1,64}$`)

func mcpTargets() ([]mcpTarget, error) {
	items := []mcpTarget{}
	raw := os.Getenv("HOLMES_MCP_TARGETS")
	if raw == "" {
		return items, nil
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	if len(items) > 128 {
		return nil, errors.New("invalid MCP targets")
	}
	seen := map[string]bool{}
	for _, t := range items {
		u, err := url.Parse(t.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !mcpName.MatchString(t.ID) ||
			!mcpName.MatchString(t.Runtime) || !mcpName.MatchString(t.Environment) || !mcpName.MatchString(t.Business) || seen[t.ID] ||
			(t.TokenEnv != "" && !mcpTokenEnv.MatchString(t.TokenEnv)) || len(t.Allowed) == 0 || len(t.Allowed) > 64 {
			return nil, errors.New("invalid MCP target")
		}
		for _, name := range t.Allowed {
			if !mcpName.MatchString(name) {
				return nil, errors.New("invalid MCP tool name")
			}
		}
		seen[t.ID] = true
	}
	return items, nil
}

type mcpReply struct {
	ID     int             `json:"id"`
	Error  json.RawMessage `json:"error"`
	Result struct {
		Protocol string `json:"protocolVersion"`
		Next     string `json:"nextCursor"`
		Tools    []struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnly bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	} `json:"result"`
}

func mcpExchange(ctx context.Context, client *http.Client, target mcpTarget, session, version string, request map[string]any, wanted int) (mcpReply, string, error) {
	var out mcpReply
	raw, _ := json.Marshal(request)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.URL, bytes.NewReader(raw))
	if err != nil {
		return out, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	if version != "" {
		req.Header.Set("MCP-Protocol-Version", version)
	}
	if target.TokenEnv != "" {
		token, exists := os.LookupEnv(target.TokenEnv)
		if !exists || token == "" {
			return out, "", errors.New("credentials unavailable")
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return out, "", err
	}
	defer resp.Body.Close()
	if wanted == 0 {
		if resp.StatusCode != http.StatusAccepted {
			return out, "", errors.New("MCP notification rejected")
		}
		return out, "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return out, "", errors.New("MCP request rejected")
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	limited := io.LimitReader(resp.Body, 512<<10)
	switch media {
	case "application/json":
		err = json.NewDecoder(limited).Decode(&out)
	case "text/event-stream":
		scanner := bufio.NewScanner(limited)
		scanner.Buffer(make([]byte, 4096), 256<<10)
		var data []string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
			if line != "" || len(data) == 0 {
				continue
			}
			if json.Unmarshal([]byte(strings.Join(data, "\n")), &out) == nil && out.ID == wanted {
				break
			}
			data = nil
		}
		err = scanner.Err()
	default:
		err = errors.New("invalid MCP response media")
	}
	if err != nil || out.ID != wanted || (len(out.Error) > 0 && string(out.Error) != "null") {
		return mcpReply{}, "", errors.New("invalid MCP response")
	}
	return out, resp.Header.Get("Mcp-Session-Id"), nil
}

var discoverySlots = make(chan struct{}, 4)

func discoverMCP(ctx context.Context, target mcpTarget) ([]string, error) {
	select {
	case discoverySlots <- struct{}{}:
		defer func() { <-discoverySlots }()
	default:
		return nil, errors.New("too many MCP discovery requests")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	init, session, err := mcpExchange(ctx, client, target, "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "kube-aiops", "version": "1"},
	}}, 1)
	version := init.Result.Protocol
	if err != nil || !slices.Contains([]string{"2025-03-26", "2025-06-18", "2025-11-25"}, version) {
		return nil, errors.New("MCP handshake failed")
	}
	if _, _, err = mcpExchange(ctx, client, target, session, version, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}, 0); err != nil {
		return nil, err
	}
	allowed := []string{}
	cursor := ""
	for i := 0; i < 8; i++ {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		reply, _, err := mcpExchange(ctx, client, target, session, version, map[string]any{"jsonrpc": "2.0", "id": i + 2, "method": "tools/list", "params": params}, i+2)
		if err != nil {
			return nil, err
		}
		for _, tool := range reply.Result.Tools {
			// The operator's allowlist is authoritative. A remote annotation alone never grants access.
			if tool.Annotations.ReadOnly && slices.Contains(target.Allowed, tool.Name) && !slices.Contains(allowed, tool.Name) {
				allowed = append(allowed, tool.Name)
			}
		}
		if reply.Result.Next == "" {
			slices.Sort(allowed)
			return allowed, nil
		}
		if reply.Result.Next == cursor {
			break
		}
		cursor = reply.Result.Next
	}
	return nil, errors.New("MCP tool catalogue incomplete")
}

// Evidence drafts accept addresses or deployment references, never credentials embedded in URLs.
func evidenceReference(value string) bool {
	if value == "" || len(value) > 512 || strings.ContainsAny(value, "@?#\r\n") {
		return false
	}
	if !strings.Contains(value, "://") {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func serveAIConnectors(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace := holmes.WorkspaceFrom(ctx)
	if workspace == nil {
		writeAIError(w, holmes.ErrUnavailable)
		return
	}
	targets, err := mcpTargets()
	if err != nil {
		http.Error(w, "部署侧 MCP 目标配置无效。", 503)
		return
	}
	action := r.URL.Query().Get("action")
	if r.Method == http.MethodGet {
		items, err := holmes.ListEntries[aiConnector](ctx, workspace, "ai-connector")
		if err != nil {
			writeAIError(w, err)
			return
		}
		// Credentials and upstream tool policies are deployment-side configuration.
		for i := range targets {
			targets[i].TokenEnv = ""
			targets[i].Allowed = nil
		}
		adminhttp.WriteJSON(w, map[string]any{"items": items, "targets": targets})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(405)
		return
	}
	var input struct {
		aiConnector
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	if !adminhttp.Decode(w, r, &input) {
		http.Error(w, "配置格式无效。", 400)
		return
	}
	var target mcpTarget
	if input.Target != "" {
		index := slices.IndexFunc(targets, func(t mcpTarget) bool { return t.ID == input.Target })
		if index < 0 {
			http.Error(w, "请选择已注册的 MCP 目标。", 400)
			return
		}
		target = targets[index]
	}
	if action == "discover" {
		if target.ID == "" {
			http.Error(w, "请选择已注册的 MCP 目标。", 400)
			return
		}
		tools, err := discoverMCP(ctx, target)
		if err != nil {
			http.Error(w, "MCP 连通或工具发现失败。请检查目标、凭据及协议。", 502)
			return
		}
		adminhttp.WriteJSON(w, map[string]any{"tools": tools})
		return
	}
	d := input.aiConnector
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || len(d.Name) > 160 || d.Provider == "" || len(d.Provider) > 100 ||
		(input.ID != "" && !mcpName.MatchString(input.ID)) || input.Version < 0 {
		http.Error(w, "请核对连接名称、类型及版本。", 400)
		return
	}
	var config any
	switch action {
	case "stage-mcp":
		if target.ID == "" || len(d.Tools) == 0 || len(d.Tools) > 64 {
			http.Error(w, "请选择目标和只读工具。", 400)
			return
		}
		tools, err := discoverMCP(ctx, target)
		if err != nil {
			http.Error(w, "发布前 MCP 复核失败。", 502)
			return
		}
		for _, name := range d.Tools {
			if !slices.Contains(tools, name) {
				http.Error(w, "工具目录已变更，请重新发现。", 409)
				return
			}
		}
		d.Environment, d.Business, d.Runtime = target.Environment, target.Business, target.Runtime
		d.Endpoint, d.Credential = "", ""
		config = map[string]any{"url": target.URL, "mode": "streamable-http"}
		if target.TokenEnv != "" {
			config.(map[string]any)["headers"] = map[string]string{"Authorization": "Bearer {{ env." + target.TokenEnv + " }}"}
		}
	case "save-evidence":
		if target.ID != "" || !mcpName.MatchString(d.Environment) || !mcpName.MatchString(d.Business) || !evidenceReference(d.Endpoint) ||
			(d.Credential != "" && !strings.HasPrefix(d.Credential, "secret://")) || len(d.Credential) > 180 {
			http.Error(w, "请核对证据连接配置。", 400)
			return
		}
		// This is a draft. The Portal never dials an unapproved endpoint from these values.
		d.Tools, d.Runtime = nil, ""
	default:
		http.Error(w, "操作无效。", 400)
		return
	}
	id := input.ID
	if id == "" {
		id = rand.Text()
	}
	entry := holmes.Entry[aiConnector]{ID: id, Version: input.Version, Data: d}
	if err := holmes.SaveEntry(ctx, workspace, "ai-connector", entry); err != nil {
		writeAIError(w, err)
		return
	}
	entry.Version++
	response := map[string]any{"entry": entry}
	if config != nil {
		response["config"] = map[string]any{"mcp_servers": map[string]any{"portal-" + id: map[string]any{
			"description": d.Name, "enabled": true, "config": config, "allowed_tools": d.Tools,
		}}}
	}
	adminhttp.WriteJSON(w, response)
}
