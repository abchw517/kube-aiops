package portal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"sync"
	"time"
)

// Only the trusted Holmes adapter may provide the subject + authorization
// revision + knowledge revision partition. Missing any part bypasses the cache.
type cacheRequest struct {
	partition [32]byte
	vector    []float64
}
type cacheItem struct {
	cacheRequest
	raw     []byte
	expires time.Time
	tokens  int64
}
type semanticCache struct {
	sync.Mutex
	items []cacheItem
}

func embeddingReady() bool {
	base, ok := modelBase(os.Getenv("HOLMES_GATEWAY_EMBEDDING_BASE"))
	return ok && privateBase(base) && providerModelID.MatchString(os.Getenv("HOLMES_GATEWAY_EMBEDDING_MODEL"))
}
func (g *modelGateway) lookup(ctx context.Context, r *http.Request, body map[string]any, version int, m *providerModel) *cacheRequest {
	if !embeddingReady() || body["stream"] == true || body["tools"] != nil || body["functions"] != nil || body["response_format"] != nil {
		return nil
	}
	var revisions []string
	for _, key := range []string{"X-Holmes-Subject", "X-Holmes-ACL-Version", "X-Holmes-Knowledge-Version"} {
		values := r.Header.Values(key)
		if len(values) != 1 || !providerModelID.MatchString(values[0]) {
			return nil
		}
		revisions = append(revisions, values[0])
	}
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) == 0 {
		return nil
	}
	last, ok := messages[len(messages)-1].(map[string]any)
	if !ok || len(last) != 2 || last["role"] != "user" {
		return nil
	}
	question, ok := last["content"].(string)
	if !ok || len(question) == 0 || len(question) > 4096 {
		return nil
	}
	prefix := map[string]any{}
	for k, v := range body {
		prefix[k] = v
	}
	prefix["messages"] = messages[:len(messages)-1]
	key, _ := json.Marshal([]any{version, m.Scope, m.Alias, revisions, prefix})
	data, _ := json.Marshal(map[string]string{"model": os.Getenv("HOLMES_GATEWAY_EMBEDDING_MODEL"), "input": question})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	base, _ := modelBase(os.Getenv("HOLMES_GATEWAY_EMBEDDING_BASE"))
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/embeddings", bytes.NewReader(data))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	if t := os.Getenv("HOLMES_GATEWAY_EMBEDDING_TOKEN"); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	res, err := g.client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var result struct {
		Data []struct{ Embedding []float64 }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 512<<10)).Decode(&result) != nil || len(result.Data) != 1 {
		return nil
	}
	v := result.Data[0].Embedding
	if len(v) < 2 || len(v) > 8192 {
		return nil
	}
	norm := 0.0
	for _, x := range v {
		norm += x * x
	}
	if norm == 0 || math.IsInf(norm, 0) {
		return nil
	}
	for i := range v {
		v[i] /= math.Sqrt(norm)
	}
	return &cacheRequest{sha256.Sum256(key), v}
}
func (c *semanticCache) put(k *cacheRequest, raw []byte, tokens int64) {
	if len(raw) > 128<<10 {
		return
	}
	c.Lock()
	defer c.Unlock()
	if len(c.items) >= 128 {
		c.items = c.items[1:]
	}
	c.items = append(c.items, cacheItem{*k, raw, time.Now().Add(5 * time.Minute), max(0, tokens)})
}
func (c *semanticCache) hit(w http.ResponseWriter, k *cacheRequest, threshold float64) bool {
	var match *cacheItem
	c.Lock()
	for i := range c.items {
		a := &c.items[i]
		if a.partition != k.partition || time.Now().After(a.expires) || len(a.vector) != len(k.vector) {
			continue
		}
		dot := 0.0
		for j, v := range k.vector {
			dot += v * a.vector[j]
		}
		if dot >= threshold {
			match = a
			threshold = dot
		}
	}
	c.Unlock()
	if match == nil {
		return false
	}
	gatewayStats.Lock()
	gatewayStats.counts.Hits++
	gatewayStats.counts.Saved += match.tokens
	gatewayStats.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Model-Cache", "hit")
	_, _ = w.Write(match.raw)
	return true
}
