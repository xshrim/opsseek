package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/identity"
	"opsseek/backend/organization"
)

const maxRequestBodyBytes = 1 << 20

type organizationService interface {
	GetPlatform(context.Context) (organization.Platform, error)
	CreateTeam(context.Context, organization.CreateTeamInput) (organization.Team, error)
	ListTeams(context.Context, organization.Pagination) (organization.Page[organization.Team], error)
	GetTeam(context.Context, string) (organization.Team, error)
	UpdateTeam(context.Context, string, organization.UpdateTeamInput) (organization.Team, error)
	DeleteTeam(context.Context, string, organization.DeleteInput) (organization.DeleteSummary, error)
	CreateProject(context.Context, organization.CreateProjectInput) (organization.Project, error)
	ListProjects(context.Context, string, organization.Pagination) (organization.Page[organization.Project], error)
	GetProject(context.Context, string) (organization.Project, error)
	UpdateProject(context.Context, string, organization.UpdateProjectInput) (organization.Project, error)
	DeleteProject(context.Context, string, organization.DeleteInput) (organization.DeleteSummary, error)
}

type organizationHandler struct {
	service     organizationService
	apiBasePath string
}

type createTeamRequest struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon"`
	Labels      map[string]string `json:"labels"`
	OwnerIDs    []string          `json:"owner_ids"`
}

type createProjectRequest struct {
	Name               string                    `json:"name"`
	ID                 string                    `json:"id"`
	Description        string                    `json:"description"`
	Icon               string                    `json:"icon"`
	Labels             map[string]string         `json:"labels"`
	ImportanceLevel    string                    `json:"importance_level"`
	TechnicalOwnerIDs  []string                  `json:"technical_owner_ids"`
	OperationsOwnerIDs []string                  `json:"operations_owner_ids"`
	Applications       []application.CreateInput `json:"applications"`
}

type updateOrganizationRequest struct {
	Name               *string            `json:"name"`
	Description        *string            `json:"description"`
	Icon               *string            `json:"icon"`
	Labels             *map[string]string `json:"labels"`
	OwnerIDs           *[]string          `json:"owner_ids"`
	ImportanceLevel    *string            `json:"importance_level"`
	TechnicalOwnerIDs  *[]string          `json:"technical_owner_ids"`
	OperationsOwnerIDs *[]string          `json:"operations_owner_ids"`
	Status             *string            `json:"status"`
}

type deleteOrganizationRequest struct {
	ConfirmationName string `json:"confirmation_name"`
	Cascade          bool   `json:"cascade"`
}

func registerOrganizationRoutes(router chi.Router, service organizationService, apiBasePath string, requirePermission func(authorization.Permission) func(http.Handler) http.Handler, platformAdmins ...platformAdminService) {
	handler := organizationHandler{service: service, apiBasePath: apiBasePath}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	platformGuard := func(next http.Handler) http.Handler {
		if len(platformAdmins) == 0 {
			return next
		}
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			user, ok := request.Context().Value(authenticatedUserContextKey{}).(identity.User)
			if !ok {
				next.ServeHTTP(writer, request)
				return
			}
			if platformAdmins[0] == nil {
				writeError(writer, request, http.StatusForbidden, "forbidden", "Platform administrator permission is required")
				return
			}
			allowed, err := platformAdmins[0].IsPlatformAdmin(request.Context(), user.ID)
			if err != nil {
				writeInternalError(writer, request, "platform administrator permission check", err)
				return
			}
			if !allowed {
				writeError(writer, request, http.StatusForbidden, "forbidden", "Platform administrator permission is required")
				return
			}
			next.ServeHTTP(writer, request)
		})
	}
	router.With(guard(authorization.OrganizationRead)).Get("/platform", handler.getPlatform)
	router.Route("/teams", func(router chi.Router) {
		router.With(guard(authorization.OrganizationRead)).Get("/", handler.listTeams)
		router.With(platformGuard).Post("/", handler.createTeam)
		router.Route("/{teamID}", func(router chi.Router) {
			router.With(guard(authorization.OrganizationRead)).Get("/", handler.getTeam)
			router.With(platformGuard).Patch("/", handler.updateTeam)
			router.With(platformGuard).Delete("/", handler.deleteTeam)
			router.With(guard(authorization.OrganizationRead)).Get("/projects", handler.listProjects)
			router.With(guard(authorization.ProjectManage)).Post("/projects", handler.createProject)
		})
	})
	// Keep project handlers as ordinary routes. Mounting a subrouter at
	// /projects/{projectID} installs a wildcard that prevents the independent
	// application workspace routes from being registered on the same mux.
	router.With(guard(authorization.OrganizationRead)).Get("/projects/{projectID}/", handler.getProject)
	router.With(guard(authorization.ProjectManage)).Patch("/projects/{projectID}/", handler.updateProject)
	router.With(guard(authorization.ProjectManage)).Delete("/projects/{projectID}/", handler.deleteProject)
}

