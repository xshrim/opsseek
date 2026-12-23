package httpapi

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
	"opsseek/backend/expert"
)

type skillLifecycle interface {
	References(context.Context, string, string) ([]capability.Reference, error)
	DeleteVersion(context.Context, string, string) error
}
type expertLifecycle interface {
	References(context.Context, string, string, string) ([]capability.Reference, error)
	Delete(context.Context, string, string, string) error
	UpdateVersion(context.Context, string, string, map[string]any) (expert.ExpertVersion, error)
	UpdateGroupVersion(context.Context, string, string, map[string]any, []expert.ExpertGroupMember) (expert.ExpertGroupVersion, error)
}

func (h aiHandler) registerLifecycleRoutes(router chi.Router, guard func(authorization.Permission) func(http.Handler) http.Handler) {
	if guard == nil {
		guard = func(authorization.Permission) func(http.Handler) http.Handler {
			return func(h http.Handler) http.Handler { return h }
		}
	}
	if service, ok := h.skills.(skillLifecycle); ok {
		router.With(guard(authorization.SkillManage)).Get("/skills/{skillID}/references", func(w http.ResponseWriter, r *http.Request) {
			refs, err := service.References(r.Context(), chi.URLParam(r, "skillID"), r.URL.Query().Get("version_id"))
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, collection(refs))
		})
		router.With(guard(authorization.SkillManage)).Delete("/skills/{skillID}/versions/{versionID}", func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "skillID")
			if err := service.DeleteVersion(r.Context(), id, chi.URLParam(r, "versionID")); err != nil {
				writeAIError(w, r, err)
				return
			}
			h.record(r, "skill.version.delete", "skill", id, "")
			w.WriteHeader(http.StatusNoContent)
		})
	}
	service, ok := h.experts.(expertLifecycle)
	if !ok {
		return
	}
	for _, route := range []struct {
		path, kind string
		permission authorization.Permission
	}{{"experts", "expert", authorization.ExpertManage}, {"expert-groups", "expert_group", authorization.ExpertGroupManage}} {
		prefix := "/" + route.path + "/{id}"
		router.With(guard(route.permission)).Get(prefix+"/references", func(w http.ResponseWriter, r *http.Request) {
			refs, err := service.References(r.Context(), route.kind, chi.URLParam(r, "id"), r.URL.Query().Get("version_id"))
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, collection(refs))
		})
		remove := func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			if err := service.Delete(r.Context(), route.kind, id, chi.URLParam(r, "versionID")); err != nil {
				writeAIError(w, r, err)
				return
			}
			h.record(r, route.kind+".delete", route.kind, id, "")
			w.WriteHeader(http.StatusNoContent)
		}
		router.With(guard(route.permission)).Delete(prefix, remove)
		router.With(guard(route.permission)).Delete(prefix+"/versions/{versionID}", remove)
		router.With(guard(route.permission)).Patch(prefix+"/versions/{versionID}", func(w http.ResponseWriter, r *http.Request) {
			var body createExpertGroupVersionRequest
			if !decodeRequest(w, r, &body) {
				return
			}
			var item any
			var err error
			id, versionID := chi.URLParam(r, "id"), chi.URLParam(r, "versionID")
			if route.kind == "expert" {
				item, err = service.UpdateVersion(r.Context(), id, versionID, body.Config)
			} else {
				item, err = service.UpdateGroupVersion(r.Context(), id, versionID, body.Config, body.Members)
			}
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			h.record(r, route.kind+".version.update", route.kind, id, "")
			writeJSON(w, http.StatusOK, item)
		})
	}
}
