package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
	"opsseek/backend/connector"
	"opsseek/backend/expert"
	"opsseek/backend/llm"
	"opsseek/backend/resource"
	"opsseek/backend/skill"
	"opsseek/backend/toolcatalog"
)

type llmService interface {
	TestConnection(context.Context, string, string, string, bool) (llm.ConnectionResult, error)
	TestDraftConnection(context.Context, llm.DraftConnection, bool) (llm.ConnectionResult, error)
}

type providerCatalogService interface {
	ListProviders(context.Context, string) ([]llm.Provider, error)
}

type providerCatalogWriterService interface {
	providerCatalogService
	CreateProvider(context.Context, llm.ProviderInput) (llm.Provider, error)
	UpdateProvider(context.Context, string, llm.ProviderPatch) (llm.Provider, error)
	DeleteProvider(context.Context, string) error
}

type connectionCheckRecorder interface {
	RecordCheck(context.Context, connector.Check) (connector.Check, error)
}

type providerConnectionTestRecorder interface {
	RecordConnectionTest(context.Context, string, string, string, int64, time.Time) error
}

type skillService interface {
	Preview(context.Context, skill.ImportInput) ([]skill.Package, error)
	Import(context.Context, string, skill.ImportInput) ([]skill.Version, error)
	GetVersion(context.Context, string) (skill.Version, error)
	ReadFile(context.Context, string, string) (skill.PackageFile, error)
	Export(context.Context, string) (string, []byte, error)
	Copy(context.Context, string, string, string, string) (skill.Version, error)
	Delete(context.Context, string) error
	Update(context.Context, string, skill.SkillPatch) (skill.Skill, error)
	ListSkills(context.Context, string) ([]skill.Skill, error)
	ListSkillsPage(context.Context, string, string, []string, int, int) (skill.SkillPage, error)
	CreateVersion(context.Context, string, skill.CreateVersionInput) (skill.Version, error)
	UpdateVersion(context.Context, string, skill.CreateVersionInput) (skill.Version, error)
	ListVersions(context.Context, string) ([]skill.Version, error)
	Publish(context.Context, string, string, string, string) (skill.Version, error)
	Disable(context.Context, string, string) (skill.Version, error)
	SetDefault(context.Context, string, string, string, string) (skill.Default, error)
	Resolve(context.Context, string, string, string) (skill.Version, error)
}

type expertService interface {
	ListExperts(context.Context, string) ([]expert.Expert, error)
	ListExpertsPage(context.Context, string, string, int, int) (expert.ExpertPage, error)
	CreateExpert(context.Context, expert.ExpertInput) (expert.Expert, error)
	UpdateExpert(context.Context, string, expert.ExpertPatch) (expert.Expert, error)
	CreateVersion(context.Context, string, string, map[string]any) (expert.ExpertVersion, error)
	ListVersions(context.Context, string) ([]expert.ExpertVersion, error)
	PublishVersion(context.Context, string, string) (expert.ExpertVersion, error)
	DisableVersion(context.Context, string, string) (expert.ExpertVersion, error)
	ListExpertGroups(context.Context, string) ([]expert.ExpertGroup, error)
	ListExpertGroupsPage(context.Context, string, string, int, int) (expert.ExpertGroupPage, error)
	CreateExpertGroup(context.Context, expert.ExpertGroupInput) (expert.ExpertGroup, error)
	UpdateExpertGroup(context.Context, string, expert.ExpertGroupPatch) (expert.ExpertGroup, error)
	CreateExpertGroupVersion(context.Context, string, string, map[string]any, []expert.ExpertGroupMember) (expert.ExpertGroupVersion, error)
	ListExpertGroupVersions(context.Context, string) ([]expert.ExpertGroupVersion, error)
	PublishExpertGroupVersion(context.Context, string, string) (expert.ExpertGroupVersion, error)
	DisableExpertGroupVersion(context.Context, string, string) (expert.ExpertGroupVersion, error)
}

type aiHandler struct {
	llms          llmService
	skills        skillService
	authorization authorizationService
	auditor       audit.Logger
	experts       expertService
	checks        connectionCheckRecorder
}

