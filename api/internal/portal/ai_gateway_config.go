package portal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

// The policy and credentials share one optimistic revision with the registry.
// References cannot race a model edit or removal.
type gatewayConfig struct {
	Enabled   bool          `json:"enabled"`
	Weighted  bool          `json:"weighted"`
	Cooldown  int           `json:"cooldown"`
	Cache     bool          `json:"cache"`
	Threshold float64       `json:"threshold"`
	Rules     []gatewayRule `json:"rules"`
	Private   []string      `json:"private"`
}
type gatewayRule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Match    string `json:"match"`
	Primary  string `json:"primary"`
	Backup   string `json:"backup"`
}
type modelKey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Weight   int    `json:"weight"`
	Disabled bool   `json:"disabled"`
	Secret   []byte `json:"encrypted,omitempty"`
	RetryAt  int64  `json:"retryAt,omitempty"`
}
type gatewayInput struct {
	Action    string        `json:"action"`
	Version   int           `json:"version"`
	ID        string        `json:"id"`
	KeyID     string        `json:"keyId"`
	Name      string        `json:"name"`
	Weight    int           `json:"weight"`
	APIKey    string        `json:"apiKey"`
	Disabled  bool          `json:"disabled"`
	Config    gatewayConfig `json:"config"`
	Sensitive bool          `json:"sensitive"`
	Failure   string        `json:"failure"`
}

func (reg *modelRegistry) initGateway() {
	if reg.Gateway.Cooldown == 0 {
		reg.Gateway = gatewayConfig{Weighted: true, Cooldown: 60, Threshold: .95}
	}
	for i := range reg.Items {
		m := &reg.Items[i]
		if len(m.Keys) == 0 {
			m.Keys = []modelKey{{ID: "primary", Name: "初始密钥", Weight: 1}}
		}
	}
}
func (reg *modelRegistry) byID(id string) *providerModel {
	for i := range reg.Items {
		if reg.Items[i].ID == id {
			return &reg.Items[i]
		}
	}
	return nil
}
func (cfg gatewayConfig) uses(id string) bool {
	if slices.Contains(cfg.Private, id) {
		return true
	}
	return slices.ContainsFunc(cfg.Rules, func(r gatewayRule) bool { return r.Match == id || r.Primary == id || r.Backup == id })
}
func privateBase(base string) bool {
	for _, b := range strings.Split(os.Getenv("HOLMES_GATEWAY_PRIVATE_BASE_URLS"), ",") {
		if u, ok := modelBase(b); ok && u == base {
			return approvedModelBase(base)
		}
	}
	return false
}

const gatewayPrefix = "/api/v1/model-gateway/v1"

func gatewayBase() string {
	u, ok := modelBase(os.Getenv("HOLMES_GATEWAY_BASE_URL"))
	if !ok || !strings.HasSuffix(u, gatewayPrefix) {
		return ""
	}
	return u
}

