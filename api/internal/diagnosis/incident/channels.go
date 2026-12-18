package incident

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type channelRoute struct {
	Scope   Scope  `json:"scope"`
	Channel string `json:"channel"`
	Account string `json:"account"`
	Secret  string `json:"secret"`
	Host    string `json:"host,omitempty"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
}

func (r channelRoute) key() string {
	data, _ := json.Marshal(r)
	return fmt.Sprintf("%s:%x", r.Channel, sha256.Sum256(data))
}
func routeChannel(key string) string {
	if key == "" {
		return "local"
	}
	ch, _, ok := strings.Cut(key, ":")
	if !ok {
		return "wecom"
	}
	return ch
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
var twilioSID = regexp.MustCompile(`^AC[0-9a-fA-F]{32}$`)

func (r channelRoute) valid() bool {
	if !fullScope(r.Scope) || r.Account == "" || r.Secret == "" || strings.ContainsAny(r.Secret+r.Account+r.Host+r.From+r.To, "\r\n\x00") {
		return false
	}
	switch r.Channel {
	case "dingtalk":
		return r.Host == "" && r.From == "" && r.To == ""
	case "email":
		host, port, err := net.SplitHostPort(r.Host)
		from, e := mail.ParseAddress(r.From)
		to, f := mail.ParseAddress(r.To)
		return err == nil && host != "" && port != "" && e == nil && f == nil && from.Address == r.From && to.Address == r.To
	case "sms", "voice":
		return r.Host == "" && e164.MatchString(r.From) && e164.MatchString(r.To) && twilioSID.MatchString(r.Account)
	}
	return false
}
func (s *Server) LoadChannels(file string) error {
	if file == "" {
		return nil
	}
	var routes []channelRoute
	if readConfig(file, &routes) != nil || len(routes) > 512 {
		return invalidConfig
	}
	active := map[Scope]map[string]channelRoute{}
	for _, r := range routes {
		if !r.valid() {
			return invalidConfig
		}
		if active[r.Scope] == nil {
			active[r.Scope] = map[string]channelRoute{}
		}
		for _, other := range active[r.Scope] {
			if other.Channel == r.Channel {
				return invalidConfig
			}
		}
		active[r.Scope][r.key()] = r
	}
	s.Store.channels = active
	return nil
}
func (r channelRoute) paid() bool { return r.Channel == "sms" || r.Channel == "voice" }
func (r channelRoute) send(ctx context.Context, transport http.RoundTripper, msg string) bool {
	if !r.valid() {
		return false
	}
	switch r.Channel {
	case "email":
		return r.email(ctx, msg) == nil
	case "dingtalk":
		stamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
		mac := hmac.New(sha256.New, []byte(r.Secret))
		mac.Write([]byte(stamp + "\n" + r.Secret))
		q := url.Values{"access_token": {r.Account}, "timestamp": {stamp}, "sign": {base64.StdEncoding.EncodeToString(mac.Sum(nil))}}
		return wecomRoute{Endpoint: "https://oapi.dingtalk.com/robot/send?" + q.Encode()}.send(ctx, transport, msg)
	case "sms", "voice":
		endpoint := "Messages"
		body := url.Values{"From": {r.From}, "To": {r.To}}
		if r.Channel == "sms" {
			body.Set("Body", msg)
		} else {
			endpoint = "Calls"
			body.Set("Twiml", `<Response><Say language="zh-CN">运维平台收到一级故障，请登录控制台核查。</Say></Response>`)
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "https://api.twilio.com/2010-04-01/Accounts/"+r.Account+"/"+endpoint+".json", strings.NewReader(body.Encode()))
		if err != nil {
			return false
		}
		req.SetBasicAuth(r.Account, r.Secret)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := (&http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: noRedirect}).Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 16385))
		var response struct {
			SID    string
			Status string
		}
		return res.StatusCode == 201 && err == nil && len(b) <= 16384 && json.Unmarshal(b, &response) == nil && response.SID != "" && response.Status != "" && response.Status != "failed" && response.Status != "undelivered" && response.Status != "canceled"
	}
	return false
}
func (r channelRoute) email(ctx context.Context, msg string) error {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		return err
	}
	d := tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}, NetDialer: &net.Dialer{Timeout: 4 * time.Second}}
	conn, err := d.DialContext(ctx, "tcp", r.Host)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	return sendMail(c, r, msg)
}
func sendMail(c *smtp.Client, r channelRoute, msg string) error {
	host, _, _ := net.SplitHostPort(r.Host)
	if yes, _ := c.Extension("AUTH"); !yes {
		return errors.New("SMTP AUTH unavailable")
	}
	if err := c.Auth(smtp.PlainAuth("", r.Account, r.Secret, host)); err != nil {
		return err
	}
	if err := c.Mail(r.From); err != nil {
		return err
	}
	if err := c.Rcpt(r.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: kube-aiops incident\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", r.From, r.To, time.Now().Format(time.RFC1123Z), base64.StdEncoding.EncodeToString([]byte(msg))); err != nil {
		return err
	}
	return w.Close()
}
