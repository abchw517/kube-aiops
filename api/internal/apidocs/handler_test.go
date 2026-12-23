package apidocs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	apicontract "github.com/abchw517/kube-aiops/api"
	"gopkg.in/yaml.v3"
)

func TestAPIDocsServingAndDisable(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("business handler"))
	})
	paths := []string{"/apidox", "/apidox/", "/apidox/openapi.yaml", "/apidox/openapi.json", "/apidox/catalog.json", "/apidox/explorer.css", "/apidox/explorer.js"}
	for _, enabled := range []bool{true, false} {
		handler, err := Wrap(next, enabled, func(*http.Request) int { return http.StatusOK })
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS"} {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, httptest.NewRequest(method, path+"?v=1", nil))
				want := http.StatusOK
				if !enabled {
					want = http.StatusNotFound
				} else if method != "GET" && method != "HEAD" {
					want = http.StatusMethodNotAllowed
				}
				if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Security-Policy") == "" {
					t.Errorf("enabled=%t %s %s: status=%d want=%d headers=%v", enabled, method, path, rec.Code, want, rec.Header())
				}
				if enabled && method == "GET" && (rec.Body.Len() == 0 || rec.Header().Get("Content-Type") == "") {
					t.Errorf("empty asset %s", path)
				}
				if enabled && method == "HEAD" && rec.Body.Len() != 0 {
					t.Errorf("unexpected HEAD body for %s", path)
				}
				if !enabled && strings.Contains(rec.Body.String(), "OpenAPI") {
					t.Errorf("disabled endpoint leaked contract %s", path)
				}
			}
		}
		for _, path := range []string{"/apidox/unknown", "/apidox/../openapi.yaml", "/apidox//explorer.js"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			if rec.Code != 404 {
				t.Errorf("unknown path %s: %d", path, rec.Code)
			}
		}
		for _, path := range []string{"/api/v1/clusters", "/healthz", "/apidox-other", "/", "/readyz"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			if rec.Code != 202 || rec.Body.String() != "business handler" {
				t.Errorf("business route intercepted: %s %d", path, rec.Code)
			}
		}
	}
}

func TestAPIDocsContractMatchesSource(t *testing.T) {
	handler, err := Wrap(http.NotFoundHandler(), true, func(*http.Request) int { return http.StatusOK })
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s => %d", path, rec.Code)
		}
		return rec
	}
	if !bytes.Equal(get("/apidox/openapi.yaml").Body.Bytes(), apicontract.OpenAPI) {
		t.Fatal("served YAML drifted")
	}
	var raw map[string]any
	if err := yaml.Unmarshal(apicontract.OpenAPI, &raw); err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual map[string]any
	if err := json.Unmarshal(want, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(get("/apidox/openapi.json").Body.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Fatal("served JSON drifted")
	}
	if paths, ok := actual["paths"].(map[string]any); !ok || len(paths) == 0 {
		t.Fatal("missing API paths")
	}
	var catalog struct{ Rows []json.RawMessage }
	if err := json.Unmarshal(get("/apidox/catalog.json").Body.Bytes(), &catalog); err != nil || len(catalog.Rows) == 0 {
		t.Fatalf("invalid catalog: %v", err)
	}
}

func TestDocsGuardEveryAsset(t *testing.T) {
	for _, status := range []int{401, 403} {
		h, err := Wrap(http.NotFoundHandler(), true, func(*http.Request) int { return status })
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/apidox", "/apidox/", "/apidox/openapi.yaml", "/apidox/openapi.json", "/apidox/catalog.json", "/apidox/explorer.css", "/apidox/explorer.js"} {
			for _, method := range []string{"GET", "HEAD"} {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(method, path+"?returnTo=other", nil))
				want := status
				if method == "GET" && status == 401 && (path == "/apidox" || path == "/apidox/") {
					want = 303
					if rec.Header().Get("Location") != "/?returnTo=apidox" {
						t.Fatal(rec.Header())
					}
				}
				if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "OpenAPI") {
					t.Fatalf("%s %s: %d", method, path, rec.Code)
				}
			}
		}
	}
}
