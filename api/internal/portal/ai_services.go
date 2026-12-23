package portal

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

type alertScopeValidator func(context.Context, holmes.Scope) error

func serveAIServices(w http.ResponseWriter, r *http.Request, validateAlert alertScopeValidator, recordBinding ...func(holmes.Scope, string)) {
	ctx := r.Context()
	workspace := holmes.WorkspaceFrom(ctx)
	switch r.Method {
	case http.MethodGet:
		models, err := holmes.ConfiguredModels(ctx)
		status := "configured"
		switch {
		case err != nil:
			status = "invalid"
		case len(models) == 0:
			status = "unconfigured"
		}
		if models == nil {
			models = []holmes.ConfiguredModel{}
		}
		connections := []holmes.Entry[holmes.Connection]{}
		if workspace != nil {
			connections, err = holmes.ListEntries[holmes.Connection](ctx, workspace, "connection")
			if err != nil {
				http.Error(w, "无法读取模型连接", 503)
				return
			}
		}
		pilot := holmes.PilotStatus(ctx)
		adminhttp.WriteJSON(w, map[string]any{"status": status, "models": models, "connections": connections, "pilot": pilot, "wikiMode": holmes.WikiMode()})
	case http.MethodPost:
		var input struct {
			holmes.Scope
			Version           int                `json:"version"`
			BindingVersion    *int               `json:"bindingVersion"`
			ConnectionVersion int                `json:"connectionVersion"`
			Config            holmes.ModelConfig `json:"config"`
			Model             string             `json:"model"`
		}
		if !adminhttp.Decode(w, r, &input) {
			http.Error(w, "配置请求格式无效", 400)
			return
		}
		action := r.URL.Query().Get("action")
		if input.Source == "finding" && action != "delete-binding" {
			http.Error(w, "原有复核绑定已下架，仅可移除", 410)
			return
		}
		switch action {
		case "discover-binding":
			if !slices.Contains([]string{"zabbix", "alertmanager", "webhook", "incident", "wiki", holmes.JavaRuntimeSource}, input.Source) {
				http.Error(w, "请选择绑定类型", 400)
				return
			}
			aliases, err := holmes.DiscoverPortalModels(ctx, input.Source)
			if errors.Is(err, holmes.ErrUnconfigured) {
				message := "请先配置独立的 Wiki Holmes 服务"
				if input.Source == holmes.JavaRuntimeSource {
					message = "共享 Holmes 服务不可用，请核对现有 Holmes 服务状态"
				}
				http.Error(w, message, 409)
				return
			}
			if err != nil {
				writeDiscoveryError(w, err)
				return
			}
			adminhttp.WriteJSON(w, map[string]any{"models": aliases})
		case "bind", "update-binding":
			if !validBindingScope(input.Scope) || input.Model == "" || len(input.Model) > 256 {
				http.Error(w, "请选择数据源，填写准确的范围并选择模型别名", 400)
				return
			}
			if !scopeAllowsAliases(ctx, workspace, input.Scope, input.Model) {
				http.Error(w, "登记的模型别名只能用于原绑定范围", 409)
				return
			}
			if input.Source == "zabbix" || input.Source == "alertmanager" || input.Source == "webhook" || input.Source == holmes.JavaRuntimeSource {
				if validateAlert == nil || validateAlert(ctx, input.Scope) != nil {
					http.Error(w, "数据源或命名空间归属不可用，请重新选择", 409)
					return
				}
			}
			var err error
			if action == "bind" {
				err = holmes.BindPortalScope(ctx, input.Scope, input.Model)
			} else {
				err = holmes.UpdatePortalScope(ctx, input.Scope, input.Version, input.Model)
			}
			if err != nil {
				if errors.Is(err, holmes.ErrUnconfigured) {
					message := "请先配置独立的 Wiki Holmes 服务"
					if input.Source == holmes.JavaRuntimeSource {
						message = "共享 Holmes 服务不可用，请核对现有 Holmes 服务状态"
					}
					http.Error(w, message, 409)
					return
				}
				if errors.Is(err, holmes.ErrModelNotFound) || errors.Is(err, holmes.ErrAlreadyBound) {
					http.Error(w, err.Error(), 409)
					return
				}
				writeDiscoveryError(w, err)
				return
			}
			if input.Source == holmes.JavaRuntimeSource && len(recordBinding) > 0 {
				recordBinding[0](input.Scope, "保存 Java 证据调查绑定")
			}
			adminhttp.WriteJSON(w, map[string]bool{"bound": true})
		case "delete-binding":
			if (!validBindingScope(input.Scope) && input.Source != "finding") || input.Version <= 0 || input.ConnectionVersion < 0 {
				http.Error(w, "请提供准确的绑定范围及版本", http.StatusBadRequest)
				return
			}
			if err := holmes.DeletePortalScope(ctx, input.Scope, input.Version, input.ConnectionVersion); err != nil {
				if errors.Is(err, holmes.ErrDeploymentBinding) {
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
				writeAIError(w, err)
				return
			}
			if input.Source == holmes.JavaRuntimeSource && len(recordBinding) > 0 {
				recordBinding[0](input.Scope, "删除 Java 证据调查绑定")
			}
			adminhttp.WriteJSON(w, map[string]bool{"deleted": true})
		case "", "recheck":
			if err := holmes.CheckService(ctx, input.Scope); err != nil {
				if input.Scope.Source == "wiki" && holmes.WikiMode() != "dedicated" {
					writeDiscoveryError(w, err)
					return
				}
				http.Error(w, "Holmes 就绪检查失败", 503)
				return
			}
			adminhttp.WriteJSON(w, map[string]bool{"ready": true})
		case "discover":
			aliases, err := holmes.DiscoverModels(ctx, input.Scope)
			if err != nil {
				writeDiscoveryError(w, err)
				return
			}
			adminhttp.WriteJSON(w, map[string]any{"models": aliases})
		case "save", "publish", "rollback", "probe-tier":
			if workspace == nil {
				http.Error(w, "AI 工作区或部署绑定不可用", 503)
				return
			}
			models, err := holmes.ConfiguredModels(ctx)
			idx := slices.IndexFunc(models, func(m holmes.ConfiguredModel) bool { return m.Scope == input.Scope })
			if idx < 0 {
				if err != nil {
					writeAIError(w, err)
					return
				}
				http.NotFound(w, r)
				return
			}
			bindingVersion := models[idx].BindingVersion
			if input.BindingVersion != nil && *input.BindingVersion != bindingVersion {
				writeAIError(w, holmes.ErrConflict)
				return
			}
			id := holmes.ScopeID(input.Scope)
			entry, err := holmes.GetEntry[holmes.Connection](ctx, workspace, "connection", id)
			if err != nil {
				http.Error(w, "无法读取模型连接", 503)
				return
			}
			if input.Version != entry.Version {
				writeAIError(w, holmes.ErrConflict)
				return
			}
			if action == "probe-tier" {
				cfg := entry.Data.Effective
				if entry.Data.EffectiveVersion == 0 {
					cfg = holmes.ModelConfig{Fast: models[idx].Model, Accurate: models[idx].Model}
				}
				if cfg.Disabled {
					http.Error(w, "此范围的 Holmes 调用已暂停", 409)
					return
				}
				if err := verifyTierAliases(ctx, input.Scope, cfg); err != nil {
					writeTierError(w, err)
					return
				}
				adminhttp.WriteJSON(w, map[string]any{"fast": cfg.Fast, "accurate": cfg.Accurate})
				return
			}
			if action == "save" {
				cfg := input.Config
				cfg.Name = strings.TrimSpace(cfg.Name)
				if cfg.Name == "" || len(cfg.Name) > 120 || !validAIProvider(cfg.Provider) || len(cfg.Fast) > 256 || len(cfg.Accurate) > 256 ||
					(!cfg.Disabled && (cfg.Fast == "" || cfg.Accurate == "")) {
					http.Error(w, "请填写名称、提供商和模型档位", 400)
					return
				}
				if !cfg.Disabled && !scopeAllowsAliases(ctx, workspace, input.Scope, cfg.Fast, cfg.Accurate) {
					http.Error(w, "模型档位包含其他范围的别名", 409)
					return
				}
				entry.Data.Scope = input.Scope
				entry.Data.Desired = cfg
			} else {
				if entry.Version == 0 {
					http.Error(w, "请先保存配置草稿", 409)
					return
				}
				cfg := entry.Data.Desired
				if action == "rollback" {
					if entry.Data.Previous == nil {
						http.Error(w, "没有可回滚的档位", 409)
						return
					}
					cfg = *entry.Data.Previous
				}
				if err := verifyTierAliases(ctx, input.Scope, cfg); err != nil {
					writeTierError(w, err)
					return
				}
				if entry.Data.EffectiveVersion > 0 {
					previous := entry.Data.Effective
					entry.Data.Previous = &previous
				} else if alias := models[idx].Model; alias != "" {
					entry.Data.Previous = &holmes.ModelConfig{Name: cfg.Name, Provider: cfg.Provider, Fast: alias, Accurate: alias}
				}
				// Preserve an unpublished edit on rollback; otherwise keep the draft in sync.
				if action == "rollback" && entry.Data.Desired == entry.Data.Effective {
					entry.Data.Desired = cfg
				}
				now := time.Now().UTC()
				entry.Data.Effective, entry.Data.EffectiveVersion, entry.Data.PublishedAt = cfg, entry.Version, &now
			}
			if err := holmes.SaveConnection(ctx, workspace, bindingVersion, entry); err != nil {
				writeAIError(w, err)
				return
			}
			entry.Version++
			adminhttp.WriteJSON(w, entry)
		default:
			http.Error(w, "不支持的操作", 400)
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// Holmes may list aliases from several tenants on a shared runtime.
func scopeAllowsAliases(ctx context.Context, ws *holmes.Workspace, scope holmes.Scope, aliases ...string) bool {
	if ws == nil {
		return false
	}
	entry, err := holmes.GetEntry[modelRegistry](ctx, ws, "model-registry", "registry")
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(entry.Data.Items, func(m providerModel) bool { return m.Scope != scope && slices.Contains(aliases, m.Alias) })
}

func verifyTierAliases(ctx context.Context, scope holmes.Scope, cfg holmes.ModelConfig) error {
	if cfg.Disabled {
		return nil
	}
	if !scopeAllowsAliases(ctx, holmes.WorkspaceFrom(ctx), scope, cfg.Fast, cfg.Accurate) {
		return holmes.ErrModelNotFound
	}
	aliases, err := holmes.DiscoverModels(ctx, scope)
	if err != nil {
		return err
	}
	if !slices.Contains(aliases, cfg.Fast) || !slices.Contains(aliases, cfg.Accurate) {
		return holmes.ErrModelNotFound
	}
	return nil
}

func writeTierError(w http.ResponseWriter, err error) {
	if errors.Is(err, holmes.ErrModelNotFound) {
		http.Error(w, "档位校验失败，Holmes 未返回所选模型。现行版本继续生效。", 409)
		return
	}
	writeDiscoveryError(w, err)
}

func validAIProvider(value string) bool {
	return slices.Contains([]string{"vLLM", "Ollama", "OpenAI", "DeepSeek", "智谱 AI", "OpenAI 兼容"}, value)
}

func writeDiscoveryError(w http.ResponseWriter, err error) {
	if errors.Is(err, holmes.ErrWikiModeInvalid) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if errors.Is(err, holmes.ErrJavaToolsEnabled) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	var upstream *holmes.ChatError
	if errors.As(err, &upstream) {
		http.Error(w, upstream.Message, http.StatusServiceUnavailable)
		return
	}

	var failure *holmes.DiscoveryError
	if errors.As(err, &failure) {
		http.Error(w, failure.Error(), http.StatusServiceUnavailable)
		return
	}
	writeAIError(w, err)
}

func writeAIError(w http.ResponseWriter, err error) {
	if errors.Is(err, holmes.ErrConflict) {
		http.Error(w, err.Error(), 409)
		return
	}
	http.Error(w, "AI 工作区暂不可用", 503)
}

var bindingID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func validBindingScope(scope holmes.Scope) bool {
	for _, id := range []string{scope.SourceID, scope.Environment, scope.Business, scope.Cluster, scope.Namespace} {
		if id != "" && !bindingID.MatchString(id) {
			return false
		}
	}
	switch scope.Source {
	case "zabbix":
		return scope.SourceID != "" && scope.Environment != "" && scope.Business != "" && scope.Cluster == "" && scope.Namespace == ""
	case "alertmanager":
		return scope.SourceID != "" && scope.Environment != "" && scope.Business != "" && scope.Cluster != ""
	case "webhook":
		return scope.SourceID != "" && scope.Environment != "" && scope.Business != "" && (scope.Namespace == "" || scope.Cluster != "")
	case holmes.JavaRuntimeSource:
		return scope.Cluster != "" && scope.SourceID == scope.Cluster && scope.Namespace != "" && scope.Environment == "" && scope.Business == ""
	case "incident":
		return scope.Cluster != "" && scope.SourceID == scope.Cluster
	case "wiki":
		return scope == (holmes.Scope{Source: "wiki", SourceID: "published-excerpts"})
	default:
		return false
	}
}
