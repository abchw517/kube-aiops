package portal

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/correlation"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/finding"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"github.com/abchw517/kube-aiops/api/internal/holmes"
	"github.com/abchw517/kube-aiops/api/internal/permissions"
	"github.com/abchw517/kube-aiops/api/internal/wiki"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/apidocs"
	"github.com/abchw517/kube-aiops/api/internal/config"
	"github.com/abchw517/kube-aiops/api/internal/httpapi"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
	"github.com/abchw517/kube-aiops/api/internal/permissions/identity"
	"github.com/abchw517/kube-aiops/api/internal/security"
)

// Log timestamps match the Portal's UTC+8 display without depending on the container timezone.
func newPortalLogger(output io.Writer) *slog.Logger {
	zone := time.FixedZone("UTC+8", 8*60*60)
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 && attr.Key == slog.TimeKey && attr.Value.Kind() == slog.KindTime {
				return slog.Time(slog.TimeKey, attr.Value.Time().In(zone))
			}
			return attr
		},
	}))
}

func Run() {
	logger := newPortalLogger(os.Stdout)
	slog.SetDefault(logger)

	if len(os.Args) > 1 {
		var run func() error
		switch {
		case len(os.Args) == 2 && os.Args[1] == "archive-import":
			run = importArchive
		case len(os.Args) == 2 && os.Args[1] == "identity-import":
			run = permissions.Import
		case len(os.Args) == 2 && os.Args[1] == "admin-reset-password":
			run = permissions.ResetSuperPassword
		case len(os.Args) == 2 && os.Args[1] == "cluster-report":
			run = clusterReport
		default:
			logger.Error("usage: kube-aiops-api [identity-import|admin-reset-password|cluster-report|archive-import]")
			os.Exit(2)
		}
		if err := run(); err != nil {
			logger.Error("command failed", "command", os.Args[1], "error", err)
			os.Exit(1)
		}
		logger.Info("command complete", "command", os.Args[1])
		return
	}

	cfg, err := config.Load()
	if err != nil {
		logger.Error("load config failed", "error", err)
		os.Exit(1)
	}

	backend := kubernetes.NewClient(kubernetes.Config{
		APIURL:    cfg.KubernetesAPIURL,
		TokenFile: cfg.KubernetesTokenFile,
		CAFile:    cfg.KubernetesCAFile,
	})
	correlator, err := buildCorrelator(cfg, backend)
	if err != nil {
		logger.Error("build correlation service failed", "reason", "correlation_service_invalid", "error", err)
		os.Exit(1)
	}

	queryBackend, err := loadClusters(os.Getenv("KUBERNETES_CLUSTERS_FILE"), backend, cfg)
	if err != nil {
		logger.Error("load cluster configuration failed", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	bundle := defaultProductionBundle(logger)
	var wrap func(http.Handler) http.Handler
	var managed *onboarding
	writeTimeout := 10 * time.Second
	if cfg.SecurityMode == security.ModeProduction {
		var store *identitystore.Store
		if path := os.Getenv("AUTH_SQLITE_PATH"); path != "" {
			store, err = identitystore.Open(path)
			if err != nil {
				logger.Error("cannot open identity database", "reason", "identity_database_unavailable")
				os.Exit(1)
			}
			defer store.Close()
		}
		if store != nil {
			registry, ok := queryBackend.(*httpapi.ClusterBackends)
			if !ok {
				registry = &httpapi.ClusterBackends{Backend: queryBackend}
				queryBackend = registry
			}
			writeTimeout = 125 * time.Second
			managed, err = newOnboarding(store, registry)
			if err != nil {
				logger.Error("load managed cluster directory failed", "error", err)
				os.Exit(1)
			}
			managed.apiDocsEnabled = cfg.APIDocsEnabled
			managed.javaRuntimeClientConfig = kubernetes.Config{
				APIURL: cfg.KubernetesAPIURL, CAFile: cfg.KubernetesCAFile, TokenFile: cfg.KubernetesTokenFile,
			}
		}
		wrap, err = configureIdentityHandler(ctx, &bundle, store, managed, correlator)
		if err != nil {
			logger.Error("identity configuration invalid", "reason", "identity_config_invalid", "error", err)
			os.Exit(1)
		}
	}
	handler, err := buildHandler(
		logger,
		queryBackend,
		cfg.ReadyTimeout,
		cfg.SecurityMode,
		bundle,
		correlator,
	)
	if err != nil {
		component := "composition"
		var validationErr *security.ValidationError
		if errors.As(err, &validationErr) {
			component = validationErr.Component
		}
		logger.Error(
			"security composition invalid",
			"reason", "security_bundle_invalid",
			"component", component,
			"mode", cfg.SecurityMode,
		)
		os.Exit(1)
	}

	if wrap != nil {
		handler = wrap(handler)
	}
	if managed != nil {
		handler = managed.reporting(handler)
		if err := managed.initLocal(ctx, backend); err != nil {
			logger.Error("load local cluster configuration failed", "error", err)
			os.Exit(1)
		}
		if managed.runDiagnostics != nil {
			go managed.runDiagnostics(ctx)
		}
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for ctx.Err() == nil {
				if err := managed.pollCollections(ctx); err != nil && ctx.Err() == nil {
					logger.Warn("cluster collection failed", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}

	if managed != nil || os.Getenv("HOLMES_BINDINGS_FILE") != "" {
		writeTimeout = max(writeTimeout, time.Duration(holmes.MaxSyncSeconds+15)*time.Second)
	}
	handler, err = apidocs.Wrap(handler, cfg.APIDocsEnabled, docsAccess(bundle))
	if err != nil {
		logger.Error("API documentation setup failed", "error", err)
		os.Exit(1)
	}
	logger.Info("API documentation configured", "enabled", cfg.APIDocsEnabled, "path", "/apidox")

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("kube-aiops-api started", "addr", cfg.HTTPAddr, "security_mode", cfg.SecurityMode)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		logger.Error("http server failed", "error", err)
		os.Exit(1)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), writeTimeout+5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	if managed != nil && managed.javaRuntimeDone != nil {
		select {
		case <-managed.javaRuntimeDone:
		case <-shutdownCtx.Done():
			logger.Warn("Java runtime cleanup will resume at the next startup")
		}
	}
	logger.Info("kube-aiops-api stopped")
}

func configureIdentityHandler(ctx context.Context, bundle *security.Bundle, store *identitystore.Store, managed *onboarding, correlators ...correlation.Correlator) (func(http.Handler) http.Handler, error) {
	if store == nil {
		sessions, err := permissions.Configure(bundle)
		if sessions == nil {
			return nil, err
		}
		return sessions.Wrap, err
	}
	admin, err := permissions.New(context.Background(), store)
	if err != nil {
		return nil, err
	}
	sessions, err := identity.NewSessions(os.Getenv("AUTH_ORIGIN"), map[string]identity.PasswordVerifier{"local": admin.Local, "ldap": admin.Directory})
	if err != nil {
		return nil, err
	}
	sessions.SessionLifetimeMinutes = admin.SessionLifetimeMinutes
	sessions.ValidateSession, sessions.RecordLogin = admin.ValidateSession, admin.RecordLogin
	if managed != nil {
		admin.SetScopeResolvers(managed.clusterEnvironment, managed.namespaceBusiness)
		if err := importLegacyJavaImages(ctx, store); err != nil {
			slog.Warn("could not import legacy Arthas image catalog", "error", err)
		}
		if err := managed.configureJavaRuntime(ctx, admin); err != nil {
			return nil, err
		}
	}
	go admin.RunDirectoryChecks(ctx)
	go admin.RunAuditRetention(ctx)
	go store.RunJavaRuntimeEvidenceRetention(ctx)
	bundle.Authenticator, bundle.Authorizer = sessions, admin
	wikis := wiki.New(store, admin, admin.Origin())
	workspace, err := holmes.OpenWorkspace(store.DB)
	if err != nil {
		return nil, err
	}

	if managed != nil {
		wikis.SetTargetResolver(managed.wikiTarget)
	}
	var localEvidence correlation.Correlator
	if len(correlators) > 0 {
		localEvidence = correlators[0]
	}
	incidents, err := configureIncidents(ctx, store, admin, sessions, managed, localEvidence)
	if err != nil {
		return nil, err
	}
	if incidents != nil {
		wikis.SetIncidentSource(func(ctx context.Context, p identity.Principal, id, run string) (finding.Finding, int, string, error) {
			var i incident.Incident
			var v incident.RCARevision
			var err error
			if run == "" {
				i, err = incidents.KnowledgeTarget(ctx, p, id)
			} else {
				i, v, err = incidents.SavedConclusion(ctx, p, id, run)
			}
			if err == nil && managed != nil {
				current, e := managed.resolveDiagnosticScope(ctx, i.Scope)
				if e != nil || current != i.Scope {
					return finding.Finding{}, 0, "", incident.ErrBadScope
				}
			}
			if err != nil {
				return finding.Finding{}, 0, "", err
			}
			summary := ""
			if run != "" {
				summary = v.Conclusion.KnowledgeSummary()
			}
			return finding.Finding{ID: i.ID, Cluster: i.Scope.ClusterID, Namespace: i.Scope.Namespace, Resource: i.Resource, CreatedAt: i.FirstSeen.Format(time.RFC3339), Problem: i.Title, Details: i.Description}, int(v.Version), summary, nil
		})
		scopeFor := func(i incident.Incident) holmes.Scope {
			if source := i.ZabbixSourceID(); source != "" {
				return holmes.Scope{Source: "zabbix", SourceID: source, Environment: i.Scope.EnvironmentID, Business: i.Scope.BusinessID}
			}
			return holmes.Scope{Source: "incident", SourceID: i.Scope.ClusterID, Environment: i.Scope.EnvironmentID, Business: i.Scope.BusinessID, Cluster: i.Scope.ClusterID, Namespace: i.Scope.Namespace}
		}
		incidents.TimeoutPolicy = func(ctx context.Context) (holmes.Entry[holmes.TimeoutPolicy], error) {
			return holmes.LoadTimeoutPolicy(ctx, workspace)
		}
		incidents.ModelAvailable = func(i incident.Incident) bool {
			if _, err := holmes.LoadTimeoutPolicy(ctx, workspace); err != nil {
				return false
			}
			return holmes.HasBinding(holmes.WithWorkspace(ctx, workspace, nil), scopeFor(i))
		}
		incidents.Model = func(ctx context.Context, i incident.Incident, prompt string, data []byte) (string, error) {
			return holmes.Chat(holmes.WithWorkspace(ctx, workspace, nil), scopeFor(i), prompt, json.RawMessage(data), holmes.AssessmentFormat())
		}
		incidents.BackgroundModel = func(ctx context.Context, i incident.Incident, prompt string, data []byte) (string, error) {
			return holmes.ChatRCA(holmes.WithWorkspace(ctx, workspace, nil), scopeFor(i), prompt, json.RawMessage(data), holmes.AssessmentFormat())
		}
		incidents.CompareModel = func(ctx context.Context, i incident.Incident, prompt string, data []byte) (string, error) {
			return holmes.ChatRCA(holmes.WithWorkspace(ctx, workspace, nil), scopeFor(i), prompt, json.RawMessage(data), holmes.IncidentAssessmentFormat())
		}
		incidents.RuntimeEvidence = javaSessionRoutes{admin: admin, managed: managed, store: store}.runtimeEvidence
		incidents.MCPContext = connectorEvidence(workspace)
		managed.runDiagnostics = incidents.RunBackground
		if managed.registry != nil {
			managed.registry.ManagedEvidence = func(ctx context.Context, query correlation.CorrelationScope, base correlation.Correlator) (correlation.Correlator, error) {
				scope, err := managed.resolveDiagnosticScope(ctx, incident.Scope{ClusterID: query.Cluster, Namespace: query.Namespace})
				if errors.Is(err, incident.ErrBadScope) {
					return base, nil
				}
				if err != nil {
					return nil, correlation.ErrUnavailable
				}
				service, err := applyObservability(ctx, incidents, scope, base)
				if err != nil {
					return nil, correlation.ErrUnavailable
				}
				return service, nil
			}
		}
	}
	go wikis.RunSchedule(ctx)
	return func(next http.Handler) http.Handler {
		handler := wrapAdmin(admin, wikis, sessions, next, managed, incidents)
		return sessions.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := holmes.WithWorkspace(r.Context(), workspace, func(ctx context.Context, id string, revision int, scope holmes.Scope) bool {
				actor, err := sessions.Authenticate(ctx, r)
				if err != nil {
					return false
				}
				_, err = wikis.SkillManual(ctx, actor, id, revision, scope.Cluster, scope.Namespace)
				return err == nil
			})
			handler.ServeHTTP(w, r.WithContext(ctx))
		}))
	}, nil
}
