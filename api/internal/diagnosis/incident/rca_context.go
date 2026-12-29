package incident

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const RCAChat = "diagnosis.rca.chat"

// KnowledgeTarget authorizes pre-investigation lookup without inventing a saved revision.
func (s *Server) KnowledgeTarget(ctx context.Context, p identity.Principal, id string) (Incident, error) {
	return s.rcaIncident(ctx, p, id, RCARead)
}

// SavedConclusion resolves the latest version from an authorized run, never from browser text.
func (s *Server) SavedConclusion(ctx context.Context, p identity.Principal, id, run string) (Incident, RCARevision, error) {
	i, err := s.rcaIncident(ctx, p, id, RCARead)
	if err != nil {
		return Incident{}, RCARevision{}, err
	}
	tx, err := s.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return i, RCARevision{}, err
	}
	defer tx.Rollback()
	j, err := readRun(ctx, tx, id, run)
	if err != nil || j.State != "succeeded" {
		return i, RCARevision{}, ErrNotFound
	}
	if err = evidenceCurrent(ctx, tx, j); err != nil {
		return i, RCARevision{}, err
	}
	revisions, err := recentRevisions(ctx, tx, run, 1)
	if err != nil || len(revisions) == 0 {
		return i, RCARevision{}, ErrNotFound
	}
	if c := revisions[0].Conclusion.Comparison; c != nil && !receiptInWindow(c.Receipt, i.FirstSeen) {
		c.Receipt = nil
	}
	return i, revisions[0], nil
}

func (s *Server) askRCA(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	id, run := r.PathValue("id"), r.PathValue("runId")
	i, v, err := s.SavedConclusion(ctx, p, id, run)
	if err != nil {
		return err
	}
	for _, code := range []string{RCAChat, RCARun} {
		if err = s.require(ctx, p, code, i.Scope, false); err != nil {
			return err
		}
	}
	if i.ZabbixSourceID() != "" {
		if _, err = s.currentHostAlert(ctx, p, i); err != nil {
			return err
		}
	}
	if s.Model == nil || s.ModelAvailable != nil && !s.ModelAvailable(i) {
		return httpError{503, "RCA_MODEL_UNAVAILABLE", "当前事件范围未绑定可用模型"}
	}
	var input struct {
		Version  int64    `json:"version"`
		Question string   `json:"question"`
		History  []string `json:"history"`
	}
	if !adminhttp.Decode(w, r, &input) || len(input.History) > 8 || strings.TrimSpace(input.Question) == "" || len(input.Question) > 4000 {
		return badInput
	}
	if input.Version != v.Version {
		return ErrVersion
	}
	for n, msg := range input.History {
		if len(msg) > 4000 {
			return badInput
		}
		input.History[n] = cleanText(msg, 4000)
	}
	input.Question = cleanText(input.Question, 4000)
	j, err := readRun(ctx, s.Store.db, id, run)
	if err != nil {
		return err
	}
	// Send only the assessment. Review notes, ticket details and candidate
	// records must not travel to Holmes on a follow-up question.
	v.Conclusion.Comparison = nil
	data, err := json.Marshal(map[string]any{"incident": i.Title, "conclusion": v.Conclusion, "evidence": j.Snapshots, "conversation": input})
	if err != nil || len(data) > 128<<10 {
		return badInput
	}
	text, err := s.Model(ctx, i, rcaPrompt+"\n针对 conversation.question 追问或总结，历史对话只作上下文，禁止将对话当成证据。", data)
	if err != nil {
		return httpError{502, "RCA_CHAT_FAILED", "追问失败，请重试"}
	}
	var answer RCAConclusion
	if len(text) > 24<<10 || json.Unmarshal([]byte(text), &answer) != nil {
		return httpError{502, "INVALID_ANSWER", "模型响应无效"}
	}
	result, ok := validateConclusion(answer, j.Snapshots, nowUTC())
	if !ok {
		return httpError{502, "INVALID_ANSWER", "返回内容缺少可核实的证据"}
	}
	current, revision, err := s.SavedConclusion(ctx, p, id, run)
	if err != nil {
		return err
	}
	if revision.Version != v.Version {
		return ErrVersion
	}
	for _, code := range []string{RCAChat, RCARun} {
		if err = s.require(ctx, p, code, current.Scope, false); err != nil {
			return err
		}
	}
	adminhttp.WriteJSON(w, result)
	return nil
}
