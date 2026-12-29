package incident

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

const smartSchema = `
CREATE TABLE IF NOT EXISTS diagnostic_bot_origin(incident_id TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS diagnostic_bot_inbox(
 id TEXT PRIMARY KEY,bot TEXT NOT NULL,owner TEXT NOT NULL,room TEXT NOT NULL,business TEXT NOT NULL,
 payload BLOB NOT NULL,state TEXT NOT NULL,received INTEGER NOT NULL,due INTEGER NOT NULL,attempts INTEGER NOT NULL DEFAULT 0,
 investigation TEXT NOT NULL DEFAULT '',lease TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS bot_due ON diagnostic_bot_inbox(bot,state,due);
CREATE INDEX IF NOT EXISTS bot_age ON diagnostic_bot_inbox(received);
CREATE TABLE IF NOT EXISTS diagnostic_bot_outbox(
 id TEXT PRIMARY KEY,request TEXT NOT NULL,kind TEXT NOT NULL,state TEXT NOT NULL,due INTEGER NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0,attempt TEXT NOT NULL DEFAULT '',version TEXT NOT NULL DEFAULT '',
 UNIQUE(request,kind));
CREATE INDEX IF NOT EXISTS bot_delivery_due ON diagnostic_bot_outbox(state,due);
CREATE INDEX IF NOT EXISTS bot_message_age ON diagnostic_bot_message(received);
`

type botWork struct {
	id, lease, stage string
	request          botRequest
	attempts         int
}

func (s *Server) botAudit(ctx context.Context, tx *sql.Tx, id, actor, phase string) error {
	if s.Store.audit == nil {
		return nil
	}
	if actor == "" {
		actor = "system"
	}
	return s.Store.audit(ctx, tx, actor, "bot_event", "trace="+id+" · bot="+botHash(s.smart.ID)[:12]+" · policy=v1 · "+phase)
}
func (s *Server) acceptBot(ctx context.Context, m botMessage) error {
	b := s.smart
	id := botHash(b.ID, m.ID)
	c, ok := b.bind(m)
	if !ok {
		return s.Store.auditAttempt(ctx, "wecom", "bot_denied", "trace="+id+" · binding")
	}
	r := botRequest{conversation: c}
	r.Body, r.Quote = botTextInput(m)
	if len(m.plain()) > 4096 || m.Quote != nil && len(m.Quote.plain()) > 4096 {
		r.Body = ""
		r.Quote = ""
	}
	raw, err := b.seal(id, r)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner, room, biz := botHash(c.User, c.Account), botHash(c.Chat), botHash(c.Environment, c.Business)
	if c.Chat == "" {
		room = botHash("private", c.User)
	}
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO diagnostic_bot_inbox(id,bot,owner,room,business,payload,state,received,due)
 SELECT ?,?,?,?,?,?,'queued',?,? WHERE
 (SELECT count(*) FROM diagnostic_bot_inbox WHERE bot=? AND received>? AND owner=?)<10 AND
 (SELECT count(*) FROM diagnostic_bot_inbox WHERE bot=? AND received>? AND room=?)<40 AND
 (SELECT count(*) FROM diagnostic_bot_inbox WHERE bot=? AND received>? AND business=?)<80 AND
 (SELECT count(*) FROM diagnostic_bot_inbox WHERE bot=? AND received>?)<120`, id, b.ID, owner, room, biz, raw, now, now, b.ID, now-60, owner, b.ID, now-60, room, b.ID, now-60, biz, b.ID, now-60)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	phase := "received"
	if n == 0 {
		var same bool
		err = tx.QueryRowContext(ctx, "SELECT owner=? AND room=? AND business=? FROM diagnostic_bot_inbox WHERE id=?", owner, room, biz, id).Scan(&same)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			phase = "rate_limited"
		case err != nil:
			return err
		case !same:
			phase = "binding_conflict"
		default:
			phase = "duplicate"
		}
	}
	if n == 1 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO diagnostic_bot_outbox(id,request,kind,state,due) VALUES(?,?,'progress','pending',?)`, rand.Text(), id, now+3); err != nil {
			return err
		}
	}
	if err = s.botAudit(ctx, tx, id, c.Account, phase+" · room="+room[:12]+" · scope="+biz[:12]); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) claimBot(ctx context.Context, lane string) (botWork, error) {
	var w botWork
	var raw []byte
	now := time.Now().Unix()
	// Keep idle polls read-only. Disjoint lanes keep slow inference off the progress path.
	filter := "state IN ('queued','waiting','analyzing')"
	switch lane {
	case "input":
		filter = "state='queued'"
	case "progress":
		filter = "state IN ('waiting','analyzing')"
	}
	var id string
	err := s.Store.db.QueryRowContext(ctx, "SELECT id FROM diagnostic_bot_inbox WHERE bot=? AND "+filter+" AND due<=? AND received>? ORDER BY due,received LIMIT 1", s.smart.ID, now, now-1800).Scan(&id)
	if err != nil {
		return w, err
	}
	w.lease = rand.Text()
	err = s.Store.db.QueryRowContext(ctx, `UPDATE diagnostic_bot_inbox SET lease=?,due=?,attempts=attempts+1
 WHERE id=? AND due<=? AND `+filter+` RETURNING id,state,payload,attempts`, w.lease, now+90, id, now).Scan(&w.id, &w.stage, &raw, &w.attempts)
	if err != nil {
		return w, err
	}
	w.request, err = s.smart.open(w.id, raw)
	if err != nil {
		return w, s.rejectBot(ctx, w, "unreadable")
	}
	return w, nil
}
func (s *Server) rejectBot(ctx context.Context, w botWork, reason string) error {
	if err := s.setBot(ctx, w, "blocked", reason, "", 0); err != nil {
		return err
	}
	return sql.ErrNoRows
}

