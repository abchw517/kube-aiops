package portal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/holmes"
)

type gatewayUsage struct {
	Requests  int64 `json:"requests"`
	Sensitive int64 `json:"sensitive"`
	Blocked   int64 `json:"blocked"`
	Fallback  int64 `json:"fallback"`
}
type gatewayTokenCounts struct {
	Prompt     int64 `json:"prompt"`
	Completion int64 `json:"completion"`
	Measured   int64 `json:"measured"`
	Missing    int64 `json:"missing"`
}
type upstreamUsage struct {
	Prompt     *int64 `json:"prompt_tokens"`
	Completion *int64 `json:"completion_tokens"`
	Total      int64  `json:"total_tokens"`
}

func (s *gatewayRuntime) meter(id string, u upstreamUsage) {
	s.Lock()
	defer s.Unlock()
	if s.counts.Tokens == nil {
		s.counts.Tokens = map[string]gatewayTokenCounts{}
	}
	v := s.counts.Tokens[id]
	if u.Prompt == nil || u.Completion == nil || *u.Prompt < 0 || *u.Completion < 0 || *u.Prompt > 1e9 || *u.Completion > 1e9 {
		v.Missing++
	} else {
		v.Prompt += *u.Prompt
		v.Completion += *u.Completion
		v.Measured++
	}
	s.counts.Tokens[id] = v
}

type gatewayCounters struct {
	Tokens    map[string]gatewayTokenCounts `json:"tokens"`
	Usage     map[string]gatewayUsage       `json:"usage"`
	Requests  int64                         `json:"requests"`
	Blocked   int64                         `json:"blocked"`
	Sensitive int64                         `json:"sensitive"`
	Fallback  int64                         `json:"fallback"`
	Failed    int64                         `json:"failed"`
	Hits      int64                         `json:"hits"`
	Saved     int64                         `json:"saved"`
	TTFT      map[string]int64              `json:"ttft"`
}
type gatewayRuntime struct {
	sync.Mutex
	counts gatewayCounters
	until  map[string]time.Time
	cursor map[string]int
}

var gatewayStats = gatewayRuntime{counts: gatewayCounters{TTFT: map[string]int64{}}, until: map[string]time.Time{}, cursor: map[string]int{}}

func (s *gatewayRuntime) snapshot() gatewayCounters {
	s.Lock()
	defer s.Unlock()
	copy := s.counts
	copy.Usage = make(map[string]gatewayUsage, len(s.counts.Usage))
	for k, v := range s.counts.Usage {
		copy.Usage[k] = v
	}
	copy.Tokens = map[string]gatewayTokenCounts{}
	for k, v := range s.counts.Tokens {
		copy.Tokens[k] = v
	}
	copy.TTFT = map[string]int64{}
	for k, v := range s.counts.TTFT {
		copy.TTFT[k] = v
	}
	return copy
}
func (s *gatewayRuntime) record(id string, sensitive, blocked, fallback bool) {
	s.Lock()
	defer s.Unlock()
	if s.counts.Usage == nil {
		s.counts.Usage = map[string]gatewayUsage{}
	}
	u := s.counts.Usage[id]
	u.Requests++
	if sensitive {
		u.Sensitive++
	}
	if blocked {
		u.Blocked++
	}
	if fallback {
		u.Fallback++
	}
	s.counts.Usage[id] = u
}
func (s *gatewayRuntime) count(v *int64) { s.Lock(); *v++; s.Unlock() }
func (s *gatewayRuntime) retryAt(alias, id string) int64 {
	s.Lock()
	defer s.Unlock()
	if t := s.until[alias+"/"+id]; t.After(time.Now()) {
		return t.UnixMilli()
	}
	return 0
}
func (s *gatewayRuntime) recoverKey(alias, id string) {
	s.Lock()
	delete(s.until, alias+"/"+id)
	s.Unlock()
}
func (s *gatewayRuntime) cool(m *providerModel, k modelKey, seconds int) {
	s.Lock()
	defer s.Unlock()
	s.until[m.Alias+"/"+k.ID] = time.Now().Add(time.Duration(seconds) * time.Second)
}

