package portal

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

type mcpScope struct {
	Environment string `json:"environmentId"`
	Business    string `json:"businessId"`
}

type mcpBuiltin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type mcpRuntime struct {
	ID      string       `json:"id"`
	Scopes  []mcpScope   `json:"scopes"`
	Builtin []mcpBuiltin `json:"builtin"`
	Origins []string     `json:"origins,omitempty"`
	Allowed []string     `json:"allowedTools,omitempty"`
}

func mcpRemoteURL(raw string) (*url.URL, error) {
	if len(raw) > 512 {
		return nil, errors.New("MCP 地址过长")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(u.Path, "\\") {
		return nil, errors.New("请输入不包含用户信息、查询参数或片段的 HTTP(S) 地址")
	}
	return u, nil
}

func mcpRuntimes() ([]mcpRuntime, error) {
	runtimes := []mcpRuntime{}
	raw := os.Getenv("HOLMES_MCP_RUNTIMES")
	if raw == "" {
		return runtimes, nil
	}
	if err := json.Unmarshal([]byte(raw), &runtimes); err != nil || len(runtimes) > 128 {
		return nil, errors.New("Holmes MCP 实例目录配置无效")
	}
	seen := map[string]bool{}
	for _, runtime := range runtimes {
		if seen[runtime.ID] || !mcpName.MatchString(runtime.ID) || !validMCPScopes(runtime.Scopes) {
			return nil, errors.New("Holmes MCP 实例或隔离范围无效")
		}
		seen[runtime.ID] = true
		for i, source := range runtime.Builtin {
			if !mcpName.MatchString(source.ID) || strings.TrimSpace(source.Name) == "" || len(source.Name) > 160 ||
				slices.ContainsFunc(runtime.Builtin[:i], func(other mcpBuiltin) bool { return other.ID == source.ID }) {
				return nil, errors.New("Holmes 内置数据源目录无效")
			}
		}
		for _, origin := range runtime.Origins {
			u, err := mcpRemoteURL(origin)
			if err != nil || (u.Path != "" && u.Path != "/") {
				return nil, errors.New("MCP 出站来源必须为 HTTP(S) 源地址")
			}
		}
		for _, tool := range runtime.Allowed {
			if !mcpName.MatchString(tool) {
				return nil, errors.New("MCP 工具允许名单无效")
			}
		}
	}
	return runtimes, nil
}

func validMCPScopes(scopes []mcpScope) bool {
	if len(scopes) == 0 || len(scopes) > 64 {
		return false
	}
	for i, scope := range scopes {
		if !mcpName.MatchString(scope.Environment) || !mcpName.MatchString(scope.Business) || slices.Contains(scopes[:i], scope) {
			return false
		}
	}
	return true
}

func resolveMCPRuntime(runtimes []mcpRuntime, data aiConnector) (mcpRuntime, error) {
	for _, runtime := range runtimes {
		if runtime.ID != data.Runtime {
			continue
		}
		if validMCPScopes(data.Scopes) && !slices.ContainsFunc(data.Scopes, func(scope mcpScope) bool { return !slices.Contains(runtime.Scopes, scope) }) {
			return runtime, nil
		}
		break
	}
	return mcpRuntime{}, errors.New("请选择目标 Holmes 已登记的适用范围")
}

func customMCPTarget(runtime mcpRuntime, data aiConnector) (mcpTarget, error) {
	endpoint, err := mcpRemoteURL(data.Endpoint)
	if err != nil {
		return mcpTarget{}, err
	}
	if data.Transport != "streamable-http" && data.Transport != "sse" {
		return mcpTarget{}, errors.New("请选择 Streamable HTTP 或 Legacy SSE")
	}
	if data.TokenEnv != "" && (!mcpTokenEnv.MatchString(data.TokenEnv) || endpoint.Scheme != "https") {
		return mcpTarget{}, errors.New("Bearer 认证需要 HTTPS 地址和合法的凭据环境变量")
	}
	approved := slices.ContainsFunc(runtime.Origins, func(origin string) bool {
		approved, err := mcpRemoteURL(origin)
		return err == nil && sameMCPOrigin(approved, endpoint)
	})
	if !approved || len(runtime.Allowed) == 0 {
		return mcpTarget{}, errors.New("目标来源或只读工具未获部署批准")
	}
	return mcpTarget{URL: endpoint.String(), Transport: data.Transport, TokenEnv: data.TokenEnv, Allowed: runtime.Allowed, Direct: true}, nil
}

func configuredMCPClient(data aiConnector, targets []mcpTarget) (mcpTarget, error) {
	if data.Origin == "external" {
		runtimes, err := mcpRuntimes()
		if err != nil {
			return mcpTarget{}, err
		}
		runtime, err := resolveMCPRuntime(runtimes, data)
		if err != nil {
			return mcpTarget{}, err
		}
		if len(runtime.Scopes) != len(data.Scopes) {
			return mcpTarget{}, errors.New("请选择与目标 Holmes 隔离范围完全匹配的范围")
		}
		return customMCPTarget(runtime, data)
	}
	for _, target := range targets {
		if target.ID == data.Target && target.Runtime == data.Runtime && target.Environment == data.Environment && target.Business == data.Business {
			return target, nil
		}
	}
	return mcpTarget{}, errors.New("部署侧目标已变更，请重新编辑工具授权")
}

func saveRuntimeConnector(w http.ResponseWriter, r *http.Request, workspace *holmes.Workspace, action, id string, version int, data aiConnector) {
	ctx := r.Context()
	runtimes, err := mcpRuntimes()
	if err != nil {
		http.Error(w, err.Error(), 503)
		return
	}
	runtime, err := resolveMCPRuntime(runtimes, data)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	prior := holmes.Entry[aiConnector]{}
	if id != "" {
		prior, err = holmes.GetEntry[aiConnector](ctx, workspace, "ai-connector", id)
		if err != nil {
			writeAIError(w, err)
			return
		}
		if prior.Version == 0 || prior.Version != version || prior.Data.Origin != data.Origin || prior.Data.Runtime != data.Runtime {
			writeAIError(w, holmes.ErrConflict)
			return
		}
	}
	result := aiConnector{Origin: data.Origin, Runtime: runtime.ID, Scopes: data.Scopes, Disabled: prior.Data.Disabled}
	var target mcpTarget
	if action == "save-builtin" {
		index := slices.IndexFunc(runtime.Builtin, func(source mcpBuiltin) bool { return source.ID == data.Builtin })
		if data.Origin != "builtin" || index < 0 {
			http.Error(w, "请选择目标 Holmes 已就绪的内置数据源", 400)
			return
		}
		key := fmt.Sprintf("builtin-%x", sha256.Sum256([]byte(runtime.ID+"\x00"+data.Builtin)))
		if id != "" && id != key {
			http.Error(w, "更换内置数据源或实例时请新增连接", 409)
			return
		}
		id = key
		result.Name, result.Builtin, result.Provider = runtime.Builtin[index].Name, data.Builtin, "Holmes"
	} else {
		if data.Origin != "external" {
			http.Error(w, "请选择第三方 MCP", 400)
			return
		}
		target, err = customMCPTarget(runtime, data)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if action == "stage-custom" && len(runtime.Scopes) != len(data.Scopes) {
			http.Error(w, "实例级配置要求所选范围与目标 Holmes 隔离范围一致", 409)
			return
		}
		result.Name = strings.TrimSpace(data.Name)
		if action == "stage-custom" && (result.Name == "" || len(result.Name) > 160 || len(data.Tools) == 0 || len(data.Tools) > 64) {
			http.Error(w, "请填写连接名称并选择只读工具", 400)
			return
		}
		tools, err := discoverMCP(ctx, target)
		if err != nil {
			http.Error(w, "MCP 工具发现失败，请检查服务、协议和认证", 502)
			return
		}
		if action == "discover-custom" {
			adminhttp.WriteJSON(w, map[string]any{"tools": tools})
			return
		}
		if slices.ContainsFunc(data.Tools, func(tool string) bool { return !slices.Contains(tools, tool) }) {
			http.Error(w, "工具目录已变更，请重新发现", 409)
			return
		}
		result.Endpoint, result.Transport, result.TokenEnv, result.Provider = target.URL, target.Transport, target.TokenEnv, "第三方 MCP"
		result.Tools = slices.Compact(slices.Sorted(slices.Values(data.Tools)))
	}
	if id == "" {
		id = rand.Text()
	}
	entry := holmes.Entry[aiConnector]{ID: id, Version: version, Data: result}
	if err := holmes.SaveEntry(ctx, workspace, "ai-connector", entry); err != nil {
		writeAIError(w, err)
		return
	}
	entry.Version++
	response := map[string]any{"entry": entry}
	if action == "stage-custom" {
		response["config"] = mcpClientConfig(id, result, target)
	}
	adminhttp.WriteJSON(w, response)
}

func sameMCPOrigin(left, right *url.URL) bool {
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return left.Scheme == right.Scheme && strings.EqualFold(left.Hostname(), right.Hostname()) && port(left) == port(right)
}
