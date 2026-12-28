package httpapi

import (
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/health"
	"opsseek/backend/observability"
	"opsseek/backend/version"
)

type Options struct {
	BasePath                 string
	TrustedProxies           []netip.Prefix
	Identity                 identityService
	Users                    userManagementService
	Authorization            authorizationService
	Access                   accessManagementService
	Auditor                  audit.Logger
	AuditLog                 auditQueryService
	Resources                resourceService
	Connectors               connectorService
	LLMs                     llmService
	Skills                   skillService
	Experts                  expertService
	EngineCatalog            engineCatalogService
	EngineEvents             engine.EventStore
	EngineToolCalls          engine.ToolCallStore
	EngineEvidence           engine.EvidenceStore
	Observability            *observability.Query
	KnowledgeRetriever       engine.KnowledgeRetriever
	KnowledgeIndexManager    knowledgeIndexManager
	WorkflowRuns             engine.WorkflowRunStore
	WorkflowExecutor         workflowExecutionService
	Diagnosis                diagnosisService
	Inspection               inspectionService
	MCP                      mcpService
	RepositoryBundles        repositoryBundleService
	Applications             applicationService
	CookieSecure             bool
	Production               bool
	AllowedOrigins           []string
	MaxBodyBytes             int64
	RepositoryMaxBundleBytes int64
	RateLimitPerMinute       int
	LogHealthIgnore          bool
}

