package portal

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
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

type providerModel struct {
	Keys            []modelKey   `json:"keys,omitempty"`
	Price           string       `json:"price,omitempty"`
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Provider        string       `json:"provider"`
	Model           string       `json:"model"`
	BaseURL         string       `json:"baseUrl"`
	ReasoningEffort string       `json:"reasoningEffort,omitempty"`
	MaxTokens       int          `json:"maxTokens,omitempty"`
	Scope           holmes.Scope `json:"scope"`
	Alias           string       `json:"alias"`
	CheckedAt       *time.Time   `json:"checkedAt,omitempty"`
	Secret          []byte       `json:"credential,omitempty"`
}

type modelRegistry struct {
	Gateway   gatewayConfig   `json:"gateway"`
	DefaultID string          `json:"defaultId"`
	Items     []providerModel `json:"items"`
}

var (
	providerModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,199}$`)
	modelProbes     = make(chan struct{}, 4)
)

func modelBase(raw string) (string, bool) {
	if len(raw) > 512 {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		strings.ContainsAny(u.Path, "\\%") || strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/chat/completions") {
		return "", false
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return "", false
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), true
}

func approvedModelBase(base string) bool {
	for _, candidate := range strings.Split(os.Getenv("HOLMES_MODEL_ALLOWED_BASE_URLS"), ",") {
		if normalized, ok := modelBase(candidate); ok && normalized == base {
			return true
		}
	}
	return false
}

func providerProbe(ctx context.Context, model providerModel, key string) error {
	if !approvedModelBase(model.BaseURL) {
		return fmt.Errorf("Base URL 未在部署允许名单中")
	}
	select {
	case modelProbes <- struct{}{}:
		defer func() { <-modelProbes }()
	default:
		return fmt.Errorf("模型测试较多，请稍后重试")
	}
	transport := &http.Transport{ForceAttemptHTTP2: true, TLSHandshakeTimeout: 5 * time.Second}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return requestProviderProbe(ctx, client, model, key)
}

func requestProviderProbe(ctx context.Context, client *http.Client, model providerModel, key string) error {
	body := map[string]any{"model": model.Model, "messages": []map[string]string{{"role": "user", "content": "Reply with OK."}}, "max_tokens": 32}
	if model.MaxTokens > 0 {
		body["max_tokens"] = min(32, model.MaxTokens)
	}
	if model.ReasoningEffort != "" {
		body["reasoning_effort"] = model.ReasoningEffort
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("无法生成模型测试请求")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, model.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("无法生成模型测试请求")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("模型连接失败，请检查 DNS、TLS 或出站网络")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		switch response.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("提供商拒绝访问，请检查 API Key 和模型权限")
		case http.StatusTooManyRequests:
			return fmt.Errorf("提供商限流，请检查额度后重试")
		default:
			return fmt.Errorf("提供商测试返回 HTTP %d，请检查模型 ID 和推理参数", response.StatusCode)
		}
	}
	var result struct {
		Choices []struct {
			Message *struct{} `json:"message"`
		} `json:"choices"`
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, (256<<10)+1))
	if err != nil || len(content) > 256<<10 || json.Unmarshal(content, &result) != nil || len(result.Choices) == 0 || result.Choices[0].Message == nil {
		return fmt.Errorf("提供商未返回有效的 Chat Completions 响应")
	}
	return nil
}

func modelCredentialCipher(path string, create bool) (cipher.AEAD, error) {
	key, err := os.ReadFile(path)
	if os.IsNotExist(err) && create {
		key, err = createClusterKey(path)
	}
	if err != nil {
		return nil, err
	}
	return newClusterCipher(key)
}

func (m providerModel) associatedData() []byte {
	return []byte("portal-model:v1\x00" + m.Alias + "\x00" + m.BaseURL)
}

func modelReferenced(ctx context.Context, workspace *holmes.Workspace, alias string) (bool, error) {
	bindings, err := holmes.ConfiguredModels(ctx)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(bindings, func(b holmes.ConfiguredModel) bool { return b.Model == alias }) {
		return true, nil
	}
	connections, err := holmes.ListEntries[holmes.Connection](ctx, workspace, "connection")
	if err != nil {
		return false, err
	}
	hasAlias := func(c holmes.ModelConfig) bool { return c.Fast == alias || c.Accurate == alias }
	return slices.ContainsFunc(connections, func(c holmes.Entry[holmes.Connection]) bool {
		return hasAlias(c.Data.Desired) || hasAlias(c.Data.Effective) || (c.Data.Previous != nil && hasAlias(*c.Data.Previous))
	}), nil
}

func serveModelRegistry(w http.ResponseWriter, r *http.Request, keyPath string) {
	ctx := r.Context()
	workspace := holmes.WorkspaceFrom(ctx)
	if workspace == nil {
		writeAIError(w, holmes.ErrUnavailable)
		return
	}
	entry, err := holmes.GetEntry[modelRegistry](ctx, workspace, "model-registry", "registry")
	if err != nil {
		writeAIError(w, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		view := slices.Clone(entry.Data.Items)
		if view == nil {
			view = []providerModel{}
		}
		for i := range view {
			view[i].Secret = nil
			view[i].Keys = nil
		}
		adminhttp.WriteJSON(w, map[string]any{"version": entry.Version, "items": view, "defaultId": entry.Data.DefaultID})
	case http.MethodPost:
		var input struct {
			Action  string        `json:"action"`
			ID      string        `json:"id"`
			Version int           `json:"version"`
			APIKey  string        `json:"apiKey"`
			Model   providerModel `json:"model"`
		}
		if !adminhttp.Decode(w, r, &input) {
			http.Error(w, "模型操作格式无效", 400)
			return
		}
		if input.Version != entry.Version {
			writeAIError(w, holmes.ErrConflict)
			return
		}
		index := slices.IndexFunc(entry.Data.Items, func(model providerModel) bool { return model.ID == input.ID })
		var current providerModel
		if index >= 0 {
			current = entry.Data.Items[index]
		} else if input.Action != "save" || input.ID != "" {
			http.NotFound(w, r)
			return
		}
		switch input.Action {
		case "export":
			if entry.Data.Gateway.Enabled {
				base := gatewayBase()
				if base == "" || gatewayTokens()[current.Alias] == "" {
					http.Error(w, "请先为该别名配置网关地址和独立服务令牌", 409)
					return
				}
				variant := map[string]any{"model": "openai/" + current.Alias, "api_base": base, "api_key": "envRef:PORTAL_GATEWAY_" + strings.ToUpper(strings.TrimPrefix(current.Alias, "portal-model-"))}
				adminhttp.WriteJSON(w, map[string]any{"modelList": map[string]any{current.Alias: variant}, "additionalEnvVars": []any{map[string]any{"name": strings.TrimPrefix(variant["api_key"].(string), "envRef:"), "valueFrom": map[string]any{"secretKeyRef": map[string]string{"name": current.Alias, "key": "gateway-token"}}}}})
				return
			}
			if !approvedModelBase(current.BaseURL) {
				http.Error(w, "Base URL 未在部署允许名单中", 409)
				return
			}
			tail := strings.TrimPrefix(current.Alias, "portal-model-")
			credential := "PORTAL_MODEL_" + strings.ToUpper(tail)
			variant := map[string]any{"model": "openai/" + current.Model, "api_base": current.BaseURL, "api_key": "envRef:" + credential}
			if current.MaxTokens != 0 {
				variant["max_tokens"] = current.MaxTokens
			}
			if current.ReasoningEffort != "" {
				variant["reasoning_effort"] = current.ReasoningEffort
			}
			adminhttp.WriteJSON(w, map[string]any{
				"modelList":         map[string]any{current.Alias: variant},
				"additionalEnvVars": []any{map[string]any{"name": credential, "valueFrom": map[string]any{"secretKeyRef": map[string]string{"name": current.Alias, "key": "api-key"}}}},
			})
			return
		case "verify":
			aliases, err := holmes.DiscoverModels(ctx, current.Scope)
			if err != nil {
				writeDiscoveryError(w, err)
				return
			}
			if !slices.Contains(aliases, current.Alias) {
				http.Error(w, "目标 Holmes 尚未加载此模型别名，请部署配置后重试", 409)
				return
			}
			now := time.Now().UTC()
			entry.Data.Items[index].CheckedAt = &now
		case "default":
			aliases, err := holmes.DiscoverModels(ctx, current.Scope)
			if err != nil {
				writeDiscoveryError(w, err)
				return
			}
			if !slices.Contains(aliases, current.Alias) {
				http.Error(w, "请先让目标 Holmes 加载此模型", 409)
				return
			}
			entry.Data.DefaultID = current.ID
		case "delete":
			used, err := modelReferenced(ctx, workspace, current.Alias)
			if err != nil {
				writeAIError(w, err)
				return
			}
			if used || current.ID == entry.Data.DefaultID || entry.Data.Gateway.uses(current.ID) {
				http.Error(w, "请先解除此模型的范围、回滚或默认引用", 409)
				return
			}
			entry.Data.Items = slices.Delete(entry.Data.Items, index, index+1)
		case "test", "save":
			if input.Action == "test" {
				entry.Data.initGateway()
				keys := gatewayStats.candidates(&entry.Data.Items[index], entry.Data.Gateway.Weighted, false)
				if len(keys) == 0 {
					http.Error(w, "没有可用密钥，请在密钥池测试恢复", 409)
					return
				}
				key, err := keyBytes(keyPath, current, keys[0])
				if err != nil {
					http.Error(w, "模型凭据不可用", 503)
					return
				}
				if err := providerProbe(ctx, current, string(key)); err != nil {
					http.Error(w, err.Error(), 502)
					return
				}
				adminhttp.WriteJSON(w, map[string]bool{"tested": true})
				return
			}
			if index >= 0 && (entry.Data.Gateway.uses(current.ID) || len(current.Keys) > 1 || entry.Data.Gateway.Enabled) && (!current.sameConnection(input.Model) || input.APIKey != "") {
				http.Error(w, "该连接已关联路由、网关或密钥池。请在密钥池轮换凭据，变更上游请新建连接", 409)
				return
			}
			model, status, err := prepareProviderModel(ctx, workspace, entry.Data.Items, current, input.Model, input.APIKey, keyPath)
			if err != nil {
				http.Error(w, err.Error(), status)
				return
			}
			if index < 0 {
				entry.Data.Items = append(entry.Data.Items, model)
			} else {
				entry.Data.Items[index] = model
			}
		default:
			http.Error(w, "不支持的模型操作", 400)
			return
		}
		if err := holmes.SaveEntry(ctx, workspace, "model-registry", entry); err != nil {
			writeAIError(w, err)
			return
		}
		adminhttp.WriteJSON(w, map[string]bool{"saved": true})
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m providerModel) sameConnection(draft providerModel) bool {
	base, ok := modelBase(draft.BaseURL)
	return ok && m.BaseURL == base && m.Model == strings.TrimSpace(draft.Model) && m.Provider == draft.Provider && m.Scope == draft.Scope && m.MaxTokens == draft.MaxTokens && m.ReasoningEffort == draft.ReasoningEffort
}
func prepareProviderModel(ctx context.Context, workspace *holmes.Workspace, models []providerModel, current, draft providerModel, apiKey, keyPath string) (providerModel, int, error) {
	draft.ID, draft.Alias, draft.CheckedAt, draft.Secret = current.ID, current.Alias, nil, nil
	draft.Keys = nil
	if draft.Price != "" && !regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?$`).MatchString(draft.Price) {
		return draft, 400, fmt.Errorf("参考输入价格式无效")
	}
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Model = strings.TrimSpace(draft.Model)
	base, ok := modelBase(draft.BaseURL)
	if !ok || !approvedModelBase(base) {
		return draft, 400, fmt.Errorf("请填写部署允许名单内的 HTTPS Base URL")
	}
	draft.BaseURL = base
	if draft.Name == "" || len(draft.Name) > 120 || !providerModelID.MatchString(draft.Model) ||
		!slices.Contains([]string{"DeepSeek", "智谱 AI", "OpenAI 兼容"}, draft.Provider) ||
		!slices.Contains([]string{"", "low", "medium", "high"}, draft.ReasoningEffort) ||
		draft.MaxTokens < 0 || draft.MaxTokens > 999999 {
		return draft, 400, fmt.Errorf("请核对模型名称、提供商、模型 ID 及推理参数")
	}
	if slices.ContainsFunc(models, func(m providerModel) bool { return m.ID != current.ID && m.Name == draft.Name }) {
		return draft, 409, fmt.Errorf("已有同名模型连接")
	}
	if draft.Scope == (holmes.Scope{}) {
		return draft, 400, fmt.Errorf("请选择目标 Holmes 范围")
	}
	bindings, err := holmes.ConfiguredModels(ctx)
	if err != nil {
		return draft, 503, fmt.Errorf("无法读取 Holmes 范围绑定")
	}
	if !slices.ContainsFunc(bindings, func(binding holmes.ConfiguredModel) bool { return binding.Scope == draft.Scope }) {
		return draft, 409, fmt.Errorf("目标 Holmes 范围已变更，请刷新后重试")
	}
	if current.ID != "" {
		same := current.sameConnection(draft)
		if same && apiKey == "" {
			current.Name = draft.Name
			current.Price = draft.Price
			return current, 200, nil
		}
		used, err := modelReferenced(ctx, workspace, current.Alias)
		if err != nil {
			return draft, 503, fmt.Errorf("无法检查模型引用")
		}
		if used {
			return draft, 409, fmt.Errorf("此模型已被范围引用，请新建连接并发布新的档位")
		}
	} else {
		draft.ID = rand.Text()
	}
	if apiKey == "" {
		if current.ID == "" || draft.BaseURL != current.BaseURL {
			return draft, 400, fmt.Errorf("新增模型或变更 Base URL 时请填写 API Key")
		}
		keyring, err := modelCredentialCipher(keyPath, false)
		if err != nil {
			return draft, 503, fmt.Errorf("模型凭据不可用")
		}
		raw, err := keyring.Open(nil, nil, current.Secret, current.associatedData())
		if err != nil {
			return draft, 503, fmt.Errorf("模型凭据不可用")
		}
		apiKey = string(raw)
	}
	if len(apiKey) > 2048 || strings.ContainsAny(apiKey, "\r\n\t ") {
		return draft, 400, fmt.Errorf("API Key 格式无效")
	}
	if err := providerProbe(ctx, draft, apiKey); err != nil {
		return draft, 502, err
	}
	draft.Alias = "portal-model-" + strings.ToLower(rand.Text())
	keyring, err := modelCredentialCipher(keyPath, len(models) == 0)
	if err != nil {
		return draft, 503, fmt.Errorf("模型凭据存储不可用")
	}
	draft.Secret = keyring.Seal(nil, nil, []byte(apiKey), draft.associatedData())
	return draft, 200, nil
}