// Commit the subscription, reply intent and audit together. Defer all network I/O.
func (s *Server) setBot(ctx context.Context, w botWork, state, reason, reply string, delay int64) error {
	now := time.Now().Unix()
	r := w.request
	if state != "queued" {
		r.Body = ""
		r.Quote = ""
	}
	raw, err := s.smart.seal(w.id, r)
	if err != nil {
		return err
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE diagnostic_bot_inbox SET state=?,payload=?,due=?,lease='',investigation=? WHERE id=? AND lease=?`, state, raw, now+delay, r.Investigation, w.id, w.lease)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return ErrConflict
	}
	if reply != "" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM diagnostic_bot_outbox WHERE request=? AND kind='progress' AND state='pending' AND attempts=0", w.id); err != nil {
			return err
		}
	}
	if reply != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO diagnostic_bot_outbox(id,request,kind,state,due) VALUES(?,?,?,'pending',?) ON CONFLICT(request,kind) DO NOTHING`, rand.Text(), w.id, reply, now); err != nil {
			return err
		}
	}
	if reason != "" {
		if err = s.botAudit(ctx, tx, w.id, r.Account, reason+" · investigation="+r.Investigation); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Server) processBot(ctx context.Context) error {
	return s.processLane(ctx, "")
}
func (s *Server) processLane(ctx context.Context, lane string) error {
	w, err := s.claimBot(ctx, lane)
	if err != nil {
		return err
	}
	r := &w.request
	p, err := s.smart.actor(ctx, r.conversation)
	if err != nil {
		return s.rejectBot(ctx, w, "access_changed")
	}
	finish := func(reason, answer string) error {
		r.Answer = answer
		return s.setBot(ctx, w, "done", reason, "final", 0)
	}
	if w.stage == "analyzing" {
		return finish("inference_unknown", "上次文本分析中断，未自动重复调用模型。请核对后重新提交。")
	}
	if w.stage == "waiting" {
		state, err := s.investigationResult(ctx, p, r.Environment, r.Business, r.Investigation)
		if err != nil {
			if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) {
				return s.rejectBot(ctx, w, "access_changed")
			}
			return s.setBot(ctx, w, "waiting", "lookup_retry", "", 10)
		}
		if !state.pending() {
			return finish("terminal · "+state.version(), "")
		}
		if w.attempts > 90 {
			return finish("delayed", "任务仍在排队，请登录诊断控制台查看进度。")
		}
		return s.setBot(ctx, w, "waiting", "", "", min(10, int64(w.attempts+1)))
	}
	fields := strings.Fields(r.Body)
	if len(fields) == 2 && fields[0] == "进度" && validID(fields[1]) {
		r.Investigation = fields[1]
		if _, err = s.investigationResult(ctx, p, r.Environment, r.Business, r.Investigation); err != nil {
			return s.rejectBot(ctx, w, "denied")
		}
		return finish("progress", "")
	}
	input := r.Quote
	if input == "" {
		input = r.Body
	}
	if input == "" {
		return finish("input_required", "请引用一条文本告警或粘贴脱敏日志（最多 4096 字节）。暂不读取图片和文件。")
	}
	byTitle := true
	if len(fields) == 2 && fields[0] == "分析" && validID(fields[1]) {
		input = fields[1]
		byTitle = false
		if r.Quote == "" && !strings.Contains(input, ":") {
			for _, symptom := range symptoms {
				if symptom.match.MatchString(input) {
					byTitle = true
					break
				}
			}
		}
	} else if numbers := eventNumber.FindAllStringSubmatch(input, -1); len(numbers) > 1 {
		return finish("ambiguous", "请一次只引用一条告警，并提供来源和编号。")
	} else if len(numbers) == 1 {
		input = "zabbix::" + numbers[0][1]
		byTitle = false
	}
	x, err := s.startIncoming(ctx, p, r.Environment, r.Business, input, w.id, byTitle)
	switch {
	case err == nil:
		r.Investigation = x.ID
		return s.setBot(ctx, w, "waiting", "subscribed", "accepted", 1)
	case errors.Is(err, ErrConflict):
		return finish("clarify", "无法唯一定位，请发送「分析 来源:数据源ID:告警ID」，例如「分析 zabbix:src:237」。")
	case errors.Is(err, ErrNotFound) && byTitle:
		// An interrupted model call has an unknown outcome. Fence before calling it.
		res, e := s.Store.db.ExecContext(ctx, "UPDATE diagnostic_bot_inbox SET state='analyzing' WHERE id=? AND lease=? AND state='queued'", w.id, w.lease)
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return ErrConflict
		}
		start := time.Now()
		answer := s.textAssessment(ctx, p, *r)
		r.TextResult = strings.HasPrefix(answer, "文本初判")
		phase := "no_analysis"
		if r.TextResult {
			phase = "text_only"
		}
		return finish(phase+" · route=incident · tools=none · ms="+strconv.FormatInt(time.Since(start).Milliseconds(), 10), answer)
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrNotFound), errors.Is(err, badInput):
		return finish("not_available", "无法定位有权调查的活动告警，请核对来源、编号或账号权限。")
	case w.attempts >= 3:
		return finish("unavailable", "暂时无法创建调查，请在诊断控制台核对。")
	default:
		return s.setBot(ctx, w, "queued", "retry", "", int64(w.attempts*2))
	}
}