// Weighted first choice. A retry must never reuse the same key in one request.
func (s *gatewayRuntime) candidates(m *providerModel, weighted, advance bool) []modelKey {
	s.Lock()
	defer s.Unlock()
	var list []modelKey
	total := 0
	for _, k := range m.Keys {
		if k.Disabled || time.Now().Before(s.until[m.Alias+"/"+k.ID]) {
			continue
		}
		if !weighted || k.Weight < 1 {
			k.Weight = 1
		}
		total += k.Weight
		list = append(list, k)
	}
	if total == 0 {
		return nil
	}
	pos := s.cursor[m.Alias] % total
	if advance {
		s.cursor[m.Alias] = (pos + 1) % total
	}
	for i, k := range list {
		if pos < k.Weight {
			return append(slices.Clone(list[i:]), list[:i]...)
		}
		pos -= k.Weight
	}
	return nil
}

type routePlan struct {
	name    string
	targets []*providerModel
}

func (reg *modelRegistry) plan(origin *providerModel, sensitive bool) routePlan {
	p := routePlan{name: "跟随生效别名"}
	add := func(m *providerModel) {
		if m != nil && m.Scope == origin.Scope && m.CheckedAt != nil && approvedModelBase(m.BaseURL) && (!sensitive || privateBase(m.BaseURL)) {
			p.targets = append(p.targets, m)
		}
	}
	if sensitive {
		p.name = "P1 · 敏感数据不出网"
		for _, id := range reg.Gateway.Private {
			add(reg.byID(id))
		}
		return p
	}
	for _, r := range reg.Gateway.Rules {
		if r.Enabled && r.Match == origin.ID {
			p.name = r.Name
			add(reg.byID(r.Primary))
			add(reg.byID(r.Backup))
			return p
		}
	}
	add(origin)
	return p
}
func liveAlias(ctx context.Context, m *providerModel) bool {
	bindings, err := holmes.ConfiguredModels(ctx)
	if err != nil {
		return false
	}
	i := slices.IndexFunc(bindings, func(b holmes.ConfiguredModel) bool { return b.Scope == m.Scope })
	if i < 0 || m.CheckedAt == nil {
		return false
	}
	c, err := holmes.GetEntry[holmes.Connection](ctx, holmes.WorkspaceFrom(ctx), "connection", holmes.ScopeID(m.Scope))
	if err != nil {
		return false
	}
	if c.Data.EffectiveVersion == 0 {
		return bindings[i].Model == m.Alias
	}
	e := c.Data.Effective
	return !e.Disabled && c.Data.Scope == m.Scope && (e.Fast == m.Alias || e.Accurate == m.Alias)
}

type modelGateway struct {
	path   string
	client *http.Client
	slots  chan struct{}
	cache  semanticCache
}

