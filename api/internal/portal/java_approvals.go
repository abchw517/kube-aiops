package portal

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"net/http"
	"os"
	"regexp"
	"time"
)

var javaApprovalTicket = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,79}$`)

func javaApprovalRequired() bool {
	return os.Getenv("JAVA_RUNTIME_ALLOW_UNAUTHENTICATED_LAB") != "true" || os.Getenv("JAVA_RUNTIME_LAB_SKIP_APPROVAL") != "true"
}

func (a javaSessionRoutes) approvals(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	t := javaruntime.Target{Cluster: r.URL.Query().Get("cluster"), Namespace: r.URL.Query().Get("namespace")}
	if t.Cluster == "" || t.Namespace == "" {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_APPROVAL_REQUEST")
		return
	}
	review := a.authorize(r.Context(), p, t, catalog.JavaSessionReview) == nil
	if !review && a.authorize(r.Context(), p, t, catalog.JavaSessionCreate) != nil {
		writeJavaSessionError(w, http.StatusForbidden, "FORBIDDEN")
		return
	}
	policy, err := a.store.JavaRuntimePolicy(r.Context(), t.Cluster, t.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	image, err := resolveJavaImage(r.Context(), a.store, t.Cluster, t.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	items, err := a.store.ListJavaApprovals(r.Context(), t.Cluster, t.Namespace, p.Subject, review, time.Now(), image.SessionApprovalKey(policy.Revision))
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	adminhttp.WriteJSON(w, map[string]any{"items": items, "viewer": p.Subject, "canReview": review})
}

func (a javaSessionRoutes) requestApproval(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var input struct {
		Target javaruntime.Target `json:"target"`
		Ticket string             `json:"ticket"`
	}
	if !decodeJavaSession(w, r, &input) {
		return
	}
	if javaruntime.ValidateTarget(input.Target) != nil || !javaApprovalTicket.MatchString(input.Ticket) {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_APPROVAL_REQUEST")
		return
	}
	if err := a.authorize(r.Context(), p, input.Target, catalog.JavaSessionCreate); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	policy, err := a.store.JavaRuntimePolicy(r.Context(), input.Target.Cluster, input.Target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	if !policy.Enabled {
		respondJavaSessionError(w, identitystore.ErrJavaPolicyDisabled)
		return
	}
	image, err := resolveJavaImage(r.Context(), a.store, input.Target.Cluster, input.Target.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	now := time.Now().UTC()
	approval := javaruntime.Approval{DebugImage: image.SessionApprovalKey(policy.Revision), ID: hex.EncodeToString(id[:]), Target: input.Target, Ticket: input.Ticket, Requester: p.Subject, Status: "PENDING", ExpiresAt: now.Add(24 * time.Hour)}
	if err := a.store.CreateJavaApproval(r.Context(), approval, now); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	a.admin.RecordOperation(r.Context(), p.Subject, "申请 Java 诊断审批", "高", approval.ID+" · "+approval.Ticket)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	adminhttp.WriteJSON(w, approval)
}

func (a javaSessionRoutes) reviewApproval(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var input struct {
		Cluster   string `json:"cluster"`
		Namespace string `json:"namespace"`
		Decision  string `json:"decision"`
	}
	if !decodeJavaSession(w, r, &input) {
		return
	}
	if input.Cluster == "" || input.Namespace == "" || (input.Decision != "APPROVED" && input.Decision != "REJECTED") {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_APPROVAL_REQUEST")
		return
	}
	if err := a.authorize(r.Context(), p, javaruntime.Target{Cluster: input.Cluster, Namespace: input.Namespace}, catalog.JavaSessionReview); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	policy, err := a.store.JavaRuntimePolicy(r.Context(), input.Cluster, input.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	image, err := resolveJavaImage(r.Context(), a.store, input.Cluster, input.Namespace)
	if err != nil {
		respondJavaSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	if err := a.store.ReviewJavaApproval(r.Context(), id, input.Cluster, input.Namespace, p.Subject, input.Decision, time.Now(), image.SessionApprovalKey(policy.Revision)); err != nil {
		respondJavaSessionError(w, err)
		return
	}
	a.admin.RecordOperation(r.Context(), p.Subject, "处理 Java 诊断审批 "+input.Decision, "高", id)
	w.WriteHeader(http.StatusNoContent)
}
