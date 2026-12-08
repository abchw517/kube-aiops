package holmes

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestWikiPilotBindingChecksCapabilityAndKeepsModelOnRollback(t *testing.T) {
	wikiCalls := 0
	dedicated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" || r.Header.Get("X-API-Key") != "wiki-key" {
			t.Error("dedicated Wiki used the wrong route or credentials")
		}
		_, _ = w.Write([]byte(`{"analysis":"dedicated"}`))
	}))
	defer dedicated.Close()
	pilot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "pilot-key" {
			t.Error("wrong shared credentials")
		}
		switch r.URL.Path {
		case "/api/wiki/capabilities":
			_, _ = w.Write([]byte(`{"version":1,"textOnly":true}`))
		case "/api/model":
			_, _ = w.Write([]byte(`{"model_name":["fast","deep","bound"]}`))
		case "/api/wiki/answer":
			var input struct{ Model string }
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "fast" {
				t.Error("Wiki must use the published fast model")
			}
			wikiCalls++
			_, _ = w.Write([]byte(`{"version":1,"analysis":"pilot"}`))
		default:
			t.Error("Wiki used the general pilot chat endpoint")
			http.NotFound(w, r)
		}
	}))
	defer pilot.Close()
	t.Setenv("HOLMES_BINDINGS_FILE", "")
	t.Setenv("HOLMES_WIKI_MODE", "pilot")
	t.Setenv("HOLMES_PILOT_ENDPOINT", pilot.URL)
	t.Setenv("HOLMES_PILOT_API_KEY", "pilot-key")
	t.Setenv("HOLMES_WIKI_ENDPOINT", dedicated.URL)
	t.Setenv("HOLMES_WIKI_API_KEY", "wiki-key")

	db, err := identitystore.Open(t.TempDir() + "/workspace.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace, err := OpenWorkspace(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithWorkspace(t.Context(), workspace, nil)
	if err := BindPortalScope(ctx, wikiScope, "bound"); err != nil {
		t.Fatal(err)
	}
	if err := CheckService(ctx, wikiScope); err != nil {
		t.Fatal(err)
	}
	connection := Entry[Connection]{ID: ScopeID(wikiScope)}
	connection.Data.Scope = wikiScope
	connection.Data.EffectiveVersion = 1
	connection.Data.Effective.Fast = "fast"
	connection.Data.Effective.Accurate = "deep"
	if err := SaveConnection(ctx, workspace, 1, connection); err != nil {
		t.Fatal(err)
	}
	if got, err := AskWiki(ctx, "question", []byte(`{}`)); err != nil || got != "pilot" {
		t.Fatalf("pilot: %q, %v", got, err)
	}
	if _, err := Chat(ctx, wikiScope, "question", struct{}{}, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("generic chat accepted a Wiki request in pilot mode")
	}
	t.Setenv("HOLMES_WIKI_MODE", "dedicated")
	if got, err := AskWiki(ctx, "question", []byte(`{}`)); err != nil || got != "dedicated" {
		t.Fatalf("rollback: %q, %v", got, err)
	}
	b, err := configuredBinding(ctx, wikiScope)
	if err != nil || b.Model != "bound" || b.BindingVersion != 1 || wikiCalls != 1 {
		t.Fatalf("binding changed: model=%q version=%d calls=%d: %v", b.Model, b.BindingVersion, wikiCalls, err)
	}
}

func TestWikiPilotRejectsIncompatibleCapabilityBeforeDiscovery(t *testing.T) {
	pilot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/wiki/capabilities" {
			t.Error("called model discovery after failed capability check")
		}
		_, _ = w.Write([]byte(`{"version":2,"textOnly":true}`))
	}))
	defer pilot.Close()
	t.Setenv("HOLMES_WIKI_MODE", "pilot")
	t.Setenv("HOLMES_PILOT_ENDPOINT", pilot.URL)
	t.Setenv("HOLMES_PILOT_API_KEY", "pilot-key")
	if _, err := DiscoverPortalModels(t.Context(), "wiki"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("incompatible service unexpectedly discovered: %v", err)
	}
}
