package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	internalaudit "github.com/abchw517/kube-aiops/api/internal/audit"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
)

type scopeResolver func(*http.Request) authorization.Scope

type protectedRoute struct {
	pattern       string
	capability    authorization.Capability
	resolveScope  scopeResolver
	deferredScope bool
}

func protectedRoutes() []protectedRoute {
	return []protectedRoute{
		{
			pattern:      "GET /api/v1/clusters",
			capability:   authorization.CapabilityClustersList,
			resolveScope: func(*http.Request) authorization.Scope { return authorization.GlobalScope() },
		},
		{
			pattern:      "GET /api/v1/clusters/{cluster}/namespaces",
			capability:   authorization.CapabilityNamespacesList,
			resolveScope: clusterPathScope,
		},
		{
			pattern:      "GET /api/v1/clusters/{cluster}/resources/{kind}/{namespace}/{name}",
			capability:   authorization.CapabilityResourcesRead,
			resolveScope: namespacePathScope,
		},
		{
			pattern:      "GET /api/v1/findings",
			capability:   authorization.CapabilityFindingsList,
			resolveScope: findingQueryScope,
		},
		{
			pattern:      "GET /api/v1/findings/summary",
			capability:   authorization.CapabilityFindingsSummary,
			resolveScope: findingQueryScope,
		},
		{
			pattern:       "GET /api/v1/findings/{id}",
			capability:    authorization.CapabilityFindingsRead,
			deferredScope: true,
		},
		{
			pattern:       "GET /api/v1/findings/{id}/correlation",
			capability:    authorization.CapabilityCorrelationsRead,
			deferredScope: true,
		},
	}
}

func (s *Server) protectedRoutes() []protectedRoute {
	return protectedRoutes()
}

func protectedRouteFor(pattern string) (protectedRoute, bool) {
	for _, route := range protectedRoutes() {
		if route.pattern == pattern {
			return route, true
		}
	}
	return protectedRoute{}, false
}

// protectRoute keeps ServeMux registration in server.go so the OpenAPI Contract Gate continues to
// validate the actual registered routes, while capability/scope metadata remains centralized here.
func (s *Server) protectRoute(pattern string, next http.HandlerFunc) http.HandlerFunc {
	if s.retireFindings && strings.HasPrefix(pattern, "GET /api/v1/findings") {
		next = func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusGone, "FINDINGS_RETIRED", "use incidents or historical diagnoses")
		}
	}
	route, ok := protectedRouteFor(pattern)
	if !ok {
		panic(fmt.Sprintf("protected route metadata missing for %q", pattern))
	}
	if !s.authorizationEnabled {
		return next
	}
	if route.deferredScope {
		return s.authorizationPrerequisiteMiddleware(s.authorizer, route.capability, next).ServeHTTP
	}
	scoped := s.authorizationMiddleware(s.authorizer, route.capability, route.resolveScope, next).ServeHTTP
	if route.capability != authorization.CapabilityFindingsList && route.capability != authorization.CapabilityFindingsSummary {
		return scoped
	}
	// 聚合查询逐实例授权，避免要求仅管理部分环境的用户具备全局权限。
	aggregate := s.authorizationPrerequisiteMiddleware(s.authorizer, route.capability, next).ServeHTTP
	return func(w http.ResponseWriter, r *http.Request) {
		if queryCluster(r) == allFindingClusters {
			setAuditScope(r, findingQueryScope(r))
			aggregate(w, r)
			return
		}
		scoped(w, r)
	}
}

