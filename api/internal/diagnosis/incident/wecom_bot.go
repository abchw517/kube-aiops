package incident

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1" // WeCom callback signature specified by the platform.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const botSchema = `CREATE TABLE IF NOT EXISTS diagnostic_bot_message(id TEXT PRIMARY KEY, received INTEGER NOT NULL);`

type BotOperator func(context.Context, string) (identity.Principal, error)
type botBinding struct {
	User        string `json:"userId"`
	Account     string `json:"accountId"`
	Environment string `json:"environmentId"`
	Business    string `json:"businessId"`
}
type wecomBot struct {
	Corp     string       `json:"corpId"`
	Agent    string       `json:"agentId"`
	Token    string       `json:"token"`
	Encoding string       `json:"encodingAESKey"`
	Users    []botBinding `json:"users"`
	key      []byte
	bindings map[string]botBinding
	operator BotOperator
}

func (s *Server) LoadWeComBot(path string, resolve BotOperator) error {
	if path == "" {
		return nil
	}
	var b wecomBot
	if readConfig(path, &b) != nil || !validID(b.Corp) || !validID(b.Agent) || len(b.Token) < 8 || len(b.Users) == 0 || resolve == nil {
		return invalidConfig
	}
	key, err := base64.RawStdEncoding.DecodeString(b.Encoding)
	if err != nil || len(key) != 32 {
		return invalidConfig
	}
	b.bindings = map[string]botBinding{}
	for _, u := range b.Users {
		if !validID(u.User) || !validID(u.Account) || !validID(u.Environment) || !validID(u.Business) || b.bindings[u.User].User != "" {
			return invalidConfig
		}
		b.bindings[u.User] = u
	}
	b.key, b.operator = key, resolve
	s.bot = &b
	return nil
}
func (b *wecomBot) signature(stamp, nonce, data string) string {
	fields := []string{b.Token, stamp, nonce, data}
	slices.Sort(fields)
	return fmt.Sprintf("%x", sha1.Sum([]byte(strings.Join(fields, ""))))
}
func (b *wecomBot) encrypt(data []byte) (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw[:16]); err != nil {
		return "", err
	}
	binary.BigEndian.PutUint32(raw[16:], uint32(len(data)))
	raw = append(raw, data...)
	raw = append(raw, b.Corp...)
	pad := 32 - len(raw)%32
	raw = append(raw, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return "", err
	}
	cipher.NewCBCEncrypter(block, b.key[:16]).CryptBlocks(raw, raw)
	return base64.StdEncoding.EncodeToString(raw), nil
}
func (b *wecomBot) decrypt(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < 32 || len(raw)%32 != 0 {
		return nil, ErrForbidden
	}
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return nil, err
	}
	cipher.NewCBCDecrypter(block, b.key[:16]).CryptBlocks(raw, raw)
	pad := int(raw[len(raw)-1])
	if pad < 1 || pad > 32 || !bytes.Equal(raw[len(raw)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, ErrForbidden
	}
	size := len(raw) - pad - len(b.Corp) - 20
	if size < 0 || uint64(size) != uint64(binary.BigEndian.Uint32(raw[16:20])) || string(raw[20+size:len(raw)-pad]) != b.Corp {
		return nil, ErrForbidden
	}
	return raw[20 : 20+size], nil
}

type envelope struct {
	XMLName      xml.Name `xml:"xml"`
	Encrypt      string
	MsgSignature string
	TimeStamp    string
	Nonce        string
}
type botText struct {
	XMLName      xml.Name `xml:"xml"`
	ToUserName   string
	FromUserName string
	CreateTime   int64
	MsgType      string
	Content      string
	MsgId        string `xml:",omitempty"`
	AgentID      string `xml:",omitempty"`
	ChatId       string `xml:",omitempty"`
}

func (s *Server) handleBot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	b := s.bot
	deny := func() { http.Error(w, "invalid callback", 403) }
	q := r.URL.Query()
	stamp, nonce, data := q.Get("timestamp"), q.Get("nonce"), q.Get("echostr")
	now := time.Now().Unix()
	ts, err := strconv.ParseInt(stamp, 10, 64)
	if b == nil || err != nil || ts < now-300 || ts > now+300 || nonce == "" || len(nonce) > 128 {
		deny()
		return
	}
	if r.Method == "POST" {
		var outer envelope
		doc, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if e != nil || xml.Unmarshal(doc, &outer) != nil {
			deny()
			return
		}
		data = outer.Encrypt
	}
	if len(data) > 64<<10 || subtle.ConstantTimeCompare([]byte(b.signature(stamp, nonce, data)), []byte(q.Get("msg_signature"))) != 1 {
		deny()
		return
	}
	raw, err := b.decrypt(data)
	if err != nil {
		deny()
		return
	}
	if r.Method == "GET" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(raw)
		return
	}
	var msg botText
	if xml.Unmarshal(raw, &msg) != nil || msg.ToUserName != b.Corp || msg.AgentID != b.Agent || msg.ChatId != "" || msg.MsgType != "text" || !validID(msg.MsgId) || msg.CreateTime < now-300 || msg.CreateTime > now+300 {
		deny()
		return
	}
	reply := "尚未绑定有效的运维账号，请联系管理员。"
	ctx, cancel := context.WithTimeout(r.Context(), 3800*time.Millisecond)
	defer cancel()
	if u, ok := b.bindings[msg.FromUserName]; ok {
		actor, e := b.operator(ctx, u.Account)
		if e == nil {
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{b.Corp, b.Agent, u.User, msg.MsgId}, "\x00"))))
			var seen bool
			if err := s.Store.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM diagnostic_bot_message WHERE id=?)", key).Scan(&seen); err != nil {
				http.Error(w, "unavailable", 503)
				return
			}
			if seen {
				w.WriteHeader(200)
				return
			}
			parts := strings.Fields(msg.Content)
			reply = "发送「分析 告警ID」创建调查，或「进度 调查ID」查询当前结果。"
			if len(parts) == 2 && validID(parts[1]) {
				reply, e = s.BotQuery(ctx, actor, u.Environment, u.Business, parts[0], parts[1], key)
				if e != nil {
					reply = "无法处理。请核对账号权限、业务范围及活动告警 ID。"
				}
			}
			// Dedup only completed work. Concurrent attempts also share the transactional investigation key.
			if e == nil {
				result, err := s.Store.db.ExecContext(ctx, "INSERT OR IGNORE INTO diagnostic_bot_message VALUES(?,?)", key, now)
				if err != nil {
					http.Error(w, "unavailable", 503)
					return
				}
				if n, _ := result.RowsAffected(); n == 0 {
					w.WriteHeader(200)
					return
				}
			}
		}
	}
	plain, _ := xml.Marshal(botText{ToUserName: msg.FromUserName, FromUserName: b.Corp, CreateTime: now, MsgType: "text", Content: reply})
	encrypted, e := b.encrypt(plain)
	if e != nil {
		http.Error(w, "unavailable", 503)
		return
	}
	stamp = strconv.FormatInt(now, 10)
	nonce = rand.Text()
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_ = xml.NewEncoder(w).Encode(envelope{Encrypt: encrypted, Nonce: nonce, TimeStamp: stamp, MsgSignature: b.signature(stamp, nonce, encrypted)})
}