type testProviderRequest struct {
	ScopeID   string `json:"scope_id"`
	ModelName string `json:"model_name"`
	Stream    bool   `json:"stream"`
}
type testDraftProviderRequest struct {
	ScopeID        string   `json:"scope_id"`
	ProviderType   string   `json:"provider_type"`
	Protocol       string   `json:"protocol"`
	BaseURL        string   `json:"base_url"`
	ModelName      string   `json:"model_name"`
	APIKey         string   `json:"api_key"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	ContextWindow  int      `json:"context_window"`
	Temperature    float64  `json:"temperature"`
	Capabilities   []string `json:"capabilities"`
	Stream         bool     `json:"stream"`
}
type createProviderRequest struct {
	ScopeID string             `json:"scope_id"`
	Name    string             `json:"name"`
	Status  string             `json:"status"`
	Config  llm.ProviderConfig `json:"config"`
	APIKey  *string            `json:"api_key"`
}
type updateProviderRequest struct {
	ScopeID *string             `json:"scope_id"`
	Name    *string             `json:"name"`
	Status  *string             `json:"status"`
	Config  *llm.ProviderConfig `json:"config"`
	APIKey  *string             `json:"api_key"`
}
type createSkillVersionRequest struct {
	Files           []skill.FileInput `json:"files"`
	SourceVersionID string            `json:"source_version_id,omitempty"`
	ReleaseNote     string            `json:"release_note,omitempty"`
}
type publishSkillVersionRequest struct {
	ReleaseNote string `json:"release_note,omitempty"`
}
type updateSkillRequest struct {
	Status *string `json:"status"`
}
type setSkillDefaultRequest struct {
	ScopeID        string `json:"scope_id"`
	SkillID        string `json:"skill_id"`
	SkillVersionID string `json:"skill_version_id"`
}
type createExpertVersionRequest struct {
	Config map[string]any `json:"config"`
}
type createExpertRequest struct {
	ScopeID     string         `json:"scope_id"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Tags        []string       `json:"tags"`
	Config      map[string]any `json:"config"`
	Status      string         `json:"status"`
}
type updateExpertRequest struct {
	Description *string   `json:"description"`
	Tags        *[]string `json:"tags"`
	Status      *string   `json:"status"`
}
type createExpertGroupRequest struct {
	ScopeID     string         `json:"scope_id"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Tags        []string       `json:"tags"`
	Config      map[string]any `json:"config"`
	Status      string         `json:"status"`
}
type updateExpertGroupRequest struct {
	Description *string   `json:"description"`
	Tags        *[]string `json:"tags"`
	Status      *string   `json:"status"`
}
type createExpertGroupVersionRequest struct {
	Config  map[string]any             `json:"config"`
	Members []expert.ExpertGroupMember `json:"members"`
}

func registerAIRoutes(router chi.Router, llms llmService, skills skillService, experts expertService, authorizer authorizationService, auditor audit.Logger, checks connectionCheckRecorder, requirePermission func(authorization.Permission) func(http.Handler) http.Handler) {
	h := aiHandler{llms: llms, skills: skills, experts: experts, authorization: authorizer, auditor: auditor, checks: checks}
	h.registerLifecycleRoutes(router, requirePermission)
	if bindings, ok := llms.(providerBindingService); ok {
		registerProviderBindingRoutes(router, bindings, requirePermission)
	}
	if availability, ok := llms.(providerAvailabilityService); ok {
		registerProviderAvailabilityRoute(router, availability, requirePermission)
	}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	if catalog, ok := llms.(providerCatalogService); ok {
		router.With(guard(authorization.ProviderRead)).Get("/providers", func(w http.ResponseWriter, r *http.Request) {
			items, err := catalog.ListProviders(r.Context(), r.URL.Query().Get("scope_id"))
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": items})
		})
		if writer, ok := llms.(providerCatalogWriterService); ok {
			router.With(guard(authorization.ProviderManage)).Post("/providers", func(w http.ResponseWriter, r *http.Request) {
				var body createProviderRequest
				if !decodeRequest(w, r, &body) {
					return
				}
				item, err := writer.CreateProvider(r.Context(), llm.ProviderInput{ScopeID: body.ScopeID, Name: body.Name, Status: body.Status, Config: body.Config, APIKey: body.APIKey})
				if err != nil {
					writeAIError(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, item)
			})
			router.With(guard(authorization.ProviderManage)).Patch("/providers/{providerID}", func(w http.ResponseWriter, r *http.Request) {
				var body updateProviderRequest
				if !decodeRequest(w, r, &body) {
					return
				}
				item, err := writer.UpdateProvider(r.Context(), chi.URLParam(r, "providerID"), llm.ProviderPatch{ScopeID: body.ScopeID, Name: body.Name, Status: body.Status, Config: body.Config, APIKey: body.APIKey})
				if err != nil {
					writeAIError(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, item)
			})
			router.With(guard(authorization.ProviderManage)).Delete("/providers/{providerID}", func(w http.ResponseWriter, r *http.Request) {
				if err := writer.DeleteProvider(r.Context(), chi.URLParam(r, "providerID")); err != nil {
					writeAIError(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
		}
	}
	if skills != nil {
		router.With(guard(authorization.SkillRead)).Get("/skill-tool-catalog", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"items": toolcatalog.List()})
		})
		router.With(guard(authorization.SkillManage)).Post("/skills/import/preview", h.previewSkillImport)
		router.With(guard(authorization.SkillManage)).Post("/skills/import/extract", h.extractSkillImport)
		router.With(guard(authorization.SkillManage)).Post("/skills/import", h.importSkills)
		router.With(guard(authorization.SkillRead)).Get("/skill-versions/{versionID}", h.getSkillVersion)
		router.With(guard(authorization.SkillRead)).Get("/skill-versions/{versionID}/file", h.readSkillFile)
		router.With(guard(authorization.SkillRead)).Get("/skill-versions/{versionID}/export", h.exportSkill)
		router.With(guard(authorization.SkillRead)).Post("/skill-versions/{versionID}/copy", h.copySkill)
		router.With(guard(authorization.SkillManage)).Delete("/skills/{skillID}", h.deleteSkill)
		router.With(guard(authorization.SkillManage)).Patch("/skills/{skillID}", h.updateSkill)
		router.With(guard(authorization.SkillRead)).Get("/skills", func(w http.ResponseWriter, r *http.Request) {
			page, pageSize, paged, err := optionalCatalogPage(w, r)
			if err != nil {
				return
			}
			var items any
			if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" || len(r.URL.Query()["tag"]) > 0 {
				result, listErr := skills.ListSkillsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), r.URL.Query()["tag"], page, pageSize)
				err = listErr
				if paged {
					items = result
				} else {
					items = map[string]any{"items": result.Items}
				}
			} else {
				result, listErr := skills.ListSkills(r.Context(), r.URL.Query().Get("scope_id"))
				err = listErr
				items = map[string]any{"items": result}
			}
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, items)
		})
	}
	if experts != nil {
		router.With(guard(authorization.ExpertRead)).Get("/experts", func(w http.ResponseWriter, r *http.Request) {
			page, pageSize, paged, err := optionalCatalogPage(w, r)
			if err != nil {
				return
			}
			var items any
			if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" {
				result, listErr := experts.ListExpertsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), page, pageSize)
				err = listErr
				if paged {
					items = result
				} else {
					items = map[string]any{"items": result.Items}
				}
			} else {
				result, listErr := experts.ListExperts(r.Context(), r.URL.Query().Get("scope_id"))
				err = listErr
				items = map[string]any{"items": result}
			}
			if err != nil {
				writeAIError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, items)
		})
		router.With(guard(authorization.ExpertManage)).Post("/experts", h.createExpert)
		router.With(guard(authorization.ExpertManage)).Patch("/experts/{expertID}", h.updateExpert)
		router.With(guard(authorization.ExpertGroupRead)).Get("/expert-groups", h.listExpertGroups)
		router.With(guard(authorization.ExpertGroupManage)).Post("/expert-groups", h.createExpertGroup)
		router.With(guard(authorization.ExpertGroupManage)).Patch("/expert-groups/{groupID}", h.updateExpertGroup)
	}
	if llms != nil {
		router.With(guard(authorization.ProviderUse)).Post("/providers/{providerID}/test", h.testProvider)
		router.With(guard(authorization.ProviderManage)).Post("/providers/test-draft", h.testDraftProvider)
	}
	if skills != nil {
		router.With(guard(authorization.SkillManage)).Post("/skills/{skillID}/versions", h.createVersion)
		router.With(guard(authorization.SkillManage)).Put("/skills/{skillID}/versions/{versionID}", h.updateVersion)
		router.With(guard(authorization.SkillRead)).Get("/skills/{skillID}/versions", h.listVersions)
		router.With(guard(authorization.SkillManage)).Post("/skills/{skillID}/versions/{versionID}/publish", h.publishVersion)
		router.With(guard(authorization.SkillManage)).Post("/skills/{skillID}/versions/{versionID}/disable", h.disableVersion)
		router.With(guard(authorization.SkillManage)).Put("/skill-defaults", h.setSkillDefault)
		router.With(guard(authorization.SkillRead)).Get("/skill-defaults", h.resolveSkillDefault)
	}
	if experts != nil {
		router.With(guard(authorization.ExpertManage)).Post("/experts/{expertID}/versions", h.createExpertVersion)
		router.With(guard(authorization.ExpertRead)).Get("/experts/{expertID}/versions", h.listExpertVersions)
		router.With(guard(authorization.ExpertManage)).Post("/experts/{expertID}/versions/{versionID}/publish", h.publishExpertVersion)
		router.With(guard(authorization.ExpertManage)).Post("/experts/{expertID}/versions/{versionID}/disable", h.disableExpertVersion)
		router.With(guard(authorization.ExpertGroupManage)).Post("/expert-groups/{groupID}/versions", h.createExpertGroupVersion)
		router.With(guard(authorization.ExpertGroupRead)).Get("/expert-groups/{groupID}/versions", h.listExpertGroupVersions)
		router.With(guard(authorization.ExpertGroupManage)).Post("/expert-groups/{groupID}/versions/{versionID}/publish", h.publishExpertGroupVersion)
		router.With(guard(authorization.ExpertGroupManage)).Post("/expert-groups/{groupID}/versions/{versionID}/disable", h.disableExpertGroupVersion)
	}
}

func (h aiHandler) createExpert(w http.ResponseWriter, r *http.Request) {
	var body createExpertRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.CreateExpert(r.Context(), expert.ExpertInput{
		ScopeID: body.ScopeID, ID: body.ID, Name: body.Name,
		Description: body.Description, Tags: body.Tags, Config: body.Config, Status: body.Status,
	})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert.create", "expert", item.ID, item.ScopeID)
	writeJSON(w, http.StatusCreated, item)
}

func (h aiHandler) updateExpert(w http.ResponseWriter, r *http.Request) {
	var body updateExpertRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.UpdateExpert(r.Context(), chi.URLParam(r, "expertID"), expert.ExpertPatch{
		Description: body.Description,
		Tags:        body.Tags,
		Status:      body.Status,
	})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert.update", "expert", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) listExpertGroups(w http.ResponseWriter, r *http.Request) {
	page, pageSize, paged, err := optionalCatalogPage(w, r)
	if err != nil {
		return
	}
	var items any
	if paged || strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		result, listErr := h.experts.ListExpertGroupsPage(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("q"), page, pageSize)
		err = listErr
		if paged {
			items = result
		} else {
			items = map[string]any{"items": result.Items}
		}
	} else {
		result, listErr := h.experts.ListExpertGroups(r.Context(), r.URL.Query().Get("scope_id"))
		err = listErr
		items = map[string]any{"items": result}
	}
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func optionalCatalogPage(w http.ResponseWriter, r *http.Request) (int, int, bool, error) {
	query := r.URL.Query()
	_, hasPage := query["page"]
	_, hasPageSize := query["page_size"]
	if !hasPage && !hasPageSize {
		return 0, 0, false, nil
	}
	if !hasPage || !hasPageSize {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page and page_size must be provided together")
		return 0, 0, true, errors.New("incomplete pagination")
	}
	page, err := parseOptionalPositiveInt(query.Get("page"))
	if err != nil || page == 0 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page must be a positive integer")
		return 0, 0, true, errors.New("invalid page")
	}
	pageSize, err := parseOptionalPositiveInt(query.Get("page_size"))
	if err != nil || pageSize == 0 || pageSize > 200 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "page_size must be between 1 and 200")
		return 0, 0, true, errors.New("invalid page_size")
	}
	return page, pageSize, true, nil
}

func (h aiHandler) createExpertGroup(w http.ResponseWriter, r *http.Request) {
	var body createExpertGroupRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.CreateExpertGroup(r.Context(), expert.ExpertGroupInput{ScopeID: body.ScopeID, ID: body.ID, Name: body.Name, Description: body.Description, Tags: body.Tags, Config: body.Config, Status: body.Status})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert_group.create", "expert_group", item.ID, item.ScopeID)
	writeJSON(w, http.StatusCreated, item)
}

func (h aiHandler) updateExpertGroup(w http.ResponseWriter, r *http.Request) {
	var body updateExpertGroupRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.UpdateExpertGroup(r.Context(), chi.URLParam(r, "groupID"), expert.ExpertGroupPatch{Description: body.Description, Tags: body.Tags, Status: body.Status})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert_group.update", "expert_group", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) createExpertVersion(w http.ResponseWriter, r *http.Request) {
	var body createExpertVersionRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.CreateVersion(r.Context(), currentUser(r).ID, chi.URLParam(r, "expertID"), body.Config)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert.version.create", "expert_version", item.ID, chi.URLParam(r, "expertID"))
	writeJSON(w, http.StatusCreated, item)
}

func (h aiHandler) listExpertVersions(w http.ResponseWriter, r *http.Request) {
	items, err := h.experts.ListVersions(r.Context(), chi.URLParam(r, "expertID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h aiHandler) createExpertGroupVersion(w http.ResponseWriter, r *http.Request) {
	var body createExpertGroupVersionRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.experts.CreateExpertGroupVersion(r.Context(), currentUser(r).ID, chi.URLParam(r, "groupID"), body.Config, body.Members)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert_group.version.create", "expert_group_version", item.ID, item.GroupID)
	writeJSON(w, http.StatusCreated, item)
}

func (h aiHandler) listExpertGroupVersions(w http.ResponseWriter, r *http.Request) {
	items, err := h.experts.ListExpertGroupVersions(r.Context(), chi.URLParam(r, "groupID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h aiHandler) publishExpertGroupVersion(w http.ResponseWriter, r *http.Request) {
	item, err := h.experts.PublishExpertGroupVersion(r.Context(), chi.URLParam(r, "groupID"), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert_group.version.publish", "expert_group_version", item.ID, item.GroupID)
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) disableExpertGroupVersion(w http.ResponseWriter, r *http.Request) {
	item, err := h.experts.DisableExpertGroupVersion(r.Context(), chi.URLParam(r, "groupID"), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert_group.version.disable", "expert_group_version", item.ID, item.GroupID)
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) publishExpertVersion(w http.ResponseWriter, r *http.Request) {
	item, err := h.experts.PublishVersion(r.Context(), chi.URLParam(r, "expertID"), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert.version.publish", "expert_version", item.ID, chi.URLParam(r, "expertID"))
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) disableExpertVersion(w http.ResponseWriter, r *http.Request) {
	item, err := h.experts.DisableVersion(r.Context(), chi.URLParam(r, "expertID"), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "expert.version.disable", "expert_version", item.ID, chi.URLParam(r, "expertID"))
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) testProvider(w http.ResponseWriter, r *http.Request) {
	var body testProviderRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	started := time.Now()
	item, err := h.llms.TestConnection(r.Context(), body.ScopeID, chi.URLParam(r, "providerID"), body.ModelName, body.Stream)
	if err != nil {
		if recorder, ok := h.llms.(providerConnectionTestRecorder); ok {
			_ = recorder.RecordConnectionTest(r.Context(), chi.URLParam(r, "providerID"), "failed", safeAIConnectionError(err), time.Since(started).Milliseconds(), time.Now())
		}
		h.recordConnectionCheck(r, chi.URLParam(r, "providerID"), "failed", safeAIConnectionError(err), time.Since(started).Milliseconds(), nil)
		writeAIError(w, r, err)
		return
	}
	h.recordConnectionCheck(r, item.ProviderID, item.Status, item.Message, item.LatencyMS, nil)
	if recorder, ok := h.llms.(providerConnectionTestRecorder); ok {
		_ = recorder.RecordConnectionTest(r.Context(), item.ProviderID, item.Status, item.Message, item.LatencyMS, time.Now())
	}
	h.record(r, "provider.connection.test", "provider", item.ProviderID, body.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h aiHandler) recordConnectionCheck(r *http.Request, resourceID, status, message string, latencyMS int64, capabilities []connector.Capability) {
	if h.checks == nil || strings.TrimSpace(resourceID) == "" {
		return
	}
	actorID := currentUser(r).ID
	_, _ = h.checks.RecordCheck(r.Context(), connector.Check{
		ResourceID:   resourceID,
		Status:       status,
		Message:      message,
		LatencyMS:    latencyMS,
		Capabilities: capabilities,
		CheckedBy:    &actorID,
		CheckedAt:    time.Now(),
	})
}

func (h aiHandler) testDraftProvider(w http.ResponseWriter, r *http.Request) {
	var body testDraftProviderRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.llms.TestDraftConnection(r.Context(), llm.DraftConnection{
		ScopeID: body.ScopeID, ProviderType: body.ProviderType, Protocol: body.Protocol, BaseURL: body.BaseURL,
		ModelName: body.ModelName, APIKey: body.APIKey, TimeoutSeconds: body.TimeoutSeconds, ContextWindow: body.ContextWindow,
		Temperature:  body.Temperature,
		Capabilities: body.Capabilities,
	}, body.Stream)
	if err != nil {
		writeAIConnectionError(w, r, err)
		return
	}
	h.record(r, "llm.draft.connection.test", "scope", body.ScopeID, body.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

// writeAIConnectionError keeps the draft connection check useful to an
// operator while keeping the broader AI execution endpoints intentionally
// generic. Upstream providers commonly return the actionable reason in the
// error value (for example, an invalid model or a 401 response).
func writeAIConnectionError(w http.ResponseWriter, r *http.Request, err error) {
	var llmValidation *llm.ValidationError
	switch {
	case errors.As(err, &llmValidation):
		writeError(w, r, http.StatusBadRequest, "invalid_request", llmValidation.Message)
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, r, http.StatusGatewayTimeout, "timeout", "模型连接测试超时，请检查地址和网络")
	default:
		message := safeAIConnectionError(err)
		if message == "" {
			message = "模型连接测试失败，请检查地址、凭证和模型名称"
		}
		writeError(w, r, http.StatusBadGateway, "ai_connection_error", message)
	}
}

func safeAIConnectionError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if message == "" {
		return ""
	}
	// Do not echo credentials if an SDK or provider accidentally includes them
	// in an error string. The adapter already limits upstream response bodies.
	message = aiSensitiveValuePattern.ReplaceAllString(message, "$1=<redacted>")
	if len([]rune(message)) > 600 {
		message = string([]rune(message)[:600]) + "..."
	}
	return message
}

var aiSensitiveValuePattern = regexp.MustCompile(`(?i)(authorization|api[- ]?key|token|secret|password|bearer)(\s*(?:[:=]|\s)\s*)[^\s,;\)\]}]+`)

func (h aiHandler) createVersion(w http.ResponseWriter, r *http.Request) {
	var body createSkillVersionRequest
	if !decodeRequestLimit(w, r, &body, skill.MaxExpandedBytes*4/3+(1<<20)) {
		return
	}
	item, err := h.skills.CreateVersion(r.Context(), currentUser(r).ID, skill.CreateVersionInput{SkillID: chi.URLParam(r, "skillID"), SourceVersionID: body.SourceVersionID, ReleaseNote: body.ReleaseNote, Files: body.Files})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.version.create", "skill_version", item.ID, "")
	writeJSON(w, http.StatusCreated, item)
}
func (h aiHandler) updateSkill(w http.ResponseWriter, r *http.Request) {
	var body updateSkillRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.skills.Update(r.Context(), chi.URLParam(r, "skillID"), skill.SkillPatch{Status: body.Status})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.update", "skill", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) updateVersion(w http.ResponseWriter, r *http.Request) {
	var body createSkillVersionRequest
	if !decodeRequestLimit(w, r, &body, skill.MaxExpandedBytes*4/3+(1<<20)) {
		return
	}
	item, err := h.skills.UpdateVersion(r.Context(), currentUser(r).ID, skill.CreateVersionInput{SkillID: chi.URLParam(r, "skillID"), VersionID: chi.URLParam(r, "versionID"), SourceVersionID: body.SourceVersionID, ReleaseNote: body.ReleaseNote, Files: body.Files})
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.version.update", "skill_version", item.ID, "")
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) listVersions(w http.ResponseWriter, r *http.Request) {
	items, err := h.skills.ListVersions(r.Context(), chi.URLParam(r, "skillID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}
func (h aiHandler) publishVersion(w http.ResponseWriter, r *http.Request) {
	var body publishSkillVersionRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.skills.Publish(r.Context(), currentUser(r).ID, chi.URLParam(r, "skillID"), chi.URLParam(r, "versionID"), body.ReleaseNote)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.version.publish", "skill_version", item.ID, "")
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) disableVersion(w http.ResponseWriter, r *http.Request) {
	item, err := h.skills.Disable(r.Context(), chi.URLParam(r, "skillID"), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.version.disable", "skill_version", item.ID, "")
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) setSkillDefault(w http.ResponseWriter, r *http.Request) {
	var body setSkillDefaultRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.skills.SetDefault(r.Context(), currentUser(r).ID, body.ScopeID, body.SkillID, body.SkillVersionID)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.default.set", "scope", body.ScopeID, body.ScopeID)
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) resolveSkillDefault(w http.ResponseWriter, r *http.Request) {
	item, err := h.skills.Resolve(r.Context(), r.URL.Query().Get("scope_id"), r.URL.Query().Get("skill_id"), r.URL.Query().Get("skill_version_id"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}
func (h aiHandler) record(r *http.Request, action, targetType, targetID, scopeID string) {
	if h.auditor == nil {
		return
	}
	_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: action, TargetType: targetType, TargetID: targetID, ScopeID: scopeID, Result: "success", RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r)})
}

func writeAIError(w http.ResponseWriter, r *http.Request, err error) {
	var referenced *capability.ReferencedError
	var expertValidation *expert.ValidationError
	var llmValidation *llm.ValidationError
	var skillValidation *skill.ValidationError
	var resourceValidation *resource.ValidationError
	switch {
	case errors.As(err, &referenced):
		writeError(w, r, http.StatusConflict, "capability_referenced", referenced.Error())
	case errors.As(err, &expertValidation):
		writeError(w, r, http.StatusBadRequest, "invalid_request", expertValidation.Message)
	case errors.As(err, &llmValidation):
		writeError(w, r, http.StatusBadRequest, "invalid_request", llmValidation.Message)
	case errors.As(err, &skillValidation):
		writeError(w, r, http.StatusBadRequest, "invalid_request", skillValidation.Message)
	case errors.As(err, &resourceValidation):
		writeError(w, r, http.StatusBadRequest, "invalid_request", resourceValidation.Message)
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this operation")
	case errors.Is(err, llm.ErrNotFound), errors.Is(err, skill.ErrNotFound), errors.Is(err, resource.ErrNotFound), errors.Is(err, expert.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Requested AI configuration was not found")
	case errors.Is(err, llm.ErrConflict), errors.Is(err, skill.ErrConflict):
		writeError(w, r, http.StatusConflict, "conflict", "AI configuration conflicts with existing data")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, r, http.StatusGatewayTimeout, "timeout", "AI execution timed out")
	default:
		message := safeAIConnectionError(err)
		if message == "" {
			message = "AI runtime request failed"
		}
		writeError(w, r, http.StatusBadGateway, "ai_runtime_error", message)
	}
}