// Each deployment credential authorizes exactly one registered alias.
func gatewayTokens() map[string]string {
	var tokens map[string]string
	if json.Unmarshal([]byte(os.Getenv("HOLMES_GATEWAY_TOKENS")), &tokens) != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, t := range tokens {
		if len(t) < 32 || seen[t] || strings.ContainsAny(t, " \t\r\n") {
			return nil
		}
		seen[t] = true
	}
	return tokens
}
func validateGateway(reg *modelRegistry, c *gatewayConfig) error {
	if c.Cooldown < 1 || c.Cooldown > 3600 || c.Threshold < .8 || c.Threshold > 1 || len(c.Rules) > 128 {
		return errors.New("冷却时间须为 1–3600 秒，阈值须为 0.80–1，规则最多 128 条")
	}
	tokens := gatewayTokens()
	if c.Enabled && (gatewayBase() == "" || !slices.ContainsFunc(reg.Items, func(m providerModel) bool { return tokens[m.Alias] != "" })) {
		return errors.New("请先部署网关 HTTPS 地址及独立的别名令牌")
	}
	if c.Cache && !embeddingReady() {
		return errors.New("语义缓存需要先配置内网向量服务")
	}
	seen := map[holmes.Scope]bool{}
	for _, id := range c.Private {
		m := reg.byID(id)
		if m == nil || !privateBase(m.BaseURL) || m.CheckedAt == nil || seen[m.Scope] {
			return errors.New("每个精确范围只允许一个已回读且位于部署内网清单的目标")
		}
		seen[m.Scope] = true
	}
	priorities := map[int]bool{}
	ids := map[string]bool{}
	for i := range c.Rules {
		r := &c.Rules[i]
		r.Name = strings.TrimSpace(r.Name)
		if r.ID == "" {
			r.ID = rand.Text()
		}
		if len(r.ID) > 64 || ids[r.ID] || r.Name == "" || len(r.Name) > 120 || r.Priority < 2 || r.Priority > 999 || priorities[r.Priority] {
			return errors.New("名称、规则标识或优先级无效，P2–P999 不能重复")
		}
		ids[r.ID] = true
		priorities[r.Priority] = true
		origin := reg.byID(r.Match)
		if origin == nil || origin.CheckedAt == nil || r.Primary == "" || r.Primary == r.Backup {
			return errors.New("请选择已回读入口和不同的主备模型")
		}
		for _, id := range []string{r.Primary, r.Backup} {
			if id == "" {
				continue
			}
			m := reg.byID(id)
			if m == nil || m.Scope != origin.Scope || m.CheckedAt == nil || !approvedModelBase(m.BaseURL) {
				return errors.New("路由目标必须已回读、允许出站且与入口同范围")
			}
		}
	}
	slices.SortFunc(c.Rules, func(a, b gatewayRule) int { return a.Priority - b.Priority })
	return nil
}
func (k modelKey) aad(m providerModel) []byte {
	if k.ID == "primary" {
		return m.associatedData()
	}
	return append(m.associatedData(), []byte("\x00"+k.ID)...)
}
func keyBytes(path string, m providerModel, k modelKey) ([]byte, error) {
	ring, err := modelCredentialCipher(path, false)
	if err != nil {
		return nil, err
	}
	raw := k.Secret
	if k.ID == "primary" {
		raw = m.Secret
	}
	return ring.Open(nil, nil, raw, k.aad(m))
}
func updateKey(ctx context.Context, path string, m *providerModel, in gatewayInput) error {
	i := slices.IndexFunc(m.Keys, func(k modelKey) bool { return k.ID == in.KeyID })
	if in.KeyID != "" && i < 0 {
		return errors.New("密钥已变更，请刷新")
	}
	if in.Action == "remove-key" {
		if i < 0 || in.KeyID == "primary" || !m.Keys[i].Disabled {
			return errors.New("只能移除已停用的附加密钥")
		}
		m.Keys = slices.Delete(m.Keys, i, i+1)
		return nil
	}
	if in.Action == "probe-key" {
		if i < 0 {
			return errors.New("请选择密钥")
		}
		k := m.Keys[i]
		plain, err := keyBytes(path, *m, k)
		if err != nil {
			return errors.New("无法读取密钥")
		}
		if err = providerProbe(ctx, *m, string(plain)); err != nil {
			return err
		}
		gatewayStats.recoverKey(m.Alias, k.ID)
		return nil
	}
	name := strings.TrimSpace(in.Name)
	if in.Weight < 1 || in.Weight > 100 || name == "" || len(name) > 90 || slices.ContainsFunc(m.Keys, func(k modelKey) bool { return k.ID != in.KeyID && k.Name == name }) {
		return errors.New("密钥名称须唯一，权重范围 1–100")
	}
	var k modelKey
	if i < 0 {
		if in.APIKey == "" || len(m.Keys) >= 32 {
			return errors.New("请填写新密钥，每个连接最多 32 个密钥")
		}
		k.ID = rand.Text()
	} else {
		k = m.Keys[i]
	}
	k.Name, k.Weight, k.Disabled = name, in.Weight, in.Disabled
	if in.APIKey != "" {
		if len(in.APIKey) > 2048 || strings.ContainsAny(in.APIKey, "\r\n\t ") {
			return errors.New("密钥格式无效")
		}
		ring, err := modelCredentialCipher(path, false)
		if err != nil {
			return errors.New("凭据存储不可用")
		}
		for _, prior := range m.Keys {
			raw, e := keyBytes(path, *m, prior)
			if e != nil {
				return errors.New("无法读取现有凭据")
			}
			if string(raw) == in.APIKey {
				return errors.New("该密钥已在池内")
			}
		}
		if err := providerProbe(ctx, *m, in.APIKey); err != nil {
			return err
		}
		secret := ring.Seal(nil, nil, []byte(in.APIKey), k.aad(*m))
		if k.ID == "primary" {
			m.Secret = secret
		} else {
			k.Secret = secret
		}
	}
	if i < 0 {
		m.Keys = append(m.Keys, k)
	} else {
		m.Keys[i] = k
	}
	return nil
}
func serveGatewayAdmin(w http.ResponseWriter, r *http.Request, path string) {
	ctx := r.Context()
	ws := holmes.WorkspaceFrom(ctx)
	if ws == nil {
		writeAIError(w, holmes.ErrUnavailable)
		return
	}
	entry, err := holmes.GetEntry[modelRegistry](ctx, ws, "model-registry", "registry")
	if err != nil {
		writeAIError(w, err)
		return
	}
	reg := &entry.Data
	reg.initGateway()
	if r.Method == http.MethodGet {
		for i := range reg.Items {
			m := &reg.Items[i]
			m.Secret = nil
			for j := range m.Keys {
				m.Keys[j].Secret = nil
				m.Keys[j].RetryAt = gatewayStats.retryAt(m.Alias, m.Keys[j].ID)
			}
		}
		local, authorized, public := []string{}, []string{}, []string{}
		tokens := gatewayTokens()
		for _, m := range reg.Items {
			if !restricted(r, &m, nil) {
				public = append(public, m.ID)
			}
			if privateBase(m.BaseURL) {
				local = append(local, m.ID)
			}
			if tokens[m.Alias] != "" {
				authorized = append(authorized, m.ID)
			}
		}
		adminhttp.WriteJSON(w, map[string]any{"version": entry.Version, "items": reg.Items, "config": reg.Gateway, "internal": local, "authorized": authorized, "public": public, "base": gatewayBase(), "embedding": embeddingReady(), "stats": gatewayStats.snapshot()})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var input gatewayInput
	if !adminhttp.Decode(w, r, &input) {
		http.Error(w, "网关参数无效", 400)
		return
	}
	if input.Version != entry.Version {
		writeAIError(w, holmes.ErrConflict)
		return
	}
	m := reg.byID(input.ID)
	switch input.Action {
	case "configure":
		err = validateGateway(reg, &input.Config)
		reg.Gateway = input.Config
	case "key", "remove-key", "probe-key":
		if m == nil {
			http.NotFound(w, r)
			return
		}
		err = updateKey(ctx, path, m, input)
		if err == nil && input.Action == "probe-key" {
			adminhttp.WriteJSON(w, map[string]bool{"tested": true})
			return
		}
	case "probe":
		base, tokens := gatewayBase(), gatewayTokens()
		if m == nil || !reg.Gateway.Enabled || tokens[m.Alias] == "" || base == "" || !liveAlias(ctx, m) {
			http.Error(w, "请核对网关启用状态、服务令牌、别名回读和生效档位", 409)
			return
		}
		// Use the same alias and token as Holmes, never a URL supplied by the browser.
		started := time.Now()
		client := newGateway("").client
		defer client.CloseIdleConnections()
		probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		if err := requestProviderProbe(probeCtx, client, providerModel{BaseURL: base, Model: m.Alias}, tokens[m.Alias]); err != nil {
			http.Error(w, "网关测活失败，请核对入口、P1 内网目标和可用密钥。"+err.Error(), 502)
			return
		}
		adminhttp.WriteJSON(w, map[string]any{"elapsed": time.Since(started).Milliseconds()})
		return
	case "simulate":
		if m == nil {
			http.NotFound(w, r)
			return
		}
		plan := reg.plan(m, input.Sensitive || restricted(r, m, nil))
		result := "拦截"
		for i, t := range plan.targets {
			if input.Failure == "all" || i == 0 && input.Failure != "" || len(gatewayStats.candidates(t, reg.Gateway.Weighted, false)) == 0 {
				continue
			}
			result = t.Alias
			break
		}
		adminhttp.WriteJSON(w, map[string]any{"rule": plan.name, "result": result, "time": time.Now().UTC()})
		return
	default:
		http.Error(w, "未知网关操作", 400)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err = holmes.SaveEntry(ctx, ws, "model-registry", entry); err != nil {
		writeAIError(w, err)
		return
	}
	adminhttp.WriteJSON(w, map[string]bool{"saved": true})
}
