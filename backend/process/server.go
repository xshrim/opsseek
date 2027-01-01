package process

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/config"
	"opsseek/backend/connector"
	"opsseek/backend/database"
	"opsseek/backend/diagnosis"
	"opsseek/backend/engine"
	"opsseek/backend/expert"
	"opsseek/backend/health"
	"opsseek/backend/httpapi"
	"opsseek/backend/identity"
	"opsseek/backend/inspection"
	"opsseek/backend/knowledge"
	"opsseek/backend/llm"
	"opsseek/backend/mcp"
	"opsseek/backend/migrations"
	"opsseek/backend/notification"
	"opsseek/backend/observability"
	"opsseek/backend/organization"
	repositorysvc "opsseek/backend/repository"
	"opsseek/backend/resource"
	"opsseek/backend/retention"
	"opsseek/backend/secret"
	"opsseek/backend/skill"
	skillbuiltin "opsseek/backend/skill/builtin"
	"opsseek/backend/taskqueue"
	repositorytool "opsseek/backend/tool/repository"
	"opsseek/backend/version"
	"opsseek/backend/webui"

	"github.com/redis/go-redis/v9"
)

func Run(parent context.Context, logger *slog.Logger, cfg config.Config) (runErr error) {
	roles, err := config.ParseServiceRoles(strings.Join(cfg.ServiceRoles, ","))
	if err != nil {
		return err
	}
	cfg.ServiceRoles = roles
	serviceName := "opsseek-" + strings.Join(cfg.ServiceRoles, "-")
	if cfg.HasRole("server") {
		serviceName = "opsseek-server"
	}
	logger = logger.With("service", serviceName, "roles", cfg.ServiceRoles)
	ctx, stop := context.WithCancel(parent)
	defer stop()
	var webUI http.Handler
	if cfg.HasRole("server") {
		webUI, err = webui.New(cfg.BasePath)
		if err != nil {
			return errors.Join(errors.New("configure web UI"), err)
		}
	}

	build := version.Current()
	shutdownTelemetry, err := observability.Setup(ctx, serviceName, cfg.Environment, cfg.OTLPExporterEndpoint, observability.Build{Version: build.Version, Commit: build.Commit})
	if err != nil {
		return errors.Join(errors.New("configure telemetry"), err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownTelemetry(shutdownCtx); err != nil {
			logger.Warn("shutdown telemetry", "kind", "error", "error_type", "telemetry-shutdown", "error", err)
		}
	}()

	pool, err := database.OpenPool(ctx, cfg.DatabaseURL, logger)
	if err != nil {
		return errors.Join(errors.New("configure PostgreSQL client"), err)
	}
	defer pool.Close()
	var redisClient *redis.Client
	if cfg.CacheBackend == "redis" && (cfg.HasRole("server") || cfg.HasRole("worker")) {
		redisOptions, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return errors.Join(errors.New("configure Redis authorization cache"), err)
		}
		redisClient = redis.NewClient(redisOptions)
		defer func() {
			if closeErr := redisClient.Close(); closeErr != nil {
				logger.Warn("close Redis client", "kind", "error", "error_type", "redis-close", "error", closeErr)
			}
		}()
	}
	migrationCtx, cancelMigration := context.WithTimeout(ctx, 10*time.Minute)
	err = migrations.Apply(migrationCtx, pool)
	cancelMigration()
	if err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	checks := []health.Check{{Name: "postgres", Run: pool.Ping}}
	if redisClient != nil {
		checks = append(checks, health.Check{Name: "redis", Run: func(checkCtx context.Context) error { return redisClient.Ping(checkCtx).Err() }})
	}
	loops := newBackground(logger)
	inspectionStore := inspection.NewStore(pool)
	queue, err := openTaskQueue(cfg, pool)
	if err != nil {
		return fmt.Errorf("configure task queue: %w", err)
	}
	defer func() {
		stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		runErr = errors.Join(runErr, loops.wait(shutdownCtx))
		queue.Close()
	}()
	checks = append(checks, health.Check{Name: "task-queue", Run: queue.Healthy})
	sources := taskSources()
	loops.start(ctx, "task-publisher", time.Second, 10*time.Second, false, func(c context.Context) (bool, error) { return publishTasks(c, pool, queue, sources) })
	if cfg.HasRole("scheduler") {
		if cfg.HistoryMode == "preview" || cfg.HistoryMode == "apply" {
			policy := retention.Policy{Mode: cfg.HistoryMode, Batch: cfg.HistoryBatch, DebugDays: cfg.HistoryDebugDays, CredentialDays: cfg.HistoryCredentialDays, JobDays: cfg.HistoryJobDays}
			loops.start(ctx, "history-retention", 5*time.Minute, 35*time.Second, false, func(c context.Context) (bool, error) {
				if time.Now().UTC().Hour() != cfg.HistoryHour {
					return false, nil
				}
				summary, err := retention.Run(c, pool, policy)
				if summary != nil {
					logger.Info("history retention completed", "mode", policy.Mode, "summary", summary)
				}
				return summary != nil, err
			})
		}
		loops.start(ctx, "scheduler", cfg.InspectionScheduleInterval, time.Minute, false, func(c context.Context) (bool, error) {
			count, err := inspectionStore.ScheduleDue(c, time.Now())
			if count > 0 {
				logger.Info("scheduled inspection runs", "count", count)
			}
			return count > 0, err
		})
	}
	loops.start(ctx, "queue-monitor", 15*time.Second, cfg.DependencyTimeout, false, func(c context.Context) (bool, error) { return false, recordBackground(c, pool, loops) })
	checks = append(checks, health.Check{Name: "background", Run: loops.check, Details: loops.details})
	if !cfg.HasRole("server") && !cfg.HasRole("worker") {
		handler := httpapi.NewRouter(logger, health.NewService(serviceName, cfg.DependencyTimeout, checks), build, httpapi.Options{BasePath: cfg.BasePath, LogHealthIgnore: cfg.LogHealthIgnore}, nil, nil)
		return serve(ctx, logger, cfg, handler)
	}
	healthService := health.NewService(serviceName, cfg.DependencyTimeout, checks)
	organizationStore := organization.NewStore(pool)
	organizationService := organization.NewService(organizationStore)
	identityStore := identity.NewStore(pool)
	auditService := audit.NewService(audit.NewStore(pool))
	identityService := identity.NewService(identityStore, cfg.SessionAccessTTL, cfg.SessionRefreshTTL, auditService)
	if cfg.HasRole("server") {
		bootstrapRequired, err := identityService.BootstrapRequired(ctx)
		if err != nil {
			return fmt.Errorf("check administrator initialization: %w", err)
		}
		if bootstrapRequired {
			logger.Warn("administrator initialization required; open the login page to set the admin password")
		}
	}
	var authorizationCache authorization.ScopeCache
	switch cfg.CacheBackend {
	case "memory":
		authorizationCache = authorization.NewMemoryScopeCache()
	case "postgres":
		authorizationCache = authorization.NewPostgresScopeCache(pool)
	case "redis":
		if redisClient != nil {
			authorizationCache = authorization.NewRedisScopeCache(redisClient)
		}
	}
	authorizationStore := authorization.NewStore(pool, authorizationCache)
	authorizationService := authorization.NewService(authorizationStore)
	managementStore := authorization.NewManagementStore(pool)
	managementService := authorization.NewManagementService(managementStore, authorizationService, auditService)
	credentialEncryptor, err := secret.FromEnvironment(cfg.Environment)
	if err != nil {
		return errors.Join(errors.New("configure credential encryption"), err)
	}
	resourceService := resource.NewService(resource.NewStore(pool), credentialEncryptor)
	applicationService := application.NewService(application.NewStore(pool))
	if cfg.StorageBackend == "s3" {
		logger.Warn("S3-compatible object storage backend configured", "kind", "object-storage", "provider", cfg.StorageS3Provider)
	}
	repositoryCache := repositorytool.NewBundleCache(cfg.RepositoryCacheRoot, cfg.RepositoryCacheMaxBytes)
	repositoryService := repositorysvc.NewServiceWithStorage(repositorysvc.StorageConfig{Backend: cfg.StorageBackend, Root: cfg.RepositoryLocalRoot, Endpoint: cfg.StorageS3Endpoint, Bucket: cfg.StorageS3Bucket, Prefix: cfg.StorageS3Prefix, AccessKey: cfg.StorageS3AccessKey, SecretKey: cfg.StorageS3SecretKey, UseSSL: cfg.StorageS3UseSSL, Postgres: pool, Cache: repositoryCache, Timeout: cfg.RepositoryTimeout}, cfg.RepositoryMaxBundleBytes, resourceService)
	if cfg.HasRole("server") {
		go func() {
			ticker := time.NewTicker(10 * time.Minute)
			defer ticker.Stop()
			for {
				if err := repositoryService.CleanExpiredDrafts(ctx); err != nil && ctx.Err() == nil {
					logger.Warn("clean expired bundle drafts", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	connectorLimits := connector.DefaultLimits()
	connectorLimits.Timeout = cfg.ConnectorTimeout
	connectorLimits.MaxConcurrent = cfg.ConnectorMaxConcurrency
	connectorLimits.MaxResponseBytes = cfg.ConnectorMaxResponseBytes
	connectorRegistry, err := connector.DefaultRegistry(connectorLimits)
	if err != nil {
		return fmt.Errorf("build connector registry: %w", err)
	}
	connectorService := connector.NewService(connectorRegistry, resourceService, connector.NewStore(pool), connectorLimits)
	connectorService.SetPostgresPool(pool)
	connectorService.SetRepositoryStorage(connector.RepositoryStorageConfig{Backend: cfg.StorageBackend, Root: cfg.RepositoryLocalRoot, Endpoint: cfg.StorageS3Endpoint, Bucket: cfg.StorageS3Bucket, Prefix: cfg.StorageS3Prefix, AccessKey: cfg.StorageS3AccessKey, SecretKey: cfg.StorageS3SecretKey, UseSSL: cfg.StorageS3UseSSL, Cache: repositoryCache, Timeout: cfg.RepositoryTimeout})
	applicationService.SetBindingValidator(connectorService)
	applicationService.SetListenerResolver(connectorService)
	llmService := llm.NewService(llm.NewStore(pool), llm.NewProviderStore(pool, credentialEncryptor))
	skillStore := skill.NewStore(pool)
	builtInPackages, err := skillbuiltin.Packages()
	if err != nil {
		return fmt.Errorf("load built-in skills: %w", err)
	}
	if _, err = skillStore.InstallBuiltins(ctx, builtInPackages); err != nil {
		return fmt.Errorf("install built-in skills: %w", err)
	}
	skillService := skill.NewService(skillStore, skill.NewCatalog(pool, builtInPackages...), resourceService)
	expertVersions := expert.NewVersionStore(pool)
	expertCatalog := expert.NewExpertCatalog(pool)
	expertGroupCatalog := expert.NewExpertGroupCatalog(pool)
	expertService := expert.NewService(expertVersions, expertCatalog)
	expertResolver := expert.NewResolver(expertCatalog, expertVersions)
	inspectionService := inspection.NewService(inspectionStore, resourceService, expertCatalog).WithApplications(applicationService).WithExpertGroups(expertGroupCatalog).WithExecutionResolver(expertResolver).WithPlanResolver(skillService).
		WithModelValidation(llmService.ValidateInspectionModel).WithNotificationSecurity(credentialEncryptor, notification.DefaultProviderRegistry())
	mcpService := mcp.NewServiceWithSecurity(resourceService, mcp.NewStore(pool), cfg.MCPEnhancedSecurity)
	connectorService.SetAgentHealthTester(mcpService)
	connectorProvider := connectorService.EngineProvider()
	mcpProvider := mcpService.EngineProvider()
	contextTooling := engine.NewContextTooling(
		engine.ResourceServiceReader{Reader: resourceService},
		connectorProvider,
		mcpProvider,
	)
	aiStore := engine.NewPostgresStore(pool)
	workflowRunStore := engine.NewPostgresWorkflowRunStore(pool)
	workflowRetriever := knowledge.ResourceRetriever{
		Resources:      resourceService,
		Sources:        resourceService,
		Pool:           pool,
		Embedder:       llmService,
		CheckAgentTool: mcpService.CheckTool,
		AgentCall: func(callCtx context.Context, mcpResourceID, toolName string, arguments map[string]any) (json.RawMessage, error) {
			return mcpService.Call(callCtx, mcpResourceID, toolName, arguments)
		},
	}
	connectorService.CheckKnowledge = workflowRetriever.CheckConnection
	connectorService.CheckBundleDraft = repositoryService.CheckBundleDraft
	contextTooling.Gateway.AuditStore = aiStore
	modelBuilder := func(ctx context.Context, scopeID, providerID, modelName string, purpose engine.Purpose) (engine.ModelBuildResult, error) {
		resolved, client, err := llmService.BuildModel(ctx, scopeID, providerID, modelName, llm.Purpose(purpose))
		if err != nil {
			return engine.ModelBuildResult{}, err
		}
		return engine.ModelBuildResult{Client: client, ProviderID: resolved.Provider.ID, ProviderName: resolved.Provider.Name, ProviderRevision: resolved.Provider.UpdatedAt, ModelName: resolved.Model.Name, Capabilities: resolved.Model.Tags, ContextWindowTokens: resolved.Model.ContextWindowTokens, MaxOutputTokens: resolved.Model.MaxOutputTokens, Temperature: resolved.Model.Temperature}, nil
	}
	engineRuntime := engine.NewWithContextAndStore(engine.NewAgentRunner(modelBuilder), contextTooling.Resolver, contextTooling.Gateway, aiStore).
		WithMaxConcurrency(cfg.EngineMaxConcurrency).
		WithExpertResolver(expertResolver).
		WithPlanResolver(skillService).
		WithKnowledgeRetriever(workflowRetriever)
	// Admission happens before Orchestrator.Process starts this context, so the
	// execution budget measures model and tool work and excludes queue wait time.
	diagnosisService := diagnosis.NewOrchestrator(diagnosis.NewService(diagnosis.NewStore(pool), resourceService, applicationService).WithCapabilities(skillService, expertResolver).WithDefaultCollaboration(cfg.DiagnosisCollaboration).WithModelValidation(llmService.ValidateDiagnosisModel), engineRuntime, engine.DefaultBudget().Timeout).
		WithAuthorization(authorizationService).
		WithSubagentLimits(cfg.DiagnosisMaxSubagents, cfg.DiagnosisSubagentConcurrency)
	workflowService := engine.NewWorkflowService(workflowRunStore, engineRuntime, contextTooling, workflowRetriever, aiStore).WithAdmission(engineRuntime)
	host, _ := os.Hostname()
	owner := fmt.Sprintf("%s:%s:%d:%d", serviceName, host, os.Getpid(), time.Now().UnixNano())
	kinds := []string{"diagnosis", "diagnosis-chain", "workflow"}
	worker := inspection.NewWorker(inspectionStore, inspectionRunner{engine: engineRuntime, resources: resourceService, applications: applicationService, access: authorizationService}, owner, cfg.InspectionLeaseDuration, engineRuntime)
	if cfg.HasRole("worker") {
		kinds = append(kinds, "inspection")
		loops.start(ctx, "notification-dispatch", time.Second, 30*time.Second, true, inspectionStore.DispatchNotification)
		notifier := inspection.NewNotificationWorker(inspectionStore, credentialEncryptor, inspection.NotifySender{}, owner+":notification", cfg.InspectionLeaseDuration)
		loops.start(ctx, "notification", cfg.MQPollInterval, 0, true, func(c context.Context) (bool, error) {
			return dispatchOnce(c, queue, []string{"notification"}, nil, func(c context.Context, t taskqueue.Task) error {
				c, stop := context.WithTimeout(c, min(30*time.Second, cfg.InspectionLeaseDuration/2))
				defer stop()
				_, err := notifier.Process(c, t.ID)
				return err
			})
		})
		indexWorker := knowledge.IndexWorker{Retriever: workflowRetriever, Owner: owner + ":knowledge-index", LeaseDuration: cfg.InspectionLeaseDuration}
		loops.start(ctx, "knowledge-index", 2*time.Second, 0, true, func(c context.Context) (bool, error) {
			return dispatchOnce(c, queue, []string{"knowledge"}, nil, func(c context.Context, t taskqueue.Task) error {
				c, stop := context.WithTimeout(c, 10*time.Minute)
				defer stop()
				_, err := indexWorker.Process(c, t.ID)
				return err
			})
		})
	}
	startExecutionConsumers(ctx, loops, queue, engineRuntime, cfg.EngineMaxConcurrency, cfg.MQPollInterval, kinds, func(c context.Context, t taskqueue.Task) error {
		switch t.Kind {
		case "diagnosis":
			return diagnosisService.Process(c, t.ID)
		case "diagnosis-chain":
			return diagnosisService.ProcessCausalChain(c, t.ID)
		case "inspection":
			_, err := worker.Process(c, t.ID)
			return err
		case "workflow":
			return executeQueuedWorkflow(c, t.ID, workflowRunStore, workflowService, resourceService, authorizationService)
		default:
			return fmt.Errorf("unsupported execution kind %q", t.Kind)
		}
	})
	if !cfg.HasRole("server") {
		handler := httpapi.NewRouter(logger, healthService, build, httpapi.Options{BasePath: cfg.BasePath, LogHealthIgnore: cfg.LogHealthIgnore}, nil, nil)
		return serve(ctx, logger, cfg, handler)
	}
	engineCatalog := engine.NewCatalogService(engine.NewCatalogStore(pool))

	handler := httpapi.NewRouter(logger, healthService, build, httpapi.Options{
		BasePath:                 cfg.BasePath,
		TrustedProxies:           cfg.TrustedProxies,
		Identity:                 identityService,
		Users:                    identityService,
		Authorization:            authorizationService,
		Access:                   managementService,
		Auditor:                  auditService,
		AuditLog:                 auditService,
		Resources:                resourceService,
		Connectors:               connectorService,
		LLMs:                     llmService,
		Skills:                   skillService,
		Experts:                  expertService,
		EngineCatalog:            engineCatalog,
		EngineEvents:             aiStore,
		EngineToolCalls:          aiStore,
		EngineEvidence:           aiStore,
		Observability:            observability.NewQuery(pool),
		KnowledgeRetriever:       workflowRetriever,
		KnowledgeIndexManager:    workflowRetriever,
		WorkflowRuns:             workflowRunStore,
		WorkflowExecutor:         workflowService,
		Diagnosis:                diagnosisService,
		Inspection:               inspectionService,
		MCP:                      mcpService,
		RepositoryBundles:        repositoryService,
		Applications:             applicationService,
		CookieSecure:             cfg.CookieSecure,
		Production:               cfg.Environment == "production",
		AllowedOrigins:           cfg.AllowedOrigins,
		MaxBodyBytes:             cfg.HTTPMaxBodyBytes,
		RepositoryMaxBundleBytes: cfg.RepositoryMaxBundleBytes,
		RateLimitPerMinute:       cfg.HTTPRateLimitPerMinute,
		LogHealthIgnore:          cfg.LogHealthIgnore,
	}, organizationService, webUI)
	return serve(ctx, logger, cfg, handler)
}

func serve(ctx context.Context, logger *slog.Logger, cfg config.Config, handler http.Handler) error {
	listenAddress := fmt.Sprintf(":%d", cfg.ListenPort)
	server := &http.Server{
		Addr:              listenAddress,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", listenAddress, err)
	}
	defer listener.Close()
	boundAddress := listener.Addr().String()
	accessAddress := accessURL(boundAddress, cfg.BasePath)
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("service listening", "kind", "service-start", "listen", boundAddress, "url", accessAddress, "base_path", cfg.BasePath, "environment", cfg.Environment, "roles", cfg.ServiceRoles)
		serverErr <- server.Serve(listener)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return errors.Join(errors.New("shutdown server"), err)
		}
		return nil
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// accessURL turns the bound listener address into a browser-friendly URL.
// Wildcard addresses describe the bind interface, so localhost is clearer for
// local development while preserving an explicitly configured host.
func accessURL(listenAddress, basePath string) string {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil || port == "" {
		return "http://" + strings.TrimRight(listenAddress, "/") + normalizedBasePath(basePath)
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + normalizedBasePath(basePath)
}

func normalizedBasePath(basePath string) string {
	basePath = strings.TrimSpace(basePath)
	if basePath == "" || basePath == "/" {
		return "/"
	}
	return "/" + strings.Trim(basePath, "/") + "/"
}