func (s *Server) workBot(ctx context.Context) {
	go s.workLane(ctx, "progress")
	s.workLane(ctx, "input")
}
func (s *Server) workLane(ctx context.Context, lane string) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			work, cancel := context.WithTimeout(ctx, time.Minute)
			err := s.processLane(work, lane)
			cancel()
			if err != nil && !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
				slog.Warn("WeCom work deferred")
			}
		}
	}
}

func (s *Server) cleanBot(ctx context.Context) error {
	now := time.Now().Unix()
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `UPDATE diagnostic_bot_outbox SET state=CASE WHEN state='sending' THEN 'unknown' ELSE 'expired' END
 WHERE (state='sending' AND due<?) OR (state='pending' AND request IN (SELECT id FROM diagnostic_bot_inbox WHERE received<?))
 RETURNING request,state,kind`, now, now-1800)
	if err != nil {
		return err
	}
	var changes [][3]string
	for rows.Next() {
		var v [3]string
		if err = rows.Scan(&v[0], &v[1], &v[2]); err != nil {
			rows.Close()
			return err
		}
		changes = append(changes, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range changes {
		if err = s.botAudit(ctx, tx, v[0], "system", v[2]+" · "+v[1]); err != nil {
			return err
		}
	}
	for _, q := range []struct {
		sql string
		age int64
	}{
		{"DELETE FROM diagnostic_bot_message WHERE id IN (SELECT id FROM diagnostic_bot_message WHERE received<? LIMIT 500)", 900},
		{"UPDATE diagnostic_bot_inbox SET state='expired',payload=x'' WHERE received<? AND length(payload)>0", 1800},
		{"DELETE FROM diagnostic_bot_outbox WHERE request IN (SELECT id FROM diagnostic_bot_inbox WHERE received<? ORDER BY received LIMIT 500)", 86400},
		{"DELETE FROM diagnostic_bot_inbox WHERE id IN (SELECT id FROM diagnostic_bot_inbox WHERE received<? ORDER BY received LIMIT 500)", 86400},
	} {
		if _, err = tx.ExecContext(ctx, q.sql, now-q.age); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Server) sweepBot(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.cleanBot(ctx); err != nil {
				slog.Warn("WeCom housekeeping delayed")
			}
		}
	}
}