func newGateway(path string) *modelGateway {
	return &modelGateway{path: path, slots: make(chan struct{}, 16), client: &http.Client{
		Transport:     &http.Transport{ForceAttemptHTTP2: true, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 18 * time.Second, IdleConnTimeout: 60 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

var sensitiveText = regexp.MustCompile(`(?i)(敏感数据|涉密|私钥|密钥|密码|-----BEGIN [^\n]{0,48}PRIVATE KEY|bearer\s+\S+|sk-[a-z0-9_-]{12,}|(?:password|passwd|api[_-]?key|secret|access[_-]?token|authorization|token)\s*["']?\s*[:=]|kind:\s*secret\b)`)

func sensitiveContent(body []byte) bool {
	// Embedded JSON strings often carry escaped credential names.
	if sensitiveText.Match(body) {
		return true
	}
	if bytes.Contains(body, []byte(`\"`)) {
		return sensitiveText.Match(bytes.ReplaceAll(body, []byte(`\"`), []byte(`"`)))
	}
	return false
}

func restricted(r *http.Request, m *providerModel, body []byte) bool {
	// Public egress requires an explicit per-alias opt-in from the deployment.
	return m.Scope.Source == holmes.JavaRuntimeSource || !slices.Contains(strings.Split(os.Getenv("HOLMES_GATEWAY_PUBLIC_ALIASES"), ","), m.Alias) ||
		len(r.Header.Values("X-Data-Classification")) > 1 || r.Header.Get("X-Data-Classification") != "" && r.Header.Get("X-Data-Classification") != "ordinary" || sensitiveContent(body)
}
func (g *modelGateway) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(405)
		return
	}
	tokens := gatewayTokens()
	if gatewayBase() == "" || len(tokens) == 0 || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) != 1 {
		http.NotFound(w, r)
		return
	}
	alias := ""
	for a, t := range tokens {
		if subtle.ConstantTimeCompare([]byte("Bearer "+t), []byte(r.Header.Get("Authorization"))) == 1 {
			alias = a
			break
		}
	}
	if alias == "" {
		w.WriteHeader(401)
		return
	}
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 42*time.Second)
	defer cancel()
	workspace := holmes.WorkspaceFrom(ctx)
	if workspace == nil {
		w.WriteHeader(503)
		return
	}
	entry, err := holmes.GetEntry[modelRegistry](ctx, workspace, "model-registry", "registry")
	reg := &entry.Data
	reg.initGateway()
	if err != nil || !reg.Gateway.Enabled {
		w.WriteHeader(503)
		return
	}
	var payload map[string]any
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	d.UseNumber()
	if d.Decode(&payload) != nil || d.Decode(new(any)) != io.EOF || payload == nil {
		w.WriteHeader(400)
		return
	}
	messages, valid := payload["messages"].([]any)
	if !valid || len(messages) == 0 {
		w.WriteHeader(400)
		return
	}
	var origin *providerModel
	for i := range reg.Items {
		if reg.Items[i].Alias == alias {
			origin = &reg.Items[i]
			break
		}
	}
	if payload["model"] != alias || origin == nil || !liveAlias(ctx, origin) {
		w.WriteHeader(403)
		return
	}
	gatewayStats.count(&gatewayStats.counts.Requests)
	raw, _ := json.Marshal(payload)
	sensitive := restricted(r, origin, raw)
	if sensitive {
		gatewayStats.count(&gatewayStats.counts.Sensitive)
	}
	blocked, fallback := false, false
	defer func() { gatewayStats.record(origin.ID, sensitive, blocked, fallback) }()
	plan := reg.plan(origin, sensitive)
	if len(plan.targets) == 0 {
		blocked = true
		gatewayStats.count(&gatewayStats.counts.Blocked)
		w.WriteHeader(403)
		return
	}
	var cache *cacheRequest
	if !sensitive && origin.Scope.Source == "wiki" && reg.Gateway.Cache {
		cache = g.lookup(ctx, r, payload, entry.Version, plan.targets[0])
		if cache != nil && g.cache.hit(w, cache, reg.Gateway.Threshold) {
			return
		}
	}
	start := time.Now()
	for i, m := range plan.targets {
		if ctx.Err() != nil {
			break
		}
		if i > 0 {
			fallback = true
			gatewayStats.count(&gatewayStats.counts.Fallback)
			cache = nil
		}
		if g.call(ctx, w, m, payload, reg.Gateway, cache, start) {
			return
		}
	}
	gatewayStats.count(&gatewayStats.counts.Failed)
	if sensitive {
		blocked = true
		gatewayStats.count(&gatewayStats.counts.Blocked)
	}
	http.Error(w, "模型暂不可用", 503)
}

