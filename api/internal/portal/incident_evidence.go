package portal

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	jr "github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

// Only project the requesting operator's existing JVM snapshot. This path
// never creates a session, attaches an agent or invokes an Arthas command.
func (a javaSessionRoutes) runtimeEvidence(ctx context.Context, p identity.Principal, i incident.Incident, at time.Time) []incident.ContextFact {
	if a.managed == nil || a.managed.registry == nil || i.Scope.BusinessID == "" || i.Resource.Kind != "Pod" {
		return nil
	}
	sessions, err := a.store.ListJavaRuntimeSessions(ctx, p.Subject, 100)
	if err != nil {
		return nil
	}
	for _, s := range sessions {
		t := s.Target
		if t.Cluster != i.Scope.ClusterID || t.Namespace != i.Scope.Namespace || t.Pod != i.Resource.Name || s.CreatedBy != p.Subject || s.State != jr.StateActive || !s.ExpiresAt.After(time.Now()) || !s.Authenticated || jr.ValidateTarget(t) != nil {
			continue
		}
		for _, code := range []string{catalog.JavaSessionRead, catalog.JavaSessionInvestigate} {
			lines, err := a.sessionBusinesses(ctx, p, s, code)
			if err != nil || !slices.Contains(lines, i.Scope.BusinessID) {
				return nil
			}
		}
		if matchJavaAlertCandidate(ctx, a.managed.registry, t) != nil {
			continue
		}
		items, err := a.store.ListJavaRuntimeEvidence(ctx, s.ID, p.Subject, time.Now())
		if err != nil {
			return nil
		}
		for _, e := range items {
			facts := runtimeProjection(s, e, at, time.Now())
			if len(facts) > 0 {
				return facts
			}
		}
	}
	return nil
}

func runtimeProjection(s jr.Session, e jr.Evidence, at, now time.Time) []incident.ContextFact {
	if e.Template != jr.JVMInfoTemplate || e.Source != s.Target || e.SessionID != s.ID || e.CollectedAt.Before(at.Add(-30*time.Minute)) || e.CollectedAt.After(at) || !e.ExpiresAt.After(now) || !s.ExpiresAt.After(now) {
		return nil
	}
	var facts []incident.ContextFact
	for _, metric := range []string{"threads", "deadlockedThreads", "loadedClasses"} {
		if v, ok := e.Metrics[metric]; ok && v >= 0 {
			facts = append(facts, incident.ContextFact{Kind: "runtime", State: "observed", Metric: metric, Value: &v, ObservedAt: &e.CollectedAt})
		}
	}
	return facts
}

var errMCPContext = errors.New("MCP evidence unavailable")

func connectorEvidence(workspace *holmes.Workspace) func(context.Context, incident.Incident, string, string) ([]byte, error) {
	return func(ctx context.Context, i incident.Incident, id, name string) ([]byte, error) {
		load := func() (holmes.Entry[aiConnector], error) {
			return holmes.GetEntry[aiConnector](ctx, workspace, "ai-connector", id)
		}
		entry, err := load()
		c := entry.Data
		if err != nil || entry.Version < 1 || c.Disabled || !slices.Contains(c.Tools, name) || !mcpName.MatchString(name) {
			return nil, errMCPContext
		}
		scope := mcpScope{i.Scope.EnvironmentID, i.Scope.BusinessID}
		if c.Origin == "external" {
			if !slices.Contains(c.Scopes, scope) {
				return nil, errMCPContext
			}
		} else if c.Environment != scope.Environment || c.Business != scope.Business {
			return nil, errMCPContext
		}
		targets, err := mcpTargets()
		if err != nil {
			return nil, err
		}
		target, err := configuredMCPClient(c, targets)
		if err != nil || !slices.Contains(target.Allowed, name) {
			return nil, errMCPContext
		}
		current := func() bool {
			latest, e := load()
			return e == nil && latest.Version == entry.Version && !latest.Data.Disabled
		}
		var result []byte
		_, err = withDiscoveredTools(ctx, target, func(tools []string, exchange mcpExchangeFunc) error {
			if !current() {
				return errMCPContext
			}
			var e error
			result, e = callEvidenceTool(tools, exchange, name, i)
			if !current() {
				return errMCPContext
			}
			return e
		})
		if err != nil {
			return nil, errMCPContext
		}
		return result, nil
	}
}
func callEvidenceTool(tools []string, exchange mcpExchangeFunc, name string, i incident.Incident) ([]byte, error) {
	if !slices.Contains(tools, name) {
		return nil, errMCPContext
	}
	args := map[string]any{"scope": i.Scope, "resourceId": i.ResourceID, "resource": i.Resource, "anchor": i.AnchorAt}
	reply, err := exchange(map[string]any{"jsonrpc": "2.0", "id": 20, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}}, 20)
	if err != nil || reply.Result.IsError {
		return nil, errMCPContext
	}
	if len(reply.Result.Structured) > 0 {
		return reply.Result.Structured, nil
	}
	if len(reply.Result.Content) == 1 && reply.Result.Content[0].Type == "text" {
		return []byte(reply.Result.Content[0].Text), nil
	}
	return nil, errMCPContext
}
