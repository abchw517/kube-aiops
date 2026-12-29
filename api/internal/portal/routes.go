package portal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/adminhttp"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/permissions/authorization"
	"github.com/abchw517/kube-aiops/api/internal/permissions/catalog"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/wiki"
)

func wrapAdmin(a *permissions.Admin, wikis *wiki.Service, s *identity.Sessions, next http.Handler, managed *onboarding, incidentServers ...*incident.Server) http.Handler {
	mux := http.NewServeMux()
	registerJavaRuntimeRoutes(mux, a, s, managed)
	registerJavaRuleRoutes(mux, a, s, managed)
	var incidents *incident.Server
	if len(incidentServers) > 0 {
		incidents = incidentServers[0]
		if incidents != nil {
			incidentRoutes := http.NewServeMux()
			incidents.Register(incidentRoutes)
			incidents.RegisterWebhookIngress(mux)
			mux.Handle("/api/v1/diagnostics/", httpapi.WithRequestMetadata(incidentRoutes))
		}
	}
	if managed != nil {
		mux.HandleFunc(gatewayPrefix+"/chat/completions", newGateway(managed.store.Path()+".ai-model-credentials.key").serve)
		registerArchive(mux, a, s, managed)
		registerJavaSessionRoutes(mux, a, s, managed)
		registerJavaImageRoutes(mux, a, s, managed.store)
		registerJavaRuntimePolicyRoutes(mux, a, s, managed)
		registerJavaExecutorRoutes(mux, a, s, managed)
		registerJavaAlertRoutes(mux, a, s, managed, incidents)
		registerJavaMetrics(mux, managed.store)
	}

	var mcp mcpPortal
	if managed != nil && incidents != nil {
		mcp = mcpPortal{store: managed.store, read: incidents.MCPRead, origin: a.Origin(), audit: a.RecordOperation}
		mcp.canDelegate = func(ctx context.Context, id string) bool { _, err := a.DelegatedOperator(ctx, id); return err == nil }
		mcp.start = func(ctx context.Context, g mcpGrant, r incident.ExternalAlert) (any, error) {
			actor, err := a.DelegatedOperator(ctx, g.Actor)
			if err != nil {
				return nil, incident.ErrForbidden
			}
			return incidents.StartExternal(ctx, actor, g.Environment, g.Business, r)
		}
		mux.HandleFunc(mcpPath, mcp.serve)
	}
	mux.HandleFunc("/api/v1/admin/{resource}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		p, err := s.Authenticate(r.Context(), r)
		if err != nil {
			http.Error(w, "authentication required", 401)
			return
		}
		resource := r.PathValue("resource")
		admin := permissions.IsAdministrator(p)
		if resource == "status" && r.Method == http.MethodGet {
			w.Header().Set("Cache-Control", "no-store")
			read := func(resource string) bool { return canEnterAdmin(a, r, p, resource) }
			status := map[string]any{"admin": admin, "permissionCatalog": read("permission-catalog"), "auditRead": read("operations"), "mustChangePassword": permissions.MustChangePassword(p), "canChangePassword": permissions.CanChangePassword(p), "superAdministrator": p.Subject == "local:admin" && p.Provider == permissions.AdminProvider}
			status["apiDocsRead"] = managed != nil && managed.apiDocsEnabled && canReadDocs(a, r, p)
			syncActions := []string{"knowledge.source.check", "knowledge.source.register", "knowledge.source.disable", "knowledge.credential.status", "knowledge.credential.bind", "knowledge.credential.rotate", "knowledge.sync.run", "knowledge.sync.runs", "knowledge.schedule.save", "knowledge.schedule.read"}
			wikiGrants := a.NavigationGrants(r.Context(), p, append(syncActions, "knowledge.sync.run-read", "knowledge.sync.retry", "knowledge.candidate.create", "knowledge.candidate.list", "knowledge.governance.list", "knowledge.candidate.import"))
			status["wikiDraft"] = wikiGrants["knowledge.candidate.create"]
			status["wikiCandidates"] = wikiGrants["knowledge.candidate.list"]
			status["wikiGovernance"] = wikiGrants["knowledge.governance.list"]
			status["wikiImport"] = wikiGrants["knowledge.candidate.import"]
			status["wikiToolGrants"] = wikiGrants
			status["wikiSync"] = false
			for _, key := range syncActions {
				if wikiGrants[key] {
					status["wikiSync"] = true
					break
				}
			}
			if incidents != nil {
				status["incidents"], _ = incidents.Authorize(r.Context(), p, incident.ListPermission, incident.Scope{}, true)
				available := true
				for _, code := range []string{incident.CreatePermission, incident.ReadPermission, incident.EvidencePermission, incident.CorrelatePermission, incident.RCARead, incident.RCARun, "diagnosis.health.investigate"} {
					ok, err := incidents.Authorize(r.Context(), p, code, incident.Scope{}, true)
					if err != nil || !ok {
						available = false
						break
					}
				}
				status["alertInvestigations"] = available
				status["incidentCreate"], _ = incidents.Authorize(r.Context(), p, incident.CreatePermission, incident.Scope{}, true)
				for field, code := range map[string]string{
					"incidentRead": incident.ReadPermission, "incidentTopology": incident.TopologyRead, "diagnosticDatasources": incident.ConnectorRead, "diagnosticDatasourceWrite": incident.ConnectorWrite,
					"diagnosticDatasourceTest": incident.ConnectorTest, "diagnosticDatasourceDelete": incident.ConnectorDelete, "diagnosticPolicies": incident.PolicyRead,
					"diagnosticPolicyWrite": incident.PolicyWrite,
				} {
					status[field], _ = incidents.Authorize(r.Context(), p, code, incident.Scope{}, true)
				}
			}
			status["interfaceRoleAccount"] = permissions.UsesInterfaceRoles(p)
			status["wikiAsk"] = a.HasScopedOperation(r.Context(), p, catalog.WikiAsk)
			status["javaRuntimeRead"] = a.HasScopedOperation(r.Context(), p, catalog.JavaRuntimeRead)
			status["javaRuntimeAudit"] = permissions.IsAdministrator(p) || permissions.UsesInterfaceRoles(p) && a.HasScopedOperation(r.Context(), p, catalog.JavaOperationRead)
			if status["javaRuntimeRead"] == true {
				viewer := sha256.Sum256([]byte(p.Provider + "\x00" + p.Subject))
				status["javaRuntimeViewer"] = hex.EncodeToString(viewer[:])
				cluster, namespace := r.URL.Query().Get("javaCluster"), r.URL.Query().Get("javaNamespace")
				if javaImageCluster.MatchString(cluster) && javaRuleNamespace.MatchString(namespace) {
					lines, err := a.JavaRuntimeBusinesses(r.Context(), p, cluster, namespace, catalog.JavaRuntimeRead)
					status["javaRuntimeCachedScopeRead"] = err == nil && len(lines) > 0
				}
			}
			if managed != nil {
				status["manageEnvironments"] = read("environments")
				status["manageBusinessLines"] = read("business-lines")
				status["manageClusters"] = read("cluster-onboarding")
			}
			adminhttp.WriteJSON(w, status)
			return
		}
		if !canEnterAdmin(a, r, p, resource) {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method != http.MethodGet && !sameAdminOrigin(r, a.Origin()) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if (resource == "users" || resource == "roles" || resource == "policy") && p.Subject != "local:admin" {
			http.Error(w, "forbidden", 403)
			return
		}
		if resource == "ai-services" || resource == "ai-skills" || resource == "ai-connectors" || resource == "mcp-server" {
			if !admin || permissions.MustChangePassword(p) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.URL.Query().Get("test") == "true" {
				http.Error(w, "不支持此测试参数", http.StatusBadRequest)
				return
			}
			if resource == "mcp-server" {
				if mcp.store == nil {
					writeAIError(w, holmes.ErrUnavailable)
					return
				}
				a.AuditChange(w, r, p.Subject, "维护 MCP 服务端与访问令牌", "高", resource, mcp.admin)
				return
			}
			if resource == "ai-connectors" {
				a.AuditChange(w, r, p.Subject, "维护 Holmes 数据源与 MCP", "中", resource, serveAIConnectors)
				return
			}
			if resource == "ai-skills" {
				a.AuditChange(w, r, p.Subject, "维护 AI 技能", "中", resource, func(w http.ResponseWriter, r *http.Request) { serveAISkills(w, r, wikis, p) })
			} else {
				if r.URL.Query().Get("action") == "timeout-policy" {
					serveTimeoutPolicy(w, r, p.Subject)
					return
				}
				action, risk := "维护 AI 服务", "中"
				switch r.URL.Query().Get("action") {
				case "gateway":
					action, risk = "维护模型网关、路由与密钥池", "高"
				case "models":
					action, risk = "维护第三方模型连接", "高"
				case "update-binding":
					action = "修改 AI 范围绑定"
				case "delete-binding":
					action, risk = "删除 AI 范围绑定", "高"
				}
				a.AuditChange(w, r, p.Subject, action, risk, resource, func(w http.ResponseWriter, r *http.Request) {
					if op := r.URL.Query().Get("action"); op == "models" || op == "gateway" {
						if managed == nil {
							writeAIError(w, holmes.ErrUnavailable)
							return
						}
						if op == "gateway" {
							serveGatewayAdmin(w, r, managed.store.Path()+".ai-model-credentials.key")
							return
						}
						serveModelRegistry(w, r, managed.store.Path()+".ai-model-credentials.key")
						return
					}
					serveAIServices(w, r, func(ctx context.Context, scope holmes.Scope) error {
						if scope.Source == holmes.JavaRuntimeSource {
							if managed == nil || !managed.assignedJavaNamespace(ctx, scope.Cluster, scope.Namespace) {
								return incident.ErrNotFound
							}
							return nil
						}
						if incidents == nil {
							return incident.ErrNotFound
						}
						return incidents.ValidateHolmesAlertScope(ctx, p, scope)
					}, func(scope holmes.Scope, action string) {
						a.RecordOperation(r.Context(), p.Subject, action, "高", scope.Cluster+"/"+scope.Namespace)
					})
				})
			}
			return
		}
		if resource == "permission-catalog" && r.Method == http.MethodGet {
			catalog.Serve(w)
			return
		}
		if managed != nil {
			switch resource {
			case environmentKind, businessKind:
				a.AuditChange(w, r, p.Subject, "维护资源目录", "中", resource, func(w http.ResponseWriter, r *http.Request) { managed.catalog(w, r, resource) })
				return
			case "cluster-onboarding":
				a.AuditChange(w, r, p.Subject, "维护集群接入", "高", resource, func(w http.ResponseWriter, r *http.Request) {
					managed.admin(w, r.WithContext(withClusterVisibility(r.Context(), func(id string) bool {
						allowed, err := a.AuthorizeOperation(r.Context(), p, "resources.cluster.list", "", authorization.ClusterScope(id), false)
						return err == nil && allowed
					})))
				})
				return
			case "namespace-business":
				a.AuditChange(w, r, p.Subject, "调整命名空间归属", "高", resource, managed.namespaceAssignments)
				return
			}
		}
		if resource == "finding-analysis" {
			http.Error(w, "已下架，请使用故障事件 RCA", 410)
			return
		}
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		if resource == "ldap" || resource == "roles" || resource == "policy" || resource == "users" {
			a.AuditChange(w, r, p.Subject, "维护 "+resource, "高", resource, func(w http.ResponseWriter, r *http.Request) { a.Handle(w, r, resource, s) })
			return
		}
		a.Handle(w, r, resource, s)
	})
	wikis.Register(mux, s, func(ctx context.Context, prompt string, data []byte) (string, error) {
		// Only the excerpts already selected by the Wiki ACL enter the model request.
		started := time.Now()
		limited, cancel := context.WithTimeout(ctx, 12*time.Second)
		answer, err := holmes.AskWiki(limited, prompt, data)
		cancel()
		mode := holmes.WikiMode()
		requestID := httpapi.RequestIDFromContext(ctx)
		if err == nil && json.Valid([]byte(answer)) {
			slog.InfoContext(ctx, "Wiki model completed", "request_id", requestID, "holmes_mode", mode,
				"model_path", "holmes", "result", "returned", "elapsed_ms", time.Since(started).Milliseconds())
			return answer, nil
		}
		return "", errors.New("Wiki model unavailable")
	})
	mux.Handle("/", next)
	return mux
}

func sameAdminOrigin(r *http.Request, expected string) bool {
	origins := r.Header.Values("Origin")
	return len(origins) == 1 && origins[0] == expected
}
