package httpapi

import (
	"context"
	"net/http"

	"opsseek/backend/authorization"
	"opsseek/backend/identity"
)

type authorizationService interface {
	ScopeFilter(context.Context, authorization.Subject, authorization.Permission) (authorization.ScopeFilter, error)
	ResourceFilter(context.Context, authorization.Subject, authorization.Permission) (authorization.ResourceFilter, error)
}

type authorizationHandler struct {
	service authorizationService
}

func requireAuthorizationConfigured(service authorizationService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if service == nil {
				writeError(writer, request, http.StatusServiceUnavailable, "authorization_unavailable", "Authorization service is not configured")
				return
			}
			next.ServeHTTP(writer, request)
		})
	}
}

func (h authorizationHandler) requirePermission(permission authorization.Permission) func(http.Handler) http.Handler {
	return h.permissionGuard(permission, false)
}

func (h authorizationHandler) requireApplicationPermission(permission authorization.Permission) func(http.Handler) http.Handler {
	return h.permissionGuard(permission, true)
}

func (h authorizationHandler) permissionGuard(permission authorization.Permission, applicationRoute bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			user, ok := request.Context().Value(authenticatedUserContextKey{}).(identity.User)
			if !ok {
				writeError(writer, request, http.StatusUnauthorized, "invalid_session", "Authentication is required")
				return
			}
			if resourceScopedPermission(permission) {
				filter, err := h.service.ResourceFilter(request.Context(), authorization.Subject{UserID: user.ID}, permission)
				if err != nil {
					writeInternalError(writer, request, "resource permission lookup", err)
					return
				}
				if len(filter.ScopeIDs) == 0 && len(filter.ResourceIDs) == 0 {
					writeError(writer, request, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
					return
				}
				if permission == authorization.InspectionExecute {
					if prior, ok := authorization.ScopeFilterFromContext(request.Context()); ok && prior.Permission == authorization.InspectionManage {
						var scopes []string
						for _, id := range filter.ScopeIDs {
							if prior.Allows(id) {
								scopes = append(scopes, id)
							}
						}
						if len(scopes) == 0 {
							writeError(writer, request, http.StatusForbidden, "forbidden", "Inspection debug requires both permissions in the same scope")
							return
						}
						filter.ScopeIDs = scopes
						filter.ResourceIDs = nil
					}
				}
				ctx := authorization.WithResourceFilter(request.Context(), filter)
				if permission == authorization.DiagnosisStart || permission == authorization.DiagnosisRead || permission == authorization.InspectionManage || permission == authorization.InspectionExecute {
					useFilter, useErr := h.service.ResourceFilter(request.Context(), authorization.Subject{UserID: user.ID}, authorization.ResourceUse)
					if useErr != nil {
						writeInternalError(writer, request, "resource use permission lookup", useErr)
						return
					}
					ctx = authorization.WithResourceUseFilter(ctx, useFilter)
					readFilter, readErr := h.service.ResourceFilter(request.Context(), authorization.Subject{UserID: user.ID}, authorization.ResourceRead)
					if readErr != nil {
						writeInternalError(writer, request, "diagnosis resource read permission lookup", readErr)
						return
					}
					ctx = authorization.WithResourceReadFilter(ctx, readFilter)
				}
				if permission == authorization.DiagnosisStart || permission == authorization.InspectionExecute {
					if execution, ok := h.service.(interface {
						WithExecutionCapabilities(context.Context, authorization.Subject) (context.Context, error)
					}); ok {
						var capabilityErr error
						ctx, capabilityErr = execution.WithExecutionCapabilities(ctx, authorization.Subject{UserID: user.ID})
						if capabilityErr != nil {
							writeInternalError(writer, request, "execution permission lookup", capabilityErr)
							return
						}
					}
				}
				next.ServeHTTP(writer, request.WithContext(ctx))
				return
			}
			filter, err := h.service.ScopeFilter(request.Context(), authorization.Subject{UserID: user.ID}, permission)
			if err != nil {
				writeInternalError(writer, request, "scope permission lookup", err)
				return
			}
			if len(filter.ScopeIDs) == 0 {
				if permission == authorization.ProjectManage {
					writeError(writer, request, http.StatusForbidden, "forbidden", "缺少项目管理权限")
					return
				}
				writeError(writer, request, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
				return
			}
			ctx := authorization.WithScopeFilter(request.Context(), filter)
			// Keep the project scope separate from resource grants, including individual resources.
			subject := authorization.Subject{UserID: user.ID}
			if applicationRoute {
				read, err := h.service.ResourceFilter(ctx, subject, authorization.ResourceRead)
				if err != nil {
					writeInternalError(writer, request, "project resource read permission lookup", err)
					return
				}
				ctx = authorization.WithResourceReadFilter(ctx, read)
			}
			if permission == authorization.ProjectManage && (applicationRoute || request.Method == http.MethodPost) {
				use, err := h.service.ResourceFilter(ctx, subject, authorization.ResourceUse)
				if err != nil {
					writeInternalError(writer, request, "project resource use permission lookup", err)
					return
				}
				ctx = authorization.WithResourceUseFilter(ctx, use)
			}
			if permission == authorization.ExpertRead || permission == authorization.ExpertGroupRead {
				if execution, ok := h.service.(interface {
					WithExecutionCapabilities(context.Context, authorization.Subject) (context.Context, error)
				}); ok {
					var capabilityErr error
					ctx, capabilityErr = execution.WithExecutionCapabilities(ctx, authorization.Subject{UserID: user.ID})
					if capabilityErr != nil {
						writeInternalError(writer, request, "expert visibility permission lookup", capabilityErr)
						return
					}
				}
			}
			next.ServeHTTP(writer, request.WithContext(ctx))
		})
	}
}

func resourceScopedPermission(permission authorization.Permission) bool {
	switch permission {
	case authorization.ResourceRead, authorization.ResourceUpdate, authorization.ResourceDelete,
		authorization.ResourceUse, authorization.RelationManage,
		authorization.DiagnosisStart, authorization.DiagnosisRead,
		authorization.InspectionManage, authorization.InspectionExecute:
		return true
	default:
		return false
	}
}

func requireScopedUse(writer http.ResponseWriter, request *http.Request, service authorizationService, scopeID string, permissions ...authorization.Permission) bool {
	if service == nil {
		return true
	}
	user, ok := request.Context().Value(authenticatedUserContextKey{}).(identity.User)
	if !ok {
		writeError(writer, request, http.StatusUnauthorized, "invalid_session", "Authentication is required")
		return false
	}
	for _, permission := range permissions {
		filter, err := service.ScopeFilter(request.Context(), authorization.Subject{UserID: user.ID}, permission)
		if err != nil {
			writeInternalError(writer, request, "scope permission lookup", err)
			return false
		}
		if !filter.Allows(scopeID) {
			writeError(writer, request, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
			return false
		}
	}
	return true
}
