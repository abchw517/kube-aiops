package incident

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestExternalAndWeCom(t *testing.T) {
	f, body := investigationFixture(t)
	s := f.server
	p := identity.Principal{Subject: "admin", Provider: "local"}
	s.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	var in ExternalAlert
	json.Unmarshal([]byte(body), &in)
	in.RequestID = "request-1"
	if _, err := s.StartExternal(t.Context(), p, "prod", "wrong", in); err == nil {
		t.Fatal("scope")
	}
	file := filepath.Join(t.TempDir(), "bot")
	cfg := wecomBot{Corp: "corp", Agent: "9", Token: "test-token", Encoding: base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)), Users: []botBinding{{"user", "admin", "prod", "ops"}}}
	if err := os.WriteFile(file, []byte(requestJSON(t, cfg)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.LoadWeComBot(file, func(context.Context, string) (identity.Principal, error) { return p, nil }); err != nil {
		t.Fatal(err)
	}
	s.RegisterWebhookIngress(f.mux)
	now := time.Now().Unix()
	stamp := strconv.FormatInt(now, 10)
	b := s.bot
	send := func(id, cmd string, tampered bool) string {
		payload, _ := xml.Marshal(botText{ToUserName: "corp", FromUserName: "user", AgentID: "9", MsgType: "text", MsgId: id, CreateTime: now, Content: cmd})
		enc, e := b.encrypt(payload)
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := xml.Marshal(envelope{Encrypt: enc})
		sig := b.signature(stamp, "abc", enc)
		if tampered {
			sig = "invalid"
		}
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/webhooks/wecom?timestamp="+stamp+"&nonce=abc&msg_signature="+sig, bytes.NewReader(raw)))
		if tampered {
			if w.Code != 403 {
				t.Fatal("accepted unsigned")
			}
			return ""
		}
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w.Body.Len() == 0 {
			return ""
		}
		var out envelope
		if xml.Unmarshal(w.Body.Bytes(), &out) != nil || out.MsgSignature != b.signature(out.TimeStamp, out.Nonce, out.Encrypt) {
			t.Fatal("invalid signature")
		}
		text, err := b.decrypt(out.Encrypt)
		if err != nil {
			t.Fatal(err)
		}
		var m botText
		if xml.Unmarshal(text, &m) != nil || m.ToUserName != "user" {
			t.Fatal("invalid reply")
		}
		return m.Content
	}
	send("1", "分析 alert", true)
	if _, err := f.db.DB.Exec("CREATE TRIGGER fail_investigation BEFORE INSERT ON diagnostic_investigation BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if msg := send("1", "分析 alert", false); !strings.Contains(msg, "无法处理") {
		t.Fatal(msg)
	}
	if _, err := f.db.DB.Exec("DROP TRIGGER fail_investigation"); err != nil {
		t.Fatal(err)
	}
	answer := send("1", "分析 alert", false)
	if !strings.Contains(answer, "已受理") || send("1", "分析 alert", false) != "" {
		t.Fatal(answer)
	}
	result, e := s.StartExternal(t.Context(), p, "prod", "ops", in)
	if e != nil {
		t.Fatal(e)
	}
	job := result.(investigation)
	if !job.Reused || !strings.Contains(answer, job.ID) || !strings.Contains(send("2", "进度 "+job.ID, false), "pending") {
		t.Fatal(job)
	}
}

func TestBotSummary(t *testing.T) {
	result := botSummary("已完成", []RCACandidate{{ID: "one", RCAOption: RCAOption{Title: "连接池等待", Steps: "private", Verify: "核对排队时间"}}, {ID: "other", RCAOption: RCAOption{Title: "unexpected"}}}, map[string]int{"one": 87})
	if strings.Contains(result, "private") || strings.Contains(result, "unexpected") || !strings.Contains(result, "87 分") || !strings.Contains(result, "核对排队时间") {
		t.Fatal(result)
	}
}