func (h organizationHandler) deleteTeam(writer http.ResponseWriter, request *http.Request) {
	var body deleteOrganizationRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	summary, err := h.service.DeleteTeam(request.Context(), chi.URLParam(request, "teamID"), organization.DeleteInput{ConfirmationName: body.ConfirmationName, Cascade: body.Cascade})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, summary)
}

func (h organizationHandler) deleteProject(writer http.ResponseWriter, request *http.Request) {
	var body deleteOrganizationRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	summary, err := h.service.DeleteProject(request.Context(), chi.URLParam(request, "projectID"), organization.DeleteInput{ConfirmationName: body.ConfirmationName, Cascade: body.Cascade})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, summary)
}

func (h organizationHandler) getPlatform(writer http.ResponseWriter, request *http.Request) {
	platform, err := h.service.GetPlatform(request.Context())
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, platform)
}

func (h organizationHandler) createTeam(writer http.ResponseWriter, request *http.Request) {
	var body createTeamRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	team, err := h.service.CreateTeam(request.Context(), organization.CreateTeamInput{
		Name:        body.Name,
		Description: body.Description,
		Icon:        body.Icon,
		Labels:      body.Labels,
		OwnerIDs:    body.OwnerIDs,
	})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writer.Header().Set("Location", h.apiBasePath+"/teams/"+team.ID)
	writeJSON(writer, http.StatusCreated, team)
}

func (h organizationHandler) listTeams(writer http.ResponseWriter, request *http.Request) {
	pagination, ok := parsePagination(writer, request)
	if !ok {
		return
	}
	page, err := h.service.ListTeams(request.Context(), pagination)
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, page)
}

func (h organizationHandler) getTeam(writer http.ResponseWriter, request *http.Request) {
	team, err := h.service.GetTeam(request.Context(), chi.URLParam(request, "teamID"))
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, team)
}

func (h organizationHandler) updateTeam(writer http.ResponseWriter, request *http.Request) {
	var body updateOrganizationRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	team, err := h.service.UpdateTeam(request.Context(), chi.URLParam(request, "teamID"), organization.UpdateTeamInput{
		Name:        body.Name,
		Description: body.Description,
		Icon:        body.Icon,
		Labels:      body.Labels,
		OwnerIDs:    body.OwnerIDs,
		Status:      body.Status,
	})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, team)
}

func (h organizationHandler) createProject(writer http.ResponseWriter, request *http.Request) {
	var body createProjectRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	project, err := h.service.CreateProject(request.Context(), organization.CreateProjectInput{
		TeamID:             chi.URLParam(request, "teamID"),
		Name:               body.Name,
		ID:                 body.ID,
		Description:        body.Description,
		Icon:               body.Icon,
		Labels:             body.Labels,
		ImportanceLevel:    body.ImportanceLevel,
		TechnicalOwnerIDs:  body.TechnicalOwnerIDs,
		OperationsOwnerIDs: body.OperationsOwnerIDs,
		Applications:       body.Applications,
	})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writer.Header().Set("Location", h.apiBasePath+"/projects/"+project.ID)
	writeJSON(writer, http.StatusCreated, project)
}

