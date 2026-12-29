package holmes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

func TestRCAChatTimeBudgetAndCancellation(t *testing.T) {
	scope := Scope{Source: "zabbix", SourceID: "src"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(150 * time.Millisecond):
			_, _ = w.Write([]byte(`{"analysis":"ok"}`))
		}
	}))
	defer server.Close()
	raw, _ := json.Marshal([]binding{{Scope: scope, Endpoint: server.URL, Model: "deep"}})
	path := filepath.Join(t.TempDir(), "bindings.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLMES_BINDINGS_FILE", path)
	if RCAChatTimeout != 120*time.Second || ChatTimeout != 45*time.Second {
		t.Fatal("unexpected timeout budget")
	}
	_, err := chat(t.Context(), scope, "prompt", "evidence", nil, chatPolicy{timeout: 20 * time.Millisecond})
	var failure *ChatError
	if !errors.As(err, &failure) || failure.Code != "HOLMES_CHAT_TIMEOUT" {
		t.Fatalf("timeout lost: %v", err)
	}
	if got, err := ChatRCA(t.Context(), scope, "prompt", "evidence", IncidentAssessmentFormat()); err != nil || got != "ok" {
		t.Fatalf("background: %q %v", got, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err = ChatRCA(ctx, scope, "prompt", "evidence", IncidentAssessmentFormat()); !errors.As(err, &failure) || failure.Code != "HOLMES_CHAT_TIMEOUT" {
		t.Fatalf("outer deadline not honored: %v", err)
	}
}

func TestBackgroundChatSlotBounded(t *testing.T) {
	for range DefaultConcurrency {
		if err := acquireChatSlot(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for range DefaultConcurrency {
			active.release()
		}
	}()
	var failure *ChatError
	if err := acquireChatSlot(t.Context(), 0); !errors.As(err, &failure) || failure.Code != "HOLMES_CHAT_BUSY" {
		t.Fatalf("sync busy: %v", err)
	}
	if err := acquireChatSlot(t.Context(), time.Millisecond); !errors.As(err, &failure) || failure.Code != "HOLMES_CHAT_BUSY" {
		t.Fatalf("wait busy: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := acquireChatSlot(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(10 * time.Millisecond)
		active.release()
		close(released)
	}()
	if err := acquireChatSlot(t.Context(), time.Second); err != nil {
		t.Fatal(err)
	}
	<-released
}

func TestRCABindingUsesPublishedModel(t *testing.T) {
	scope := Scope{Source: "zabbix", SourceID: "monitor-a"}
	path := filepath.Join(t.TempDir(), "bindings.json")
	raw, _ := json.Marshal([]binding{{Scope: scope, Endpoint: "https://holmes.example.org", Model: "legacy"}})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLMES_BINDINGS_FILE", path)
	db, err := identitystore.Open(t.TempDir() + "/workspace.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w, err := OpenWorkspace(db.DB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithWorkspace(t.Context(), w, nil)
	e := Entry[Connection]{ID: ScopeID(scope)}
	e.Data.Scope = scope
	e.Data.EffectiveVersion = 1
	e.Data.Effective.Fast = "fast"
	e.Data.Effective.Accurate = "deep"
	for _, tc := range []struct {
		disabled  bool
		accurate  string
		available bool
	}{
		{false, "deep", true}, {true, "deep", false}, {false, "", false},
	} {
		e.Data.Effective.Disabled = tc.disabled
		e.Data.Effective.Accurate = tc.accurate
		if err := SaveEntry(ctx, w, "connection", e); err != nil {
			t.Fatal(err)
		}
		e.Version++
		if HasBinding(ctx, scope) != tc.available {
			t.Fatalf("effective availability %v: %+v", tc.available, tc)
		}
		if !tc.available {
			if _, err := ChatRCA(ctx, scope, "prompt", "evidence", IncidentAssessmentFormat()); !errors.Is(err, ErrUnconfigured) {
				t.Fatalf("disabled or empty alias accepted: %v", err)
			}
		}
	}
}
