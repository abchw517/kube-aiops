package incident

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

func TestChannelFanout(t *testing.T) {
	f, body := investigationFixture(t)
	s := f.server
	scope := Scope{"prod", "ops", "prod", "orders"}
	routes := map[string]channelRoute{}
	for _, channel := range []string{"sms", "voice", "dingtalk"} {
		r := channelRoute{Scope: scope, Channel: channel, Account: "AC" + strings.Repeat("a", 32), Secret: "fixture"}
		if r.paid() {
			r.From = "+12025550101"
			r.To = "+12025550102"
		}
		if !r.valid() {
			t.Fatal(channel)
		}
		routes[r.key()] = r
	}
	s.Store.channels = map[Scope]map[string]channelRoute{scope: routes}
	s.IngressScopeAllowed = func(context.Context, Scope) (bool, error) { return true, nil }
	seen := map[string]bool{}
	s.bridgeTransport = fakeWecom(func(r *http.Request) (*http.Response, error) {
		code, reply := 201, `{"sid":"demo","status":"queued"}`
		switch r.URL.Host {
		case "oapi.dingtalk.com":
			if r.URL.Query().Get("sign") == "" || r.URL.Query().Get("timestamp") == "" {
				t.Error("unsigned request")
			}
			seen["dingtalk"] = true
			code, reply = 200, `{"errcode":0}`
		case "api.twilio.com":
			if _, _, ok := r.BasicAuth(); !ok || r.FormValue("To") != "+12025550102" {
				t.Error("twilio envelope")
			}
			if r.FormValue("Twiml") != "" {
				seen["voice"] = true
				code = 500
			} else if r.FormValue("Body") != "" {
				seen["sms"] = true
			}
		default:
			t.Error("unknown host")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	x := decoded[investigation](t, f.request("POST", "/investigations", "admin", body, "alert-key", ""), 202)
	for range 4 {
		s.sendNext(t.Context())
	}
	rows, err := s.Store.deliveries(t.Context(), x.IncidentID)
	if err != nil || len(rows) != 4 || len(seen) != 3 {
		t.Fatal(rows, seen, err)
	}
	for _, d := range rows {
		if d.State != map[string]string{"local": "local", "dingtalk": "accepted", "sms": "accepted", "voice": "failed"}[d.Channel] {
			t.Fatal(d)
		}
	}
}
func TestSMTPProtocol(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	done := make(chan string, 1)
	go func() {
		defer server.Close()
		in := bufio.NewReader(server)
		io.WriteString(server, "220 hello\r\n")
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "EHLO"):
				io.WriteString(server, "250-localhost\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(line, "AUTH PLAIN"):
				io.WriteString(server, "235 authenticated\r\n")
			case strings.HasPrefix(line, "DATA"):
				io.WriteString(server, "354 data\r\n")
				var body strings.Builder
				for {
					l, e := in.ReadString('\n')
					if e != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					body.WriteString(l)
				}
				done <- body.String()
				io.WriteString(server, "250 ok\r\n")
				return
			default:
				io.WriteString(server, "250 ok\r\n")
			}
		}
	}()
	c, err := smtp.NewClient(client, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	r := channelRoute{Host: "localhost:465", From: "bot@example.org", To: "ops@example.org", Account: "user", Secret: "testpw"}
	if err = sendMail(c, r, "故障"); err != nil {
		t.Fatal(err)
	}
	if data := <-done; !strings.Contains(data, base64.StdEncoding.EncodeToString([]byte("故障"))) || strings.Contains(data, "testpw") {
		t.Fatal("body")
	}
}
