package holmes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var wikiScope = Scope{Source: "wiki", SourceID: "published-excerpts"}
var wikiSlots = make(chan struct{}, 2)

// WikiMode selects transport for this scope only. Empty keeps existing installations compatible.
func WikiMode() string {
	switch strings.TrimSpace(os.Getenv("HOLMES_WIKI_MODE")) {
	case "", "dedicated":
		return "dedicated"
	case "pilot":
		return "pilot"
	default:
		return "invalid"
	}
}

func wikiClient() http.Client {
	return http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func checkWikiCapability(ctx context.Context, selected binding) error {
	invalid := &DiscoveryError{"共享 Holmes 的 Wiki 专用入口不可用。请核对 holmes-pilot 镜像版本、服务鉴权和 Wiki 能力状态。"}
	if selected.APIKey == "" {
		return &DiscoveryError{"共享 Holmes 缺少服务鉴权密钥，请核对 HOLMES_PILOT_API_KEY。"}
	}
	u, err := endpointFor(selected, "/api/wiki/capabilities")
	if err != nil {
		return invalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return invalid
	}
	req.Header.Set("X-API-Key", selected.APIKey)
	client := wikiClient()
	res, err := client.Do(req)
	if err != nil {
		return invalid
	}
	defer res.Body.Close()
	var capability struct {
		Version  int  `json:"version"`
		TextOnly bool `json:"textOnly"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if res.StatusCode != http.StatusOK || err != nil || len(data) > 4096 ||
		json.Unmarshal(data, &capability) != nil || capability.Version != 1 || !capability.TextOnly {
		return invalid
	}
	return nil
}

// AskWiki has no path from shared mode to the general Holmes investigation endpoint.
func AskWiki(ctx context.Context, prompt string, evidence []byte) (string, error) {
	switch WikiMode() {
	case "dedicated":
		return Chat(ctx, wikiScope, prompt, json.RawMessage(evidence), nil)
	case "pilot":
	default:
		return "", ErrWikiModeInvalid
	}

	selected, err := configuredBinding(ctx, wikiScope)
	if err != nil {
		return "", err
	}
	model, _, err := applyWorkspace(ctx, wikiScope, selected.Model, evidence, false)
	if err != nil {
		return "", err
	}
	if model == "" || selected.APIKey == "" {
		return "", ErrUnconfigured
	}
	select {
	case wikiSlots <- struct{}{}:
		defer func() { <-wikiSlots }()
	default:
		return "", ErrUnavailable
	}
	u, err := endpointFor(selected, "/api/wiki/answer")
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(struct {
		Model    string          `json:"model"`
		Evidence json.RawMessage `json:"evidence"`
	}{model, evidence})
	if err != nil || len(payload) > 512<<10 {
		return "", ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return "", ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", selected.APIKey)
	client := wikiClient()
	client.Timeout = 12 * time.Second
	res, err := client.Do(req)
	if err != nil {
		return "", chatNetworkError(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", chatHTTPError(res.StatusCode)
	}
	var result struct {
		Version  int    `json:"version"`
		Analysis string `json:"analysis"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (256<<10)+1))
	if err != nil || len(data) > 256<<10 || json.Unmarshal(data, &result) != nil ||
		result.Version != 1 || strings.TrimSpace(result.Analysis) == "" {
		return "", ErrUnavailable
	}
	return result.Analysis, nil
}
