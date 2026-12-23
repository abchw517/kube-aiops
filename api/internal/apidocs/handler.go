// Package apidocs serves the static API explorer and its build-time contract.
package apidocs

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	apicontract "github.com/abchw517/kube-aiops/api"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"gopkg.in/yaml.v3"
)

//go:embed index.html
var page []byte

//go:embed explorer.css
var stylesheet []byte

//go:embed explorer.js
var script []byte

type asset struct {
	contentType string
	content     []byte
}

// Wrap claims only /apidox and its descendants, including when disabled.
// This prevents disabled documentation from falling through to another handler.
func Wrap(next http.Handler, enabled bool, access func(*http.Request) int) (http.Handler, error) {
	var assets map[string]asset
	if enabled {
		var contract map[string]any
		if err := yaml.Unmarshal(apicontract.OpenAPI, &contract); err != nil {
			return nil, fmt.Errorf("decode embedded OpenAPI: %w", err)
		}
		encoded, err := json.Marshal(contract)
		if err != nil {
			return nil, fmt.Errorf("encode embedded OpenAPI: %w", err)
		}
		assets = map[string]asset{
			"/apidox":              {"text/html; charset=utf-8", page},
			"/apidox/":             {"text/html; charset=utf-8", page},
			"/apidox/openapi.yaml": {"application/yaml; charset=utf-8", apicontract.OpenAPI},
			"/apidox/openapi.json": {"application/json; charset=utf-8", encoded},
			"/apidox/explorer.css": {"text/css; charset=utf-8", stylesheet},
			"/apidox/explorer.js":  {"text/javascript; charset=utf-8", script},
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apidox" && !strings.HasPrefix(r.URL.Path, "/apidox/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if !enabled {
			http.NotFound(w, r)
			return
		}
		entry, exists := assets[r.URL.Path]
		isCatalog := r.URL.Path == "/apidox/catalog.json"
		if !exists && !isCatalog {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		status := http.StatusUnauthorized
		if access != nil {
			status = access(r)
		}
		if status != http.StatusOK {
			if status == http.StatusUnauthorized && r.Method == http.MethodGet && (r.URL.Path == "/apidox" || r.URL.Path == "/apidox/") {
				http.Redirect(w, r, "/?returnTo=apidox", http.StatusSeeOther)
				return
			}
			if status == http.StatusForbidden && r.Method == http.MethodGet && (r.URL.Path == "/apidox" || r.URL.Path == "/apidox/") {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>暂无访问权限</title><main><h1>403 · 暂无访问权限</h1><p>请先完成首次密码修改，或联系平台管理员授予 API 文档查看权限。</p><a href="/">返回控制台</a></main></html>`))
				return
			}
			http.Error(w, http.StatusText(status), status)
			return
		}
		if isCatalog {
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Type", "application/json")
				return
			}
			catalog.Serve(w)
			return
		}
		w.Header().Set("Content-Type", entry.contentType)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(entry.content))
	}), nil
}
