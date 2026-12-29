package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/sanitizer"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxInvestigationEvidence = 10

var errJavaEvidenceUnavailable = errors.New("selected Java evidence is unavailable")

type javaEvidenceSelection struct {
	EvidenceIDs []string `json:"evidenceIds"`
}

type javaEvidenceAssessment struct {
	State      string   `json:"state"`
	Judgment   string   `json:"judgment"`
	References []string `json:"references"`
	Gaps       string   `json:"gaps"`
	Next       string   `json:"next"`
}

func (a javaSessionRoutes) investigate(w http.ResponseWriter, r *http.Request, actor identity.Principal) {
	session, ok := a.load(w, r, actor, catalog.JavaSessionInvestigate)
	if !ok {
		return
	}
	var selection javaEvidenceSelection
	if !decodeJavaSession(w, r, &selection) {
		return
	}
	ids := selection.EvidenceIDs
	if len(ids) == 0 || len(ids) > maxInvestigationEvidence {
		writeJavaSessionError(w, http.StatusBadRequest, "INVALID_EVIDENCE_SELECTION")
		return
	}
	for i, id := range ids {
		if !javaSessionID.MatchString(id) || slices.Contains(ids[:i], id) {
			writeJavaSessionError(w, http.StatusBadRequest, "INVALID_EVIDENCE_SELECTION")
			return
		}
	}
	read := func(ctx context.Context) ([]javaruntime.Evidence, error) {
		current, err := a.sessions.Authenticate(ctx, r)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || current.Subject != actor.Subject || current.Provider != actor.Provider {
			return nil, javaruntime.ErrSessionForbidden
		}
		for _, permission := range []string{catalog.JavaSessionInvestigate, catalog.JavaSessionRead} {
			if _, err := a.sessionBusinesses(ctx, current, session, permission); err != nil {
				return nil, err
			}
		}
		items, err := a.store.ListJavaRuntimeEvidence(ctx, session.ID, current.Subject, time.Now())
		if err != nil {
			return nil, err
		}
		selected := make([]javaruntime.Evidence, 0, len(ids))
		for _, id := range ids {
			index := slices.IndexFunc(items, func(item javaruntime.Evidence) bool { return item.ID == id && item.Source == session.Target })
			if index < 0 {
				return nil, errJavaEvidenceUnavailable
			}
			selected = append(selected, items[index])
		}
		return selected, nil
	}
	items, err := read(r.Context())
	if err != nil {
		respondJavaInvestigationError(w, err)
		return
	}
	policy, err := holmes.EffectiveTimeoutPolicy(r.Context())
	if err != nil {
		respondJavaInvestigationError(w, err)
		return
	}
	deadline := time.Now().Add(policy.Data.SyncTimeout())
	for _, item := range items {
		if item.ExpiresAt.Before(deadline) {
			deadline = item.ExpiresAt
		}
	}
	ctx, cancel := context.WithDeadline(holmes.WithTimeoutPolicy(r.Context(), policy), deadline)
	defer cancel()
	scope := holmes.Scope{Source: holmes.JavaRuntimeSource, SourceID: session.Target.Cluster, Cluster: session.Target.Cluster, Namespace: session.Target.Namespace}
	lines, err := a.sessionBusinesses(r.Context(), actor, session, catalog.JavaSessionInvestigate)
	if err != nil {
		respondJavaInvestigationError(w, err)
		return
	}
	auditSession := session
	auditSession.BusinessScope = lines
	entry, ok := a.startOperation(w, r, auditSession, "证据调查", "", 0)
	if !ok {
		return
	}
	outcome := "失败"
	defer func() { a.finishOperation(r.Context(), entry, session.ID, outcome) }()
	a.audit(r.Context(), session, "发起 JVM 证据调查")
	analysis, err := holmes.InvestigateJava(ctx, scope, func(ctx context.Context) (string, error) {
		return readJavaEvidenceMCP(ctx, read)
	})
	if err != nil {
		respondJavaInvestigationError(w, err)
		return
	}
	if _, err := read(ctx); err != nil {
		respondJavaInvestigationError(w, err)
		return
	}
	result, ok := parseJavaAssessment(analysis, ids)
	if !ok {
		writeJavaSessionError(w, http.StatusBadGateway, "HOLMES_EVIDENCE_RESPONSE_INVALID")
		return
	}
	outcome = "成功"
	adminhttp.WriteJSON(w, result)
}

// Each call owns an in-memory MCP connection. The tool has no identifier
// arguments and can only read the evidence selected by the Portal request.
func readJavaEvidenceMCP(ctx context.Context, read func(context.Context) ([]javaruntime.Evidence, error)) (string, error) {
	type snapshots struct {
		Items []javaruntime.Evidence `json:"items"`
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "java-session-evidence", Version: "1"}, nil)
	tool := &mcp.Tool{Name: holmes.JavaEvidenceTool, Description: "Read the current investigation's selected JVM snapshots",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	// Preflight the authorized read so callers receive the precise access error.
	// The MCP handler receives only the projected snapshots for this call.
	items, err := read(ctx)
	if err != nil {
		return "", err
	}
	mcp.AddTool(server, tool, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, snapshots, error) {
		return nil, snapshots{Items: items}, nil
	})
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return "", holmes.ErrUnavailable
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "portal", Version: "1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		return "", holmes.ErrUnavailable
	}
	defer clientSession.Close()
	result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: holmes.JavaEvidenceTool, Arguments: map[string]any{}})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || result == nil || result.IsError {
		return "", holmes.ErrUnavailable
	}
	payload, err := json.Marshal(result.StructuredContent)
	if err != nil || len(payload) > 20<<10 {
		return "", holmes.ErrUnavailable
	}
	return string(payload), nil
}

func parseJavaAssessment(raw string, ids []string) (javaEvidenceAssessment, bool) {
	var result javaEvidenceAssessment
	if json.Unmarshal([]byte(raw), &result) != nil || !slices.Contains([]string{"supported", "insufficient", "conflicting"}, result.State) ||
		len(result.References) == 0 || len(result.References) > len(ids) {
		return result, false
	}
	for i, ref := range result.References {
		if !slices.Contains(ids, ref) || slices.Contains(result.References[:i], ref) {
			return result, false
		}
	}
	for _, field := range []*string{&result.Judgment, &result.Gaps, &result.Next} {
		*field = strings.TrimSpace(sanitizer.WikiText(*field, 4096))
	}
	return result, result.Judgment != ""
}

func respondJavaInvestigationError(w http.ResponseWriter, err error) {
	var upstream *holmes.ChatError
	switch {
	case errors.Is(err, errJavaEvidenceUnavailable):
		writeJavaSessionError(w, http.StatusConflict, "EVIDENCE_UNAVAILABLE")
	case errors.Is(err, holmes.ErrUnconfigured):
		writeJavaSessionError(w, http.StatusServiceUnavailable, "HOLMES_SCOPE_UNCONFIGURED")
	case errors.Is(err, holmes.ErrJavaToolsEnabled):
		writeJavaSessionError(w, http.StatusServiceUnavailable, "HOLMES_JAVA_SERVICE_UNSAFE_CONFIGURATION")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &upstream) && upstream.Code == "HOLMES_CHAT_TIMEOUT":
		writeJavaSessionError(w, http.StatusGatewayTimeout, "HOLMES_CHAT_TIMEOUT")
	case errors.Is(err, holmes.ErrUnavailable):
		writeJavaSessionError(w, http.StatusServiceUnavailable, "HOLMES_UNAVAILABLE")
	default:
		respondJavaSessionError(w, err)
	}
}