// A completed HTTP response (including an upstream client error) is terminal.
// Failover never replays a partially delivered completion.
func (g *modelGateway) call(ctx context.Context, w http.ResponseWriter, m *providerModel, payload map[string]any, cfg gatewayConfig, cache *cacheRequest, start time.Time) bool {
	body := make(map[string]any, len(payload))
	for k, v := range payload {
		body[k] = v
	}
	body["model"] = m.Model
	if m.MaxTokens > 0 {
		limit := m.MaxTokens
		for _, field := range []string{"max_tokens", "max_completion_tokens"} {
			if n, ok := body[field].(json.Number); ok {
				if v, e := n.Int64(); e == nil && v > 0 && v < int64(limit) {
					limit = int(v)
				}
			}
		}
		body["max_tokens"] = limit
		delete(body, "max_completion_tokens")
	}
	if m.ReasoningEffort != "" {
		body["reasoning_effort"] = m.ReasoningEffort
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return false
	}
	keys := gatewayStats.candidates(m, cfg.Weighted, true)
	for _, k := range keys {
		if ctx.Err() != nil {
			return false
		}
		plain, err := keyBytes(g.path, *m, k)
		if err != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, "POST", m.BaseURL+"/chat/completions", bytes.NewReader(raw))
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+string(plain))
		res, err := g.client.Do(req)
		if err != nil {
			return false
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			switch res.StatusCode {
			case 401, 403, 429:
				gatewayStats.cool(m, k, cfg.Cooldown)
				continue
			case 408, 504:
				return false
			}
			if res.StatusCode >= 500 {
				return false
			}
			gatewayStats.count(&gatewayStats.counts.Failed)
			http.Error(w, "上游拒绝请求", 502)
			return true
		}
		defer res.Body.Close()
		if payload["stream"] == true {
			if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
				return false
			}
			reader := bufio.NewScanner(io.LimitReader(res.Body, 32<<20))
			reader.Buffer(make([]byte, 8192), 1<<20)
			var usage upstreamUsage
			started, measured := false, false
			defer func() {
				if started {
					gatewayStats.meter(m.ID, usage)
				}
			}()
			for reader.Scan() {
				line := reader.Bytes()
				if !started {
					w.Header().Set("Content-Type", "text/event-stream")
					w.Header().Set("X-Accel-Buffering", "no")
					started = true
				}
				if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
					var event struct{ Usage *upstreamUsage }
					if json.Unmarshal(bytes.TrimSpace(line[5:]), &event) == nil && event.Usage != nil {
						usage = *event.Usage
					}
				}
				if !measured && bytes.HasPrefix(line, []byte("data:")) {
					var event struct {
						Choices []struct {
							Delta struct {
								Content   string
								Reasoning string `json:"reasoning_content"`
							}
						}
					}
					if json.Unmarshal(bytes.TrimSpace(line[5:]), &event) == nil && len(event.Choices) > 0 {
						delta := event.Choices[0].Delta
						if delta.Content != "" || delta.Reasoning != "" {
							gatewayStats.Lock()
							gatewayStats.counts.TTFT[m.ID] = max(1, time.Since(start).Milliseconds())
							gatewayStats.Unlock()
							measured = true
						}
					}
				}
				if _, err = w.Write(append(slices.Clone(line), '\n')); err != nil {
					return true
				}
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
			if started && reader.Err() != nil {
				gatewayStats.count(&gatewayStats.counts.Failed)
			}
			return started
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
		var response struct {
			Choices []struct {
				Message *struct {
					Content string
					Tools   []any `json:"tool_calls"`
				}
			}
			Usage upstreamUsage
		}
		if err != nil || len(raw) > 8<<20 || json.Unmarshal(raw, &response) != nil || len(response.Choices) == 0 || response.Choices[0].Message == nil {
			return false
		}
		gatewayStats.meter(m.ID, response.Usage)
		if cache != nil && len(response.Choices) == 1 && response.Choices[0].Message.Content != "" && len(response.Choices[0].Message.Tools) == 0 && !sensitiveContent(raw) {
			g.cache.put(cache, raw, response.Usage.Total)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
		return true
	}
	return false
}
