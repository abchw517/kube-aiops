package incident

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"golang.org/x/net/websocket"
)

func testSmart(t *testing.T, f fixture, env string) botMessage {
	t.Helper()
	cfg := smartBot{ID: "robot", Secret: "example-test-only", StorageKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)), Send: true, Receive: true,
		Users: []botBinding{{"alice", "oncall", env, "ops"}}, Rooms: []botRoom{{"room", env, "ops", nowUTC().Add(time.Hour)}}, TextScopes: []Scope{{EnvironmentID: env, BusinessID: "ops", ClusterID: "prod", Namespace: "orders"}}}
	path := filepath.Join(t.TempDir(), "bot.json")
	if err := os.WriteFile(path, []byte(requestJSON(t, &cfg)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.server.LoadSmartBot(path, func(context.Context, string) (identity.Principal, error) {
		return identity.Principal{Subject: "admin", Provider: "local"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	f.server.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	var m botMessage
	if err := json.Unmarshal([]byte(`{"aibotid":"robot","msgid":"msg1","chattype":"group","chatid":"room","from":{"userid":"alice"},"msgtype":"text","text":{"content":"@助手 "},"quote":{"msgtype":"text","text":{"content":"Zabbix 事件 #20"}}}`), &m); err != nil {
		t.Fatal(err)
	}
	return m
}
func TestSmartZabbixSubscription(t *testing.T) {
	f, ref, _ := hostInvestigationFixture(t)
	s := f.server
	ctx := t.Context()
	m := testSmart(t, f, "production")
	for range 3 {
		if err := s.acceptBot(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.processBot(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("duplicate work", err)
	}
	d, err := s.nextBotReply(ctx)
	if err != nil || d.To != "room" || !strings.Contains(d.Text, "已受理") {
		t.Fatal(d, err)
	}
	if err = s.finishBotReply(ctx, d, 0); err != nil {
		t.Fatal(err)
	}
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", requestJSON(t, ref), "from-browser", ""), 202)
	if !x.Reused || !strings.Contains(d.Text, x.ID) {
		t.Fatal("web did not reuse subscription")
	}
	if s.processInvestigationLane(ctx, consoleLane) {
		t.Fatal("bot work in console lane")
	}
	if !s.processInvestigationLane(ctx, botLane) {
		t.Fatal("worker")
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_bot_inbox SET due=0"); err != nil {
		t.Fatal(err)
	}
	if err = s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	d, err = s.nextBotReply(ctx)
	if err != nil || !strings.Contains(d.Text, "模型不可用") {
		t.Fatal(d, err)
	}
	if err = s.finishBotReply(ctx, d, -1); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_bot_outbox SET due=0"); err != nil {
		t.Fatal(err)
	}
	s.smart.operator = func(context.Context, string) (identity.Principal, error) { return identity.Principal{}, ErrForbidden }
	if d, err = s.nextBotReply(ctx); err != nil || d.ID != "" {
		t.Fatal("send after revocation", d, err)
	}
}
func TestSmartTextIsolation(t *testing.T) {
	f, _ := investigationFixture(t)
	s := f.server
	ctx := t.Context()
	m := testSmart(t, f, "prod")
	m.Quote.Text.Content = "数据库连接超时 GetConnectionTimeoutException password=DO_NOT_SEND"
	calls := 0
	s.Model = func(_ context.Context, _ Incident, _ string, data []byte) (string, error) {
		calls++
		if strings.Contains(string(data), "DO_NOT_SEND") || !strings.Contains(string(data), "数据库连接等待") {
			t.Fatal("unsafe model data")
		}
		return `{"judgment":"连接池等待","next":"核对连接数","gaps":"待核实"}`, nil
	}
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := f.db.DB.QueryRow("SELECT payload FROM diagnostic_bot_inbox").Scan(&raw); err != nil || bytes.Contains(raw, []byte("数据库")) {
		t.Fatal("plaintext")
	}
	if err := s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.nextBotReply(ctx)
	if err != nil || calls != 1 || !strings.Contains(d.Text, "文本初判") || !strings.Contains(d.Text, "连接池等待") {
		t.Fatal(d, err, calls)
	}
	if err = s.finishBotReply(ctx, d, 0); err != nil {
		t.Fatal(err)
	}
	m.ID = "msg2"
	room := s.smart.rooms["room"]
	room.SummaryUntil = time.Time{}
	s.smart.rooms["room"] = room
	if err = s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err = s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	if d, err = s.nextBotReply(ctx); err != nil || d.To != "room" || strings.Contains(d.Text, "连接池") || strings.Contains(d.Text, "追踪号") {
		t.Fatal("disclosure", err, d)
	}
	m.Chat = "other"
	m.ID = "msg3"
	if err = s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err = s.processBot(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unbound room", err)
	}
}
func TestSmartWindowAndPrivateRetry(t *testing.T) {
	f, _ := investigationFixture(t)
	ctx := t.Context()
	s := f.server
	testSmart(t, f, "prod")
	p := identity.Principal{Subject: "admin", Provider: "local"}
	for n := range 21 {
		k := fmt.Sprintf("other-%02d", n)
		_, err := f.db.DB.Exec(`INSERT INTO diagnostic_webhook_alert(id,source_id,started,updated,state,document) SELECT ?,'hook',100,100,'firing',json_set(document,'$.id',?) FROM diagnostic_webhook_alert WHERE id='alert'`, k, k)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.startIncoming(ctx, p, "prod", "ops", "alert", "bot-one", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.resolveIncoming(ctx, p, "prod", "ops", "Gateway", true); !errors.Is(err, ErrConflict) {
		t.Fatal("ambiguous", err)
	}
	if _, err := s.resolveIncoming(ctx, p, "prod", "other", "alert", false); !errors.Is(err, ErrNotFound) {
		t.Fatal("scope", err)
	}
}
func TestBotReviewProjection(t *testing.T) {
	x := investigationView{comparison: &RCAComparison{Candidates: []RCACandidate{{RCAOption: RCAOption{Title: "not approved"}}}, Review: &RCAReview{Decision: "return"}}}
	if strings.Contains(x.text(), "not approved") || !strings.Contains(x.text(), "退回") {
		t.Fatal(x.text())
	}
}
func TestBotTransportLocal(t *testing.T) {
	f, _ := investigationFixture(t)
	s := f.server
	m := testSmart(t, f, "prod")
	m.Quote.Text.Content = "Gateway"
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	received := make(chan string, 1)
	srv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		sub, err := receiveFrame(ws)
		if err != nil || sub.Cmd != "aibot_subscribe" {
			return
		}
		ack := func(id string) {
			websocket.JSON.Send(ws, map[string]any{"headers": map[string]string{"req_id": id}, "errcode": 0})
		}
		ack(sub.Headers.ID)
		if sendFrame(ws, "aibot_msg_callback", "callback", m) != nil {
			return
		}
		msg, err := receiveFrame(ws)
		if err != nil || msg.Cmd != "aibot_send_msg" {
			return
		}
		ack(msg.Headers.ID)
		received <- string(msg.Body)
	}))
	defer srv.Close()
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	go s.workBot(ctx)
	go s.serveBot(ctx, ws)
	select {
	case body := <-received:
		if !strings.Contains(body, "已受理") || !strings.Contains(body, `"chatid":"room"`) {
			t.Fatal(body)
		}
	case <-ctx.Done():
		t.Fatal("no reply")
	}
}

func TestBotDeliveryRecovery(t *testing.T) {
	f, _ := investigationFixture(t)
	s, ctx := f.server, t.Context()
	m := testSmart(t, f, "prod")
	m.Quote = nil
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.nextBotReply(ctx)
	if err != nil || d.ID == "" {
		t.Fatal(err, d)
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_bot_outbox SET due=0"); err != nil {
		t.Fatal(err)
	}
	if err = s.cleanBot(ctx); err != nil {
		t.Fatal(err)
	}
	if again, err := s.nextBotReply(ctx); err != nil || again.ID != "" {
		t.Fatal("automatic replay", err)
	}
	f.enablePlatformAdmin()
	view := decoded[integrationStatus](t, f.request("GET", "/integration-status", "admin", "", "", ""), 200)
	if len(view.BotDeliveries) != 1 || view.BotDeliveries[0].State != "unknown" {
		t.Fatal(view)
	}
	path := "/bot-deliveries/" + d.ID + "/retry"
	for _, tc := range []struct {
		account, version string
		status           int
	}{{"viewer", `"1"`, 403}, {"admin", `"2"`, 409}, {"admin", `"1"`, 200}, {"admin", `"1"`, 409}} {
		if w := f.request("POST", path, tc.account, "", "", tc.version); w.Code != tc.status {
			t.Fatalf("%s expected %d got %d: %s", tc.account, tc.status, w.Code, w.Body)
		}
	}
	d2, err := s.nextBotReply(ctx)
	if err != nil || d.ID != d2.ID || d.Attempt == d2.Attempt || d2.Tries != 2 {
		t.Fatal("bad replay", d2, err)
	}
	if err = s.finishBotReply(ctx, d, 0); err != nil {
		t.Fatal(err)
	}
	if err = s.finishBotReply(ctx, d2, 0); err != nil {
		t.Fatal(err)
	}
	if err = s.processBot(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = f.db.DB.Exec("UPDATE diagnostic_bot_inbox SET received=received-1900"); err != nil {
		t.Fatal(err)
	}
	if err = s.cleanBot(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = f.db.DB.QueryRow("SELECT length(payload) FROM diagnostic_bot_inbox").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestSmartInferenceCrash(t *testing.T) {
	f, _ := investigationFixture(t)
	s, ctx := f.server, t.Context()
	m := testSmart(t, f, "prod")
	m.Quote.Text.Content = "database timeout"
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.Model = func(context.Context, Incident, string, []byte) (string, error) {
		calls++
		return `{"judgment":"test"}`, nil
	}
	if _, err := f.db.DB.Exec("CREATE TRIGGER fail_outbox BEFORE INSERT ON diagnostic_bot_outbox BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.processBot(ctx); err == nil || calls != 1 {
		t.Fatal("expected commit failure", err, calls)
	}
	if _, err := f.db.DB.Exec("DROP TRIGGER fail_outbox; UPDATE diagnostic_bot_inbox SET due=0"); err != nil {
		t.Fatal(err)
	}
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.processLane(ctx, "progress"); err != nil {
		t.Fatal(err)
	}
	d, err := s.nextBotReply(ctx)
	if err != nil || calls != 1 || !strings.Contains(d.Text, "中断") {
		t.Fatal(d, calls, err)
	}
}

func TestBotLaneAndLimit(t *testing.T) {
	f, _ := investigationFixture(t)
	s, ctx := f.server, t.Context()
	m := testSmart(t, f, "prod")
	m.Quote.Text.Content = "Gateway"
	s.Model = func(context.Context, Incident, string, []byte) (string, error) {
		t.Fatal("unexpected call")
		return "", nil
	}
	s.CompareModel = s.Model
	for j := 0; j < 11; j++ {
		m.ID = fmt.Sprintf("msg-%02d", j)
		if err := s.acceptBot(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := f.db.DB.QueryRow("SELECT count(*) FROM diagnostic_bot_inbox").Scan(&count); err != nil || count != 10 {
		t.Fatal(count, err)
	}
	if err := s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.processInvestigationLane(ctx, botLane) {
		t.Fatal("no bot investigation")
	}
	if _, err := s.Store.claimLane(ctx, consoleLane); !errors.Is(err, ErrNotFound) {
		t.Fatal("unexpected job", err)
	}
	if _, err := s.Store.claimLane(ctx, botLane); err != nil {
		t.Fatal("missing bot job", err)
	}
	if _, err := s.Store.claimLane(ctx, botLane); !errors.Is(err, ErrNotFound) {
		t.Fatal("duplicate job", err)
	}
}

func TestBotSingleAndConflictingMessage(t *testing.T) {
	f, _ := investigationFixture(t)
	s, ctx := f.server, t.Context()
	m := testSmart(t, f, "prod")
	m.Type, m.Chat, m.Quote = "single", "", nil
	m.Text.Content = "帮助"
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	m.Type, m.Chat = "group", "room"
	if err := s.acceptBot(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.processBot(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.nextBotReply(ctx)
	if err != nil || d.To != "alice" {
		t.Fatal(d, err)
	}
	var n int
	if err = f.db.DB.QueryRow("SELECT COUNT(*) FROM operation_audit WHERE target LIKE '%binding_conflict%' AND result='拒绝'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
