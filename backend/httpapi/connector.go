package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/connector"
	kclient "opsseek/backend/mcpserver/kubernetes/client"
	"opsseek/backend/resource"
)

type connectorService interface {
	Test(context.Context, string, string) (connector.Check, error)
	Latest(context.Context, string) (connector.Check, error)
}
type kubernetesWorkloadService interface {
	ListKubernetesContexts(context.Context, string) ([]kclient.ContextOption, error)
	ListKubernetesNamespaces(context.Context, string, string) ([]connector.KubernetesNamespace, error)
	ListKubernetesWorkloads(context.Context, string, string, string, string, int) (connector.WorkloadDiscovery, error)
}
type applicationCandidateDiscoveryService interface {
	DiscoverApplicationCandidates(context.Context, connector.ApplicationCandidateRequest) (connector.ApplicationCandidateDiscovery, error)
}
type connectorHandler struct {
	service connectorService
	auditor audit.Logger
}

func registerConnectorRoutes(router chi.Router, service connectorService, auditor audit.Logger, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	if service == nil {
		return
	}
	handler := connectorHandler{service: service, auditor: auditor}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	if workloads, ok := service.(kubernetesWorkloadService); ok {
		router.With(guard(authorization.ResourceUse)).Get("/resources/{resourceID}/kubernetes/contexts", func(w http.ResponseWriter, r *http.Request) {
			items, err := workloads.ListKubernetesContexts(r.Context(), chi.URLParam(r, "resourceID"))
			if err != nil {
				writeConnectorError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, collection(items))
		})
		router.With(guard(authorization.ResourceUse)).Get("/resources/{resourceID}/kubernetes/namespaces", func(w http.ResponseWriter, r *http.Request) {
			items, err := workloads.ListKubernetesNamespaces(r.Context(), chi.URLParam(r, "resourceID"), r.URL.Query().Get("context"))
			if err != nil {
				writeConnectorError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, collection(items))
		})
		router.With(guard(authorization.ResourceUse)).Get("/resources/{resourceID}/kubernetes/workloads", func(w http.ResponseWriter, r *http.Request) {
			namespace := r.URL.Query().Get("namespace")
			contextName := r.URL.Query().Get("context")
			filters := r.URL.Query().Get("filters")
			limit := 100
			if raw := r.URL.Query().Get("limit"); raw != "" {
				if parsed, err := strconv.Atoi(raw); err == nil {
					limit = parsed
				}
			}
			items, err := workloads.ListKubernetesWorkloads(r.Context(), chi.URLParam(r, "resourceID"), contextName, namespace, filters, limit)
			if err != nil {
				writeConnectorError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, items)
		})
	}
	if candidates, ok := service.(applicationCandidateDiscoveryService); ok {
		router.With(guard(authorization.ResourceUse)).Post("/application-candidates", func(w http.ResponseWriter, r *http.Request) {
			var body connector.ApplicationCandidateRequest
			if !decodeRequest(w, r, &body) {
				return
			}
			result, err := candidates.DiscoverApplicationCandidates(r.Context(), body)
			if err != nil {
				writeConnectorError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, result)
		})
	}
	router.With(guard(authorization.ResourceUse)).Post("/resources/{resourceID}/connection-tests", handler.test)

	if tester, ok := service.(interface {
		TestResourceDraft(context.Context, connector.ResourceDraft) error
	}); ok {
		router.Post("/connection-tests/resource-draft", func(w http.ResponseWriter, r *http.Request) {
			var draft connector.ResourceDraft
			if !decodeRequest(w, r, &draft) {
				return
			}
			permission := authorization.ResourceUpdate
			if draft.ID == "" {
				permission = authorization.ResourceCreate
			}
			guard(permission)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				run := func(ctx context.Context) {
					result := connector.CheckDraft(ctx, draft, tester.TestResourceDraft)
					if auditor != nil {
						_ = auditor.Record(ctx, audit.Event{ActorUserID: currentUser(r).ID, Action: "resource.connection_test_draft", TargetType: "resource", TargetID: draft.ID, Result: result.Status, RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r), Details: map[string]any{"kind": draft.Kind, "latency_ms": result.LatencyMS}})
					}
					writeJSON(w, http.StatusOK, result)
				}
				if draft.Kind == "KnowledgeBase" && draft.Form == "Agent" {
					guard(authorization.ResourceUse)(http.HandlerFunc(func(w http.ResponseWriter, authorized *http.Request) {
						use, _ := authorization.ResourceFilterFromContext(authorized.Context())
						run(authorization.WithResourceUseFilter(r.Context(), use))
					})).ServeHTTP(w, r)
					return
				}
				run(r.Context())
			})).ServeHTTP(w, r)
		})
	}
	drafts := map[string]http.HandlerFunc{
		"docker":        draftTest(connector.TestDockerDraft),
		"kubernetes":    draftTest(connector.TestKubernetesDraft),
		"host":          draftTest(connector.TestHostDraft),
		"postgresql":    draftTest(connector.TestPostgreSQLDraft),
		"redis":         draftTest(connector.TestRedisDraft),
		"tongrds":       draftTest(connector.TestTongRDSDraft),
		"nacos":         draftTest(connector.TestNacosDraft),
		"mysql":         draftTest(connector.TestMySQLDraft),
		"mongodb":       draftTest(connector.TestMongoDBDraft),
		"oracle":        draftTest(connector.TestOracleDraft),
		"oceanbase":     draftTest(connector.TestOceanBaseDraft),
		"rabbitmq":      draftTest(connector.TestRabbitMQDraft),
		"nats":          draftTest(connector.TestNATSDraft),
		"kafka":         draftTest(connector.TestKafkaDraft),
		"rocketmq":      draftTest(connector.TestRocketMQDraft),
		"elasticsearch": draftTest(connector.TestElasticsearchDraft),
		"minio":         draftTest(connector.TestMinIODraft),
		"prometheus":    draftTest(connector.TestPrometheusDraft),
		"loki":          draftTest(connector.TestLokiDraft),
		"tempo":         draftTest(connector.TestTempoDraft),
		"jaeger":        draftTest(connector.TestJaegerDraft),
		"skywalking":    draftTest(connector.TestSkywalkingDraft),
		"alertmanager":  draftTest(connector.TestAlertmanagerDraft),
	}
	router.With(guard(authorization.ResourceUpdate)).Post("/connection-tests/draft", func(w http.ResponseWriter, r *http.Request) {
		kinds := r.URL.Query()["kind"]
		if len(kinds) != 1 || drafts[kinds[0]] == nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "A single supported draft kind is required")
			return
		}
		drafts[kinds[0]](w, r)
	})
	router.With(guard(authorization.ResourceRead)).Get("/resources/{resourceID}/connection-tests/latest", handler.latest)
}