func (h organizationHandler) listProjects(writer http.ResponseWriter, request *http.Request) {
	pagination, ok := parsePagination(writer, request)
	if !ok {
		return
	}
	page, err := h.service.ListProjects(request.Context(), chi.URLParam(request, "teamID"), pagination)
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, page)
}

func (h organizationHandler) getProject(writer http.ResponseWriter, request *http.Request) {
	project, err := h.service.GetProject(request.Context(), chi.URLParam(request, "projectID"))
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, project)
}

func (h organizationHandler) updateProject(writer http.ResponseWriter, request *http.Request) {
	var body updateOrganizationRequest
	if !decodeRequest(writer, request, &body) {
		return
	}
	project, err := h.service.UpdateProject(request.Context(), chi.URLParam(request, "projectID"), organization.UpdateProjectInput{
		Name:               body.Name,
		Description:        body.Description,
		Icon:               body.Icon,
		Labels:             body.Labels,
		ImportanceLevel:    body.ImportanceLevel,
		TechnicalOwnerIDs:  body.TechnicalOwnerIDs,
		OperationsOwnerIDs: body.OperationsOwnerIDs,
		Status:             body.Status,
	})
	if err != nil {
		writeOrganizationError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, project)
}

func decodeRequest(writer http.ResponseWriter, request *http.Request, destination any) bool {
	return decodeRequestLimit(writer, request, destination, maxRequestBodyBytes)
}

func decodeRequestLimit(writer http.ResponseWriter, request *http.Request, destination any, limit int64) bool {
	request.Body = http.MaxBytesReader(writer, request.Body, limit)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(writer, request, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body exceeds the size limit")
			return false
		}
		writeError(writer, request, http.StatusBadRequest, "invalid_json", "Request body must contain a valid JSON object")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(writer, request, http.StatusBadRequest, "invalid_json", "Request body must contain a single JSON object")
		return false
	}
	return true
}

func parsePagination(writer http.ResponseWriter, request *http.Request) (organization.Pagination, bool) {
	query := request.URL.Query()
	_, hasPage := query["page"]
	_, hasPageSize := query["page_size"]
	if hasPage != hasPageSize {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "page and page_size must be provided together")
		return organization.Pagination{}, false
	}
	page, err := parseOptionalPositiveInt(request.URL.Query().Get("page"))
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "page must be a positive integer")
		return organization.Pagination{}, false
	}
	pageSize, err := parseOptionalPositiveInt(request.URL.Query().Get("page_size"))
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "invalid_request", "page_size must be a positive integer")
		return organization.Pagination{}, false
	}
	return organization.Pagination{Page: page, PageSize: pageSize}, true
}

func parseOptionalPositiveInt(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < 1 {
		return 0, errors.New("not a positive integer")
	}
	return number, nil
}

func writeOrganizationError(writer http.ResponseWriter, request *http.Request, err error) {
	var validationError *organization.ValidationError
	var deleteBlocked *organization.DeleteBlockedError
	switch {
	case errors.As(err, &validationError):
		writeError(writer, request, http.StatusBadRequest, "invalid_request", validationError.Message)
	case errors.Is(err, organization.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "not_found", "Organization not found")
	case errors.Is(err, organization.ErrConflict):
		writeError(writer, request, http.StatusConflict, "conflict", "Organization conflicts with existing data")
	case errors.Is(err, organization.ErrParentInactive):
		writeError(writer, request, http.StatusConflict, "parent_inactive", "Parent organization is inactive")
	case errors.As(err, &deleteBlocked):
		writeError(writer, request, http.StatusConflict, "delete_blocked", "Delete requires explicit cascade confirmation")
	default:
		writeInternalError(writer, request, "organization operation", err)
	}
}