func (s *Server) authorizationPrerequisiteMiddleware(
	authorizer authorization.Authorizer,
	capability authorization.Capability,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); !ok {
			setAuditOutcome(r, internalaudit.OutcomeUnauthenticated)
			writeAuthenticationRequired(w)
			return
		}
		if authorizer == nil {
			setAuditOutcome(r, internalaudit.OutcomeSecurityUnavailable)
			s.logAuthorizationUnavailable(r, capability, authorization.Scope{}, "authorizer_not_configured")
			writeAuthorizationUnavailable(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorizationMiddleware(
	authorizer authorization.Authorizer,
	capability authorization.Capability,
	resolveScope scopeResolver,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorizeRequest(w, r, authorizer, capability, resolveScope(r)) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorizeRequest(
	w http.ResponseWriter,
	r *http.Request,
	authorizer authorization.Authorizer,
	capability authorization.Capability,
	scope authorization.Scope,
) bool {
	setAuditScope(r, scope)
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		setAuditOutcome(r, internalaudit.OutcomeUnauthenticated)
		writeAuthenticationRequired(w)
		return false
	}
	if authorizer == nil {
		setAuditOutcome(r, internalaudit.OutcomeSecurityUnavailable)
		s.logAuthorizationUnavailable(r, capability, scope, "authorizer_not_configured")
		writeAuthorizationUnavailable(w)
		return false
	}

	decision, err := authorizer.Authorize(r.Context(), authorization.DecisionRequest{
		Principal:  principal,
		Capability: capability,
		Scope:      scope,
		Collection: (capability == authorization.CapabilityClustersList && scope == authorization.GlobalScope()) || capability == authorization.CapabilityNamespacesList || capability == authorization.CapabilityFindingsList || capability == authorization.CapabilityFindingsSummary,
	})
	if err != nil {
		setAuditOutcome(r, internalaudit.OutcomeSecurityUnavailable)
		s.logAuthorizationUnavailable(r, capability, scope, "authorizer_error")
		writeAuthorizationUnavailable(w)
		return false
	}
	if !decision.Allowed {
		setAuditOutcome(r, internalaudit.OutcomeDenied)
		writeForbidden(w)
		return false
	}
	return true
}

func setAuditScope(r *http.Request, scope authorization.Scope) {
	if recorder, ok := internalaudit.RecorderFromContext(r.Context()); ok {
		recorder.SetScope(scope)
	}
}

func (s *Server) logAuthorizationUnavailable(
	r *http.Request,
	capability authorization.Capability,
	scope authorization.Scope,
	reason string,
) {
	metadata := requestMetadataFromContext(r.Context())
	s.logger.Warn(
		"authorization unavailable",
		"reason", reason,
		"capability", capability,
		"cluster", scope.Cluster,
		"namespace", scope.Namespace,
		"request_id", metadata.RequestID,
		"correlation_id", metadata.CorrelationID,
	)
}

func clusterPathScope(r *http.Request) authorization.Scope {
	return authorization.ClusterScope(r.PathValue("cluster"))
}

func namespacePathScope(r *http.Request) authorization.Scope {
	return authorization.NamespaceScope(r.PathValue("cluster"), r.PathValue("namespace"))
}

func findingQueryScope(r *http.Request) authorization.Scope {
	cluster := queryCluster(r)
	namespace := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if namespace == "" {
		return authorization.ClusterScope(cluster)
	}
	return authorization.NamespaceScope(cluster, namespace)
}

func writeAuthorizationUnavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	writeError(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "authorization service unavailable")
}

var errFindingAuthorization = errors.New("finding scope authorization unavailable")

// The route authorizes the query. Each result must also be visible before
// pagination or aggregation can expose it.
func (s *Server) scopeFindingResults(r *http.Request, filter *finding.Filter, capability authorization.Capability) {
	if !s.authorizationEnabled || filter.Namespace != "" {
		return
	}
	principal, _ := identity.PrincipalFromContext(r.Context())
	decisions := make(map[authorization.Scope]bool)
	filter.Visible = func(item finding.Finding) (bool, error) {
		scope := findingAuthorizationScope(item)
		if allowed, ok := decisions[scope]; ok {
			return allowed, nil
		}
		decision, err := s.authorizer.Authorize(r.Context(), authorization.DecisionRequest{
			Principal: principal, Capability: capability, Scope: scope,
		})
		if err != nil {
			setAuditOutcome(r, internalaudit.OutcomeSecurityUnavailable)
			return false, errFindingAuthorization
		}
		decisions[scope] = decision.Allowed
		return decision.Allowed, nil
	}
}