func draftTest[T any](test func(context.Context, T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input *T
		if !decodeRequest(w, r, &input) {
			return
		}
		if input == nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "Draft configuration is required")
			return
		}
		writeJSON(w, http.StatusOK, connector.CheckDraft(r.Context(), *input, test))
	}
}

func (h connectorHandler) test(writer http.ResponseWriter, request *http.Request) {
	check, err := h.service.Test(request.Context(), currentUser(request).ID, chi.URLParam(request, "resourceID"))
	if err != nil {
		writeConnectorError(writer, request, err)
		return
	}
	if h.auditor != nil {
		result := check.Status
		_ = h.auditor.Record(request.Context(), audit.Event{
			ActorUserID: currentUser(request).ID, Action: "resource.connection_test", TargetType: "resource",
			TargetID: check.ResourceID, Result: result, RequestID: middleware.GetReqID(request.Context()),
			ClientIP: requestClientIP(request), Details: map[string]any{
				"error_category": check.ErrorCategory, "latency_ms": check.LatencyMS, "capabilities": check.Capabilities,
			},
		})
	}
	writeJSON(writer, http.StatusOK, check)
}

func (h connectorHandler) latest(writer http.ResponseWriter, request *http.Request) {
	check, err := h.service.Latest(request.Context(), chi.URLParam(request, "resourceID"))
	if err != nil {
		writeConnectorError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, check)
}

func writeConnectorError(writer http.ResponseWriter, request *http.Request, err error) {
	switch {
	case errors.Is(err, authorization.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
	case errors.Is(err, resource.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "not_found", "Resource not found")
	case errors.Is(err, connector.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "connection_check_not_found", "No connection test has been recorded")
	case errors.Is(err, connector.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, connector.ErrUnsupported):
		writeError(writer, request, http.StatusBadRequest, "unsupported", err.Error())
	default:
		writeInternalError(writer, request, "connector operation", err)
	}
}
