package incident

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
)

type botRoom struct {
	Chat        string `json:"chatId"`
	Environment string `json:"environmentId"`
	Business    string `json:"businessId"`
	// Explicit, expiring attestation for a managed group. Never infer audience
	// visibility from the sender's privileges.
	SummaryUntil time.Time `json:"summaryUntil,omitempty"`
}
type smartBot struct {
	ID         string       `json:"botId"`
	Secret     string       `json:"secret"`
	StorageKey string       `json:"storageKey"`
	Receive    bool         `json:"receive"`
	Send       bool         `json:"send"`
	Users      []botBinding `json:"users"`
	Rooms      []botRoom    `json:"rooms"`
	TextScopes []Scope      `json:"textScopes"`
	users      map[string]botBinding
	rooms      map[string]botRoom
	operator   BotOperator
	box        cipher.AEAD
	connected  atomic.Bool
}

func (s *Server) LoadSmartBot(path string, resolve BotOperator) error {
	if path == "" {
		return nil
	}
	b := new(smartBot)
	if readConfig(path, b) != nil || resolve == nil || !validID(b.ID) || len(b.Secret) < 8 || len(b.Users) == 0 {
		return invalidConfig
	}
	key, err := base64.StdEncoding.DecodeString(b.StorageKey)
	if err != nil || len(key) != 32 {
		return invalidConfig
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return invalidConfig
	}
	b.box, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return invalidConfig
	}
	b.StorageKey = ""
	b.users = map[string]botBinding{}
	b.rooms = map[string]botRoom{}
	for _, u := range b.Users {
		if !validID(u.User) || !validID(u.Account) || !validID(u.Environment) || !validID(u.Business) || b.users[u.User].User != "" {
			return invalidConfig
		}
		b.users[u.User] = u
	}
	for _, r := range b.Rooms {
		if !validID(r.Chat) || !validID(r.Environment) || !validID(r.Business) || b.rooms[r.Chat].Chat != "" {
			return invalidConfig
		}
		b.rooms[r.Chat] = r
	}
	seen := map[[2]string]bool{}
	for _, sc := range b.TextScopes {
		pair := [2]string{sc.EnvironmentID, sc.BusinessID}
		if !fullScope(sc) || sc.Validate() != nil || seen[pair] {
			return invalidConfig
		}
		seen[pair] = true
	}
	b.operator = resolve
	s.smart = b
	return nil
}

type conversation struct {
	User, Chat, Account, Environment, Business string
}
type botRequest struct {
	conversation
	Body, Quote, Investigation, Answer string
	TextResult                         bool
}

func (b *smartBot) bind(m botMessage) (conversation, bool) {
	u, ok := b.users[m.From.User]
	if !ok || m.Bot != b.ID || !validID(m.ID) {
		return conversation{}, false
	}
	c := conversation{u.User, m.Chat, u.Account, u.Environment, u.Business}
	switch m.Type {
	case "single":
		return c, m.Chat == ""
	case "group":
		r, ok := b.rooms[m.Chat]
		return c, ok && r.Business == u.Business && r.Environment == u.Environment
	}
	return c, false
}
func (b *smartBot) actor(ctx context.Context, c conversation) (identity.Principal, error) {
	u, ok := b.users[c.User]
	if !ok || u.Account != c.Account || u.Business != c.Business || u.Environment != c.Environment {
		return identity.Principal{}, ErrForbidden
	}
	if c.Chat != "" {
		r, ok := b.rooms[c.Chat]
		if !ok || r.Business != c.Business || r.Environment != c.Environment {
			return identity.Principal{}, ErrForbidden
		}
	}
	return b.operator(ctx, u.Account)
}
func (b *smartBot) audience(c conversation) (string, bool) {
	if c.Chat == "" {
		return c.User, true
	}
	return c.Chat, b.rooms[c.Chat].SummaryUntil.After(nowUTC())
}

func botHash(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))
}
func (b *smartBot) seal(id string, r botRequest) ([]byte, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return b.box.Seal(nil, nil, raw, []byte(b.ID+"|"+id)), nil
}
func (b *smartBot) open(id string, raw []byte) (botRequest, error) {
	var r botRequest
	data, err := b.box.Open(nil, nil, raw, []byte(b.ID+"|"+id))
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(data, &r)
	return r, err
}

var botSensitive = regexp.MustCompile("(?i)((?:jdbc:|[a-z]+://)\\S+|[[:alnum:]._-]+@[[:alnum:].-]+|(?:[0-9]{1,3}\\.){3}[0-9]{1,3}|1[3-9][0-9]{9}|(?:token|密码|密钥|cookie|password|secret|authorization)\\s*[:=]\\s*[^\\s]+)")

func botClean(text string, n int) string {
	return sanitizer.WikiText(botSensitive.ReplaceAllString(sanitizer.WikiText(text, 8192), "[已隐藏]"), n)
}

