package incident

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"golang.org/x/net/websocket"
)

// Only the connection adapter knows the WeCom wire format. A response URL or
// a destination in user text must never become an outbound address.
type botContent struct {
	Kind string `json:"msgtype"`
	Text struct {
		Content string `json:"content"`
	} `json:"text"`
	Mixed struct {
		Items []botContent `json:"msg_item"`
	} `json:"mixed"`
}
type botMessage struct {
	botContent
	ID   string `json:"msgid"`
	Bot  string `json:"aibotid"`
	Chat string `json:"chatid"`
	Type string `json:"chattype"`
	From struct {
		User string `json:"userid"`
	} `json:"from"`
	Quote *botContent `json:"quote"`
}

func (c botContent) plain() string {
	switch c.Kind {
	case "text":
		return c.Text.Content
	case "mixed":
		var text string
		for _, item := range c.Mixed.Items {
			if item.Kind == "text" {
				text += item.Text.Content + "\n"
			}
		}
		return text
	}
	return ""
}

type botFrame struct {
	Cmd     string `json:"cmd"`
	Headers struct {
		ID string `json:"req_id"`
	} `json:"headers"`
	Body  json.RawMessage `json:"body"`
	Error *int            `json:"errcode"`
}

func sendFrame(ws *websocket.Conn, cmd, id string, body any) error {
	if err := ws.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return websocket.JSON.Send(ws, map[string]any{"cmd": cmd, "headers": map[string]string{"req_id": id}, "body": body})
}
func receiveFrame(ws *websocket.Conn) (botFrame, error) {
	var f botFrame
	if err := ws.SetReadDeadline(time.Now().Add(55 * time.Second)); err != nil {
		return f, err
	}
	err := websocket.JSON.Receive(ws, &f)
	return f, err
}

func (s *Server) runBot(ctx context.Context) {
	b := s.smart
	if b.Receive {
		go s.workBot(ctx)
	}
	backoff := time.Second
	for ctx.Err() == nil {
		cfg, err := websocket.NewConfig("wss://openws.work.weixin.qq.com", "https://work.weixin.qq.com")
		if err != nil {
			return
		}
		dial, cancel := context.WithTimeout(ctx, 10*time.Second)
		ws, err := cfg.DialContext(dial)
		cancel()
		if err == nil {
			start := time.Now()
			err = s.serveBot(ctx, ws)
			b.connected.Store(false)
			ws.Close()
			if time.Since(start) > time.Minute {
				backoff = time.Second
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("WeCom connection interrupted; retrying")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (s *Server) serveBot(ctx context.Context, ws *websocket.Conn) error {
	b := s.smart
	ws.MaxPayloadBytes = 128 << 10
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	sub := rand.Text()
	if err := sendFrame(ws, "aibot_subscribe", sub, map[string]string{"bot_id": b.ID, "secret": b.Secret}); err != nil {
		return err
	}
	f, err := receiveFrame(ws)
	if err != nil || f.Headers.ID != sub || f.Error == nil || *f.Error != 0 {
		return errors.New("subscription failed")
	}
	b.connected.Store(true)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	input := make(chan botFrame, 16)
	go func() {
		defer close(input)
		for {
			frame, e := receiveFrame(ws)
			if e != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case input <- frame:
			}
		}
	}()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	var pending botDelivery
	var until time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ping.C:
			if err := sendFrame(ws, "ping", rand.Text(), nil); err != nil {
				return err
			}
		case <-tick.C:
			if pending.ID != "" {
				if time.Now().After(until) {
					return context.DeadlineExceeded
				}
				continue
			}
			if !b.Send {
				continue
			}
			d, err := s.nextBotReply(ctx)
			if err != nil {
				slog.Warn("WeCom outbox unavailable")
				continue
			}
			if d.ID == "" {
				continue
			}
			pending = d
			until = time.Now().Add(10 * time.Second)
			if err := sendFrame(ws, "aibot_send_msg", d.Attempt, map[string]any{"chatid": d.To, "msgtype": "markdown", "markdown": map[string]string{"content": d.Text}}); err != nil {
				return err
			}
		case frame, ok := <-input:
			if !ok {
				return errors.New("connection lost")
			}
			if frame.Cmd == "aibot_event_callback" {
				var event struct {
					Event struct {
						Type string `json:"eventtype"`
					} `json:"event"`
				}
				if json.Unmarshal(frame.Body, &event) == nil && event.Event.Type == "disconnected_event" {
					return errors.New("disconnected")
				}
				continue
			}
			if frame.Cmd == "aibot_msg_callback" {
				var m botMessage
				if b.Receive && json.Unmarshal(frame.Body, &m) == nil {
					if err := s.acceptBot(ctx, m); err != nil {
						slog.Warn("WeCom receipt not persisted")
					}
				}
			} else if pending.ID != "" && frame.Headers.ID == pending.Attempt && frame.Error != nil {
				if err := s.finishBotReply(ctx, pending, *frame.Error); err != nil {
					return err
				}
				pending = botDelivery{}
			}
		}
	}
}
