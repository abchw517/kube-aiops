package incident

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

const RCAReviewPermission = "diagnosis.rca.review"

type RCAReview struct {
	Decision    string    `json:"decision"`
	CandidateID string    `json:"candidateId,omitempty"`
	Reason      string    `json:"reason"`
	Actor       string    `json:"actor"`
	At          time.Time `json:"at"`
}

type RCAReceipt struct {
	Ticket    string    `json:"ticket"`
	Actual    string    `json:"actual"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Before    string    `json:"before"`
	After     string    `json:"after"`
	Rollback  string    `json:"rollback"`
	Outcome   string    `json:"outcome"`
}

type RCAWorkflowInput struct {
	Decision    string      `json:"decision"`
	CandidateID string      `json:"candidateId,omitempty"`
	Reason      string      `json:"reason,omitempty"`
	Judgment    string      `json:"judgment,omitempty"`
	Receipt     *RCAReceipt `json:"receipt,omitempty"`
}

func (s *Server) workflowRCA(w http.ResponseWriter, r *http.Request, p identity.Principal) error {
	ctx := r.Context()
	id, run := r.PathValue("id"), r.PathValue("runId")
	i, err := s.rcaIncident(ctx, p, id, RCARead)
	if err != nil {
		return err
	}
	if err = s.require(ctx, p, RCAReviewPermission, i.Scope, false); err != nil {
		return err
	}
	version, err := requestedVersion(r)
	if err != nil {
		return err
	}
	var input RCAWorkflowInput
	if !adminhttp.Decode(w, r, &input) {
		return badInput
	}
	if input.Decision == "confirm" && i.ZabbixSourceID() != "" {
		if _, err = s.currentHostAlert(ctx, p, i); err != nil {
			return err
		}
	}
	if input.Decision == "record" {
		if err = s.require(ctx, p, UpdatePermission, i.Scope, false); err != nil {
			return err
		}
		if a := input.Receipt; a != nil && a.Outcome != "unknown" && !receiptInWindow(a, i.FirstSeen) {
			return httpError{400, "RECEIPT_OUTSIDE_INCIDENT", "处置结束时间早于故障发现时间，请核对时区或先记录为待验证。"}
		}
	}
	j, err := readRun(ctx, s.Store.db, id, run)
	if err != nil {
		return err
	}
	if j.Version != version {
		return ErrVersion
	}
	if j.State != "succeeded" || i.Status == Closed || i.MergedInto != "" {
		return ErrConflict
	}
	revisions, err := runRevisions(ctx, s.Store.db, run)
	if err != nil {
		return err
	}
	if len(revisions) == 0 || revisions[0].Version != version {
		return ErrVersion
	}
	result := revisions[0].Conclusion
	if result.Comparison == nil {
		return ErrConflict
	}
	now := nowUTC()
	kind, err := advanceWorkflow(&result, input, j.Snapshots, p.Subject, now)
	if err != nil {
		return err
	}
	if err = s.Store.amendRun(ctx, j, p.Subject, version, result, kind, now); err != nil {
		return err
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(version+1, 10)))
	adminhttp.WriteJSON(w, RCARevision{Version: version + 1, Actor: p.Subject, At: now, Conclusion: result})
	return nil
}

func advanceWorkflow(c *RCAConclusion, in RCAWorkflowInput, snapshots []rcaEvidence, actor string, now time.Time) (string, error) {
	x := c.Comparison
	if in.Decision == "record" {
		if x.Review == nil || x.Review.Decision != "confirm" || x.Receipt != nil && x.Receipt.Outcome != "unknown" {
			return "", ErrConflict
		}
		if in.CandidateID != "" || in.Reason != "" || in.Judgment != "" || in.Receipt == nil || !validReceipt(in.Receipt, now) {
			return "", badInput
		}
		x.Receipt = in.Receipt
		if x.Receipt.Outcome == "failed" || x.Receipt.Outcome == "rolled_back" {
			c.State = "conflicting"
			c.Gaps = "处置失败或已回退，请补充证据并重新发起调查。"
		}
		return "rca_receipt", nil
	}
	if x.Review != nil {
		return "", ErrConflict
	}
	if in.Receipt != nil || len(in.Reason) > 1600 || len(in.Judgment) > 1600 {
		return "", badInput
	}
	reason := cleanText(in.Reason, 1600)
	if reason == "" {
		return "", badInput
	}
	switch in.Decision {
	case "confirm":
		pos := slices.IndexFunc(x.Candidates, func(o RCACandidate) bool { return o.ID == in.CandidateID })
		if pos < 0 {
			return "", badInput
		}
		opt := x.Candidates[pos]
		for _, id := range append(slices.Clone(opt.Support), opt.Against...) {
			if !slices.ContainsFunc(snapshots, func(v rcaEvidence) bool {
				return v.ID == id && !v.Historical && !v.ObservedAt.After(now) && now.Sub(v.ObservedAt) <= 30*time.Minute
			}) {
				return "", httpError{409, "RCA_STALE_EVIDENCE", "引用已过期，请补采证据后重新分析。"}
			}
		}
		c.State = "supported"
		c.Judgment = opt.Title
		if in.Judgment != "" {
			c.Judgment = cleanText(in.Judgment, 1600)
			if c.Judgment == "" {
				return "", badInput
			}
		}
		c.References = slices.Clone(opt.Support)
		c.Next = opt.Verify
	case "return", "inconclusive":
		if in.CandidateID != "" || in.Judgment != "" {
			return "", badInput
		}
		c.State = "insufficient"
		c.Judgment = "人工评审未确认根因。"
		c.Gaps = "人工评审未确认，请在评审记录中查看原因。"
		c.Next = "补充现场证据后重新发起分析。"
	default:
		return "", badInput
	}
	x.Review = &RCAReview{Decision: in.Decision, CandidateID: in.CandidateID, Reason: reason, Actor: actor, At: now}
	return "rca_reviewed", nil
}

// Receipts predating detection by more than the allowed clock skew remain
// available in the original revision, but are never proof for another event.
func receiptInWindow(a *RCAReceipt, first time.Time) bool {
	return a != nil && !a.EndedAt.Before(first.Add(-5*time.Minute))
}

func validReceipt(a *RCAReceipt, now time.Time) bool {
	if a.StartedAt.IsZero() || !a.EndedAt.After(a.StartedAt) || a.EndedAt.After(now) ||
		!slices.Contains([]string{"verified", "failed", "rolled_back", "unknown"}, a.Outcome) {
		return false
	}
	for _, s := range []*string{&a.Ticket, &a.Actual, &a.Before, &a.After, &a.Rollback} {
		if len(*s) > 1600 {
			return false
		}
		*s = cleanText(*s, 1600)
		if *s == "" {
			return false
		}
	}
	return len(a.Ticket) <= 160
}

// Wiki drafts take the latest saved revision, not the browser's candidate text.
func (c RCAConclusion) KnowledgeSummary() string {
	parts := []string{c.Judgment, c.Gaps, c.Next}
	if x := c.Comparison; x != nil {
		if x.Review == nil || x.Review.Decision != "confirm" || x.Receipt == nil || x.Receipt.Outcome != "verified" {
			return ""
		}
		a := x.Receipt
		// Keep the rollback information inside the Wiki section's 6200-byte limit.
		brief := func(value string) string {
			if len(value) > 450 {
				return cleanText(value, 440) + "…"
			}
			return value
		}
		parts = []string{"人工验证记录", brief(c.Judgment), "评审依据：" + brief(x.Review.Reason),
			"现场证据：" + strings.Join(c.References, "、"), "实际处置：" + brief(a.Actual), "验证标准：" + brief(c.Next),
			"处置前：" + brief(a.Before), "处置后：" + brief(a.After), "回退情况：" + brief(a.Rollback)}
		for _, o := range x.Candidates {
			if o.ID == x.Review.CandidateID {
				parts = append(parts, "风险："+brief(o.Risk), "回退办法："+brief(o.Rollback))
				if len(o.Against) > 0 {
					parts = append(parts, "反证："+strings.Join(o.Against, "、"))
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}
