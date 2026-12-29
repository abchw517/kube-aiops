package incident

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type botDelivery struct {
	ID, Request, Attempt, To, Text, Version, Kind, Account string
	Tries                                                  int
}

// Resolve the audience and the latest revision immediately before transmission.
// Uncertain acknowledgements require reconciliation, never blind replay.
func (s *Server) nextBotReply(ctx context.Context) (botDelivery, error) {
	var d botDelivery
	var raw []byte
	var stage string
	now := time.Now().Unix()
	err := s.Store.db.QueryRowContext(ctx, `SELECT o.id,o.request,o.kind,o.attempts,i.payload,i.state
 FROM diagnostic_bot_outbox o JOIN diagnostic_bot_inbox i ON i.id=o.request
 WHERE i.bot=? AND o.state='pending' AND o.due<=? AND i.received>? ORDER BY o.due,o.rowid LIMIT 1`, s.smart.ID, now, now-1800).Scan(&d.ID, &d.Request, &d.Kind, &d.Tries, &raw, &stage)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	d.Attempt = rand.Text()
	d.Tries++
	status := "blocked"
	r, e := s.smart.open(d.Request, raw)
	if e == nil {
		d.Account = r.Account
		p, e := s.smart.actor(ctx, r.conversation)
		if e == nil {
			dest, visible := s.smart.audience(r.conversation)
			d.To = dest
			d.Text = r.Answer
			if d.Kind == "progress" {
				d.Text = "正在核对告警，结果将在本会话更新。"
				if stage != "queued" && stage != "analyzing" {
					d.Text = ""
				}
			}
			if r.TextResult {
				_, e = s.textScope(ctx, p, r.conversation)
			}
			if r.Investigation != "" {
				var result investigationView
				result, e = s.investigationResult(ctx, p, r.Environment, r.Business, r.Investigation)
				if errors.Is(e, ErrConflict) {
					return botDelivery{}, e
				}
				if e == nil {
					d.Version = result.version()
					if d.Kind == "accepted" {
						if stage == "waiting" && visible {
							d.Text = "已受理调查 " + result.ID + "，正在核对证据。"
						} else {
							d.Text = ""
						}
					} else if r.Answer == "" {
						d.Text = result.text()
					}
				}
			}
			if e == nil {
				status = "sending"
				if !visible {
					d.Text = "已收到请求。请由发起人登录诊断控制台查看。"
					if r.Investigation == "" {
						d.Text = "当前群仅接收通用提示。请由发起人通过已授权的私聊提交脱敏告警。"
					}
				}
				if (d.Kind == "accepted" && (!visible || stage != "waiting")) || (d.Kind == "progress" && !visible) {
					d.Text = ""
				}
				if d.Text == "" {
					status = "superseded"
				} else if visible {
					d.Text += "\n追踪号 " + d.Request[:12]
				}
			}
		}
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return botDelivery{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE diagnostic_bot_outbox SET attempt=?,attempts=?,state=?,due=?,version=? WHERE id=? AND state='pending' AND attempts=?", d.Attempt, d.Tries, status, now+30, d.Version, d.ID, d.Tries-1)
	if err != nil {
		return botDelivery{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return botDelivery{}, nil
	}
	if err = s.botAudit(ctx, tx, d.Request, d.Account, d.Kind+" · "+status+" · "+d.Version); err != nil {
		return botDelivery{}, err
	}
	if err = tx.Commit(); err != nil {
		return botDelivery{}, err
	}
	if status != "sending" {
		return botDelivery{}, nil
	}
	return d, nil
}
func (s *Server) finishBotReply(ctx context.Context, d botDelivery, code int) error {
	state := "accepted"
	if code != 0 {
		state = "failed"
		if d.Tries < 3 && (code == -1 || code == 45009) {
			state = "pending"
		}
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	due := time.Now().Unix()
	if state == "pending" {
		due += int64(d.Tries * 5)
	}
	res, err := tx.ExecContext(ctx, "UPDATE diagnostic_bot_outbox SET state=?,due=? WHERE id=? AND attempt=? AND state='sending'", state, due, d.ID, d.Attempt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err = s.botAudit(ctx, tx, d.Request, d.Account, fmt.Sprintf("%s · %s · attempt=%d code=%d · %s", d.Kind, state, d.Tries, code, d.Version)); err != nil {
		return err
	}
	return tx.Commit()
}