var botMentions = regexp.MustCompile("^\\s*@[^\\s\\x{2005}]+[\\s\\x{2005}]*")

func botTextInput(m botMessage) (string, string) {
	body := strings.TrimSpace(m.plain())
	if m.Type == "group" {
		body = botMentions.ReplaceAllString(body, "")
	}
	quote := ""
	if m.Quote != nil {
		quote = m.Quote.plain()
	}
	return strings.TrimSpace(botClean(body, 4096)), strings.TrimSpace(botClean(quote, 4096))
}

// Only preselected, non-sensitive features enter the text-only model path.
// The chat user cannot choose a deployment, tool, URL or model destination.
var symptoms = []struct {
	label string
	match *regexp.Regexp
}{
	{"数据库连接等待超时", regexp.MustCompile("(?i)(数据库连接超时|GetConnectionTimeoutException|connection is not available|connection pool)")},
	{"数据库慢查询或锁等待", regexp.MustCompile("(?i)慢查询|slow query|lock wait|deadlock|死锁")},
	{"Redis 异常", regexp.MustCompile("(?i)redis|jedis|lettuce")},
	{"消息队列异常", regexp.MustCompile("(?i)rabbitmq|kafka|消息队列")},
	{"网络连接异常", regexp.MustCompile("(?i)connection (refused|reset)|no route to host|dns|网络")},
	{"容器启动异常", regexp.MustCompile("(?i)CrashLoopBackOff|ImagePullBackOff|容器重启")},
	{"CPU 使用率异常", regexp.MustCompile("(?i)cpu")},
	{"内存压力", regexp.MustCompile("(?i)内存|OutOfMemory|oomkill|memory")},
	{"磁盘异常", regexp.MustCompile("(?i)磁盘|disk")},
	{"连接超时", regexp.MustCompile("(?i)timeout|超时")},
	{"服务不可用", regexp.MustCompile("(?i)503|502|unavailable|不可用")},
	{"异常日志", regexp.MustCompile("(?i)exception|error|异常|告警")},
}

func (s *Server) textScope(ctx context.Context, p identity.Principal, c conversation) (Scope, error) {
	for _, sc := range s.smart.TextScopes {
		if sc.EnvironmentID == c.Environment && sc.BusinessID == c.Business {
			if s.IngressScopeAllowed == nil {
				return Scope{}, ErrForbidden
			}
			ok, err := s.IngressScopeAllowed(ctx, sc)
			if err != nil || !ok {
				return Scope{}, ErrForbidden
			}
			if err := s.investigationAccess(ctx, p, sc, false); err != nil {
				return Scope{}, err
			}
			return sc, nil
		}
	}
	return Scope{}, ErrForbidden
}
func (s *Server) textAssessment(ctx context.Context, p identity.Principal, r botRequest) string {
	const unavailable = "未进行 AI 分析。请提供平台告警编号，或在控制台核对文本分析授权与模型绑定。"
	sc, err := s.textScope(ctx, p, r.conversation)
	if err != nil || s.Model == nil {
		return unavailable
	}
	labels := []string{}
	for _, v := range symptoms {
		if v.match.MatchString(r.Body + "\n" + r.Quote) {
			labels = append(labels, v.label)
		}
	}
	if len(labels) == 0 {
		return "未找到可识别的告警。请粘贴脱敏异常类型、发生时间或平台告警编号。"
	}
	i := Incident{Scope: sc, Source: "manual"}
	if s.ModelAvailable != nil && !s.ModelAvailable(i) {
		return unavailable
	}
	data, _ := json.Marshal(map[string]any{"reportedSymptoms": labels, "evidence": []string{}})
	modelCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	answer, err := s.Model(modelCtx, i, rcaPrompt+" 仅据用户上报的症状做初判，无现场证据。不要调用工具或宣称已验证。", data)
	var out RCAConclusion
	if err != nil || len(answer) > 64<<10 || json.Unmarshal([]byte(answer), &out) != nil || strings.TrimSpace(out.Judgment) == "" {
		return unavailable
	}
	return "文本初判 · 未关联现场证据\n" + safeLine(out.Judgment, 240) + "\n待核对　" + safeLine(out.Gaps, 150) + "\n只读建议　" + safeLine(out.Next, 180)
}

var unsafeReply = regexp.MustCompile("(?i)(https?://|jdbc:|select .*from|insert into|exception at|stacktrace|kubectl|curl |sudo |drop |delete |update .*set |alter table|rm -|重启|扩容|回滚|执行命令|密码|密钥|@|`)")

func safeLine(v string, n int) string {
	if unsafeReply.MatchString(v) {
		return "请在控制台核对证据和操作风险。"
	}
	return strings.Join(strings.Fields(strings.NewReplacer("<", "＜", ">", "＞", "[", "【", "]", "】", "*", "＊").Replace(botClean(v, n))), " ")
}