func NewRouter(logger *slog.Logger, healthService *health.Service, build version.Info, options Options, organizationService organizationService, webUI http.Handler) http.Handler {
	basePath := options.BasePath
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(requestLoggerContext(logger))
	router.Use(trustedProxyClientIP(options.TrustedProxies))
	router.Use(recoverer(logger))
	router.Use(securityHeaders(options.Production))
	router.Use(corsPolicy(options.AllowedOrigins))
	router.Use(csrfProtection(options.AllowedOrigins))
	router.Use(requestBodyLimit(options.MaxBodyBytes, options.RepositoryMaxBundleBytes))
	router.Use(newClientRateLimiter(options.RateLimitPerMinute).middleware)
	router.Use(requestLogger(logger, basePath, options.LogHealthIgnore))

	app := chi.NewRouter()
	app.Get("/health/live", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, health.Liveness(healthService.Name(), build))
	})
	app.Get("/health/ready", func(writer http.ResponseWriter, request *http.Request) {
		report := healthService.Readiness(request.Context(), build)
		status := http.StatusOK
		if report.Status != "ready" {
			status = http.StatusServiceUnavailable
		}
		writeJSON(writer, status, report)
	})
	if organizationService != nil || options.Identity != nil {
		app.Route("/api/v1", func(router chi.Router) {
			if organizationService != nil {
				organizationRouter := router
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Identity != nil {
					organizationRouter = router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				}
				if options.Authorization != nil {
					authorizationMiddleware := authorizationHandler{service: options.Authorization}
					requirePermission = authorizationMiddleware.requirePermission
				}
				registerOrganizationRoutes(organizationRouter, organizationService, path.Join(basePath, "api/v1"), requirePermission, options.Access)
			}
			if options.Identity != nil && options.Applications != nil {
				applicationRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requireApplicationPermission
				}
				registerApplicationRoutes(applicationRouter, options.Applications, path.Join(basePath, "api/v1"), requirePermission)
			}
			if options.Identity != nil {
				registerAuthRoutes(router, options.Identity, basePath, options.CookieSecure, options.Access)
				router.With(authHandler{service: options.Identity}.requireAuth).Get("/mock/errors", mockError)
			}
			if options.Identity != nil && (options.Users != nil || options.Access != nil) {
				managementRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				registerAccessRoutes(managementRouter, options.Users, options.Access, options.Auditor, options.AuditLog)
			}
			if options.Identity != nil && options.Authorization != nil && options.AuditLog != nil {
				auditRouter := router.With(authHandler{service: options.Identity}.requireAuth)
				registerAuditAuthorizationRoutes(auditRouter, options.Authorization, options.AuditLog)
			}
			if options.Identity != nil && (options.Resources != nil || options.Connectors != nil) {
				resourceRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requirePermission
				}
				registerResourceRoutes(resourceRouter, options.Resources, options.Auditor, options.Authorization)
				registerRepositoryRoutes(resourceRouter, options.RepositoryBundles, options.Resources, options.Auditor, requirePermission, options.RepositoryMaxBundleBytes)
				registerConnectorRoutes(resourceRouter, options.Connectors, options.Auditor, requirePermission)
			}
			if options.Identity != nil && (options.LLMs != nil || options.Skills != nil || options.EngineCatalog != nil) {
				aiRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requirePermission
				}
				var connectionChecks connectionCheckRecorder
				if recorder, ok := options.Connectors.(connectionCheckRecorder); ok {
					connectionChecks = recorder
				}
				registerAIRoutes(aiRouter, options.LLMs, options.Skills, options.Experts, options.Authorization, options.Auditor, connectionChecks, requirePermission)
				registerEngineCatalogRoutes(aiRouter, options.EngineCatalog, requirePermission)
				var executionAccess engine.ExecutionAccessStore
				if access, ok := options.EngineEvents.(engine.ExecutionAccessStore); ok {
					executionAccess = access
				}
				executionRouter := aiRouter.With(withInspectionVisibility(options.Authorization))
				registerEngineEventRoutes(executionRouter, options.EngineEvents, executionAccess, requirePermission)
				registerEngineToolRoutes(executionRouter, options.EngineToolCalls, executionAccess, requirePermission)
				registerEngineEvidenceRoutes(aiRouter, options.EngineEvidence, requirePermission)
				registerWorkflowRoutes(aiRouter, options.Resources, options.WorkflowRuns, options.WorkflowExecutor, options.EngineEvents, requirePermission)
				registerKnowledgeRoutes(aiRouter, options.KnowledgeRetriever, options.KnowledgeIndexManager, requirePermission)
				registerObservabilityRoutes(aiRouter, options.Observability, requirePermission, options.Authorization)
			}
			if options.Identity != nil && options.Diagnosis != nil {
				diagnosisRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requirePermission
				}
				registerDiagnosisRoutes(diagnosisRouter, options.Diagnosis, options.Auditor, requirePermission, options.Authorization)
			}
			if options.Identity != nil && options.Inspection != nil {
				inspectionRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requirePermission
				}
				registerInspectionRoutes(inspectionRouter, options.Inspection, options.Auditor, requirePermission, options.Authorization)
			}
			if options.Identity != nil && options.MCP != nil {
				operationRouter := router.With(authHandler{service: options.Identity}.requireAuth).With(requireAuthorizationConfigured(options.Authorization))
				var requirePermission func(authorization.Permission) func(http.Handler) http.Handler
				if options.Authorization != nil {
					requirePermission = (authorizationHandler{service: options.Authorization}).requirePermission
				}
				registerMCPRoutes(operationRouter, options.MCP, options.Auditor, requirePermission)
			}
		})
	}

	app.NotFound(func(writer http.ResponseWriter, request *http.Request) {
		if webUI != nil && canServeWebUI(request, basePath) {
			webUI.ServeHTTP(writer, request)
			return
		}
		writeError(writer, request, http.StatusNotFound, "not_found", "Route not found")
	})
	app.MethodNotAllowed(func(writer http.ResponseWriter, request *http.Request) {
		writeError(writer, request, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed")
	})
	router.Mount(basePath, app)

	router.NotFound(func(writer http.ResponseWriter, request *http.Request) {
		writeError(writer, request, http.StatusNotFound, "not_found", "Route not found")
	})
	router.MethodNotAllowed(func(writer http.ResponseWriter, request *http.Request) {
		writeError(writer, request, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed")
	})

	return otelhttp.NewHandler(router, "opsseek.http")
}

func canServeWebUI(request *http.Request, basePath string) bool {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		return false
	}
	relativePath := request.URL.Path
	if basePath != "/" {
		relativePath = strings.TrimPrefix(relativePath, basePath)
	}
	return relativePath != "/api" && !strings.HasPrefix(relativePath, "/api/") && relativePath != "/health" && !strings.HasPrefix(relativePath, "/health/")
}
