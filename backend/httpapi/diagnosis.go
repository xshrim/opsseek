package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"opsseek/backend/audit"
	"opsseek/backend/authorization"
	"opsseek/backend/diagnosis"
	"opsseek/backend/llm"
	"opsseek/backend/pagination"
)

type diagnosisService interface {
	EvidenceDetail(context.Context, string, string) (diagnosis.Evidence, error)
	Start(context.Context, diagnosis.StartInput) (diagnosis.Session, error)
	Get(context.Context, string, int) (diagnosis.Snapshot, error)
	List(context.Context, string, int, *pagination.Position) ([]diagnosis.Session, error)
	AddTarget(context.Context, string, string) (diagnosis.Target, error)
	AskMessage(context.Context, string, diagnosis.AppendMessageInput) (diagnosis.Message, error)
	EventsAfter(context.Context, string, int64, int) ([]diagnosis.Event, error)
}

type diagnosisForker interface {
	Fork(context.Context, string, string) (diagnosis.Session, error)
}

type diagnosisEventNotifier interface {
	SubscribeEvents(context.Context, string) (<-chan struct{}, func())
}

type diagnosisRunEventReader interface {
	EventsAfterRun(context.Context, string, string, int, int64, int) ([]diagnosis.Event, error)
}

type diagnosisEvidenceHistory interface {
	EvidenceHistory(context.Context, string, int, *pagination.Position) (pagination.Result[diagnosis.Evidence], error)
}

type diagnosisQueuedMessageEditor interface {
	UpdateQueuedMessage(context.Context, string, string, diagnosis.AppendMessageInput) (diagnosis.Message, error)
}

type diagnosisQueuedMessageDeleter interface {
	DeleteQueuedMessage(context.Context, string, string) error
}

type diagnosisQueuedMessageGuider interface {
	GuideQueuedMessage(context.Context, string, string) error
}

type diagnosisQueuedMessageReorderer interface {
	ReorderQueuedMessages(context.Context, string, []string) error
}

type diagnosisTargetRemover interface {
	RemoveTarget(context.Context, string, string) error
}

type diagnosisTargetReplacer interface {
	ReplaceTargets(context.Context, string, []string, []string) ([]diagnosis.Target, error)
}

type diagnosisCanceller interface {
	Cancel(context.Context, string) error
}

type diagnosisDeleter interface {
	Delete(context.Context, string) error
}

type diagnosisShareUpdater interface {
	SetScopeShared(context.Context, string, bool) (diagnosis.Session, error)
}

type diagnosisCollaborationUpdater interface {
	SetCollaboration(context.Context, string, int) (diagnosis.Session, error)
}

type diagnosisHandler struct {
	service       diagnosisService
	auditor       audit.Logger
	authorization authorizationService
}

type startDiagnosisRequest struct {
	Collaboration     int                    `json:"collaboration,omitempty"`
	ScopeID           string                 `json:"scope_id"`
	ApplicationIDs    []string               `json:"application_ids,omitempty"`
	Title             string                 `json:"title"`
	Question          string                 `json:"question"`
	TargetResourceIDs []string               `json:"target_resource_ids"`
	ProviderID        string                 `json:"provider_id,omitempty"`
	ModelName         string                 `json:"model_name,omitempty"`
	SkillID           string                 `json:"skill_id,omitempty"`
	ExpertID          string                 `json:"expert_id,omitempty"`
	ExpertGroupID     string                 `json:"expert_group_id,omitempty"`
	Links             []string               `json:"links,omitempty"`
	Attachments       []diagnosis.Attachment `json:"attachments,omitempty"`
	ScopeShared       bool                   `json:"scope_shared"`
}

type updateDiagnosisSharingRequest struct {
	ScopeShared bool `json:"scope_shared"`
}

type addDiagnosisTargetRequest struct {
	ResourceID string `json:"resource_id"`
}

type replaceDiagnosisTargetsRequest struct {
	ResourceIDs    []string `json:"resource_ids"`
	ApplicationIDs []string `json:"application_ids"`
}
type askDiagnosisRequest struct {
	ReplaceMessageID string                 `json:"replace_message_id"`
	Guide            bool                   `json:"guide"`
	Content          string                 `json:"content"`
	SkillID          string                 `json:"skill_id,omitempty"`
	ExpertID         string                 `json:"expert_id,omitempty"`
	ExpertGroupID    string                 `json:"expert_group_id,omitempty"`
	Links            []string               `json:"links,omitempty"`
	Attachments      []diagnosis.Attachment `json:"attachments,omitempty"`
}

type reorderDiagnosisQueuedMessagesRequest struct {
	MessageIDs []string `json:"message_ids"`
}

func registerDiagnosisRoutes(router chi.Router, service diagnosisService, auditor audit.Logger, requirePermission func(authorization.Permission) func(http.Handler) http.Handler, authorizationServices ...authorizationService) {
	if service == nil {
		return
	}
	var access authorizationService
	if len(authorizationServices) > 0 {
		access = authorizationServices[0]
	}
	h := diagnosisHandler{service: service, auditor: auditor, authorization: access}
	guard := func(permission authorization.Permission) func(http.Handler) http.Handler {
		if requirePermission == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return requirePermission(permission)
	}
	router.With(guard(authorization.DiagnosisStart)).Get("/diagnosis-options", h.options)
	router.With(guard(authorization.DiagnosisStart)).Post("/diagnosis-sessions", h.start)
	router.With(guard(authorization.DiagnosisRead)).Get("/diagnosis-sessions", h.list)
	router.Route("/diagnosis-sessions/{sessionID}", func(router chi.Router) {
		router.With(guard(authorization.DiagnosisRead)).Get("/", h.get)
		router.With(guard(authorization.DiagnosisRead)).Get("/evidence", h.evidenceHistory)
		router.With(guard(authorization.DiagnosisRead)).Get("/evidence/{evidenceID}", h.evidenceDetail)
		router.With(guard(authorization.DiagnosisStart)).Post("/targets", h.addTarget)
		router.With(guard(authorization.DiagnosisStart)).Put("/targets", h.replaceTargets)
		router.With(guard(authorization.DiagnosisStart)).Delete("/targets/{resourceID}", h.removeTarget)
		router.With(guard(authorization.DiagnosisStart)).Patch("/model", h.setModel)
		router.With(guard(authorization.DiagnosisStart)).Post("/messages", h.ask)
		router.With(guard(authorization.DiagnosisStart)).Post("/messages/{messageID}/fork", h.fork)
		router.With(guard(authorization.DiagnosisStart)).Patch("/messages/{messageID}", h.updateQueuedMessage)
		router.With(guard(authorization.DiagnosisStart)).Delete("/messages/{messageID}", h.deleteQueuedMessage)
		router.With(guard(authorization.DiagnosisStart)).Post("/messages/{messageID}/guide", h.guideQueuedMessage)
		router.With(guard(authorization.DiagnosisStart)).Put("/messages/order", h.reorderQueuedMessages)
		router.With(guard(authorization.DiagnosisStart)).Post("/cancel", h.cancel)
		router.With(guard(authorization.DiagnosisStart)).Delete("/", h.delete)
		router.With(guard(authorization.DiagnosisStart)).Patch("/sharing", h.setSharing)
		router.With(guard(authorization.DiagnosisRead)).Get("/events", h.events)
		router.With(guard(authorization.DiagnosisStart)).Patch("/collaboration", h.setCollaboration)
	})
}

func (h diagnosisHandler) setCollaboration(w http.ResponseWriter, r *http.Request) {
	updater, ok := h.service.(diagnosisCollaborationUpdater)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "collaboration_unavailable", "Diagnosis collaboration is unavailable")
		return
	}
	var body struct {
		Collaboration int `json:"collaboration"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := updater.SetCollaboration(r.Context(), chi.URLParam(r, "sessionID"), body.Collaboration)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.collaboration.update", "diagnosis_session", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h diagnosisHandler) setSharing(w http.ResponseWriter, r *http.Request) {
	updater, ok := h.service.(diagnosisShareUpdater)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "sharing_unavailable", "Diagnosis sharing is unavailable")
		return
	}
	var body updateDiagnosisSharingRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := updater.SetScopeShared(r.Context(), chi.URLParam(r, "sessionID"), body.ScopeShared)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.sharing.update", "diagnosis_session", item.ID, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}

func (h diagnosisHandler) cancel(w http.ResponseWriter, r *http.Request) {
	canceller, ok := h.service.(diagnosisCanceller)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "cancel_unavailable", "Diagnosis cancellation is unavailable")
		return
	}
	if err := canceller.Cancel(r.Context(), chi.URLParam(r, "sessionID")); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) delete(w http.ResponseWriter, r *http.Request) {
	deleter, ok := h.service.(diagnosisDeleter)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "delete_unavailable", "Diagnosis deletion is unavailable")
		return
	}
	if err := deleter.Delete(r.Context(), chi.URLParam(r, "sessionID")); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) options(w http.ResponseWriter, r *http.Request) {
	scope := strings.TrimSpace(r.URL.Query().Get("scope_id"))
	if scope == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "scope_id is required")
		return
	}
	reader, ok := h.service.(interface {
		DiagnosisOptions(context.Context, string) (diagnosis.CapabilityOptions, error)
	})
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "unavailable", "Diagnosis options unavailable")
		return
	}
	ctx := r.Context()
	if h.authorization != nil {
		user := currentUser(r)
		for _, p := range []authorization.Permission{authorization.SkillExecute, authorization.ExpertUse, authorization.ExpertGroupUse} {
			filter, err := h.authorization.ScopeFilter(ctx, authorization.Subject{UserID: user.ID}, p)
			if err != nil {
				writeInternalError(w, r, "diagnosis options", err)
				return
			}
			filter.Permission = p
			ctx = authorization.WithCapabilityFilter(ctx, filter)
		}
	}
	result, err := reader.DiagnosisOptions(ctx, scope)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h diagnosisHandler) start(w http.ResponseWriter, r *http.Request) {
	var body startDiagnosisRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if (body.SkillID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.SkillExecute)) ||
		(body.ExpertID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertUse)) ||
		(body.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, body.ScopeID, authorization.ExpertGroupUse)) {
		return
	}
	item, err := h.service.Start(r.Context(), diagnosis.StartInput{Collaboration: body.Collaboration, ScopeID: body.ScopeID, ApplicationIDs: body.ApplicationIDs, ActorUserID: currentUser(r).ID, Title: body.Title, Question: body.Question, TargetResourceIDs: body.TargetResourceIDs, ProviderID: body.ProviderID, ModelName: body.ModelName, SkillID: body.SkillID, ExpertID: body.ExpertID, ExpertGroupID: body.ExpertGroupID, Links: body.Links, Attachments: body.Attachments, ScopeShared: body.ScopeShared})
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.start", "diagnosis_session", item.ID, item.ScopeID)
	w.Header().Set("Location", r.URL.Path+"/"+item.ID)
	writeJSON(w, http.StatusCreated, item)
}

func (h diagnosisHandler) list(w http.ResponseWriter, r *http.Request) {
	limit, before, ok := historyRequest(w, r)
	if !ok {
		return
	}
	items, err := h.service.List(r.Context(), r.URL.Query().Get("scope_id"), limit+1, before)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	writeHistory(w, r, items, limit, func(item diagnosis.Session) pagination.Position {
		return pagination.Position{CreatedAt: item.CreatedAt, ID: item.ID}
	})
}

func (h diagnosisHandler) get(w http.ResponseWriter, r *http.Request) {
	var before int
	if value := r.URL.Query().Get("before_sequence"); value != "" {
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n < 1 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid before_sequence")
			return
		}
		before = int(n)
	}
	item, err := h.service.Get(r.Context(), chi.URLParam(r, "sessionID"), before)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h diagnosisHandler) addTarget(w http.ResponseWriter, r *http.Request) {
	var body addDiagnosisTargetRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	item, err := h.service.AddTarget(r.Context(), chi.URLParam(r, "sessionID"), body.ResourceID)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.target.add", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	writeJSON(w, http.StatusCreated, item)
}

func (h diagnosisHandler) removeTarget(w http.ResponseWriter, r *http.Request) {
	remover, ok := h.service.(diagnosisTargetRemover)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "target_remove_unavailable", "Diagnosis target removal is unavailable")
		return
	}
	if err := remover.RemoveTarget(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "resourceID")); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.target.remove", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) replaceTargets(w http.ResponseWriter, r *http.Request) {
	replacer, ok := h.service.(diagnosisTargetReplacer)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "target_replace_unavailable", "Diagnosis target replacement is unavailable")
		return
	}
	var body replaceDiagnosisTargetsRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	items, err := replacer.ReplaceTargets(r.Context(), chi.URLParam(r, "sessionID"), body.ResourceIDs, body.ApplicationIDs)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.targets.replace", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	writeJSON(w, http.StatusOK, items)
}

func (h diagnosisHandler) messageInput(w http.ResponseWriter, r *http.Request, body askDiagnosisRequest) (diagnosis.AppendMessageInput, bool) {
	if body.SkillID != "" || body.ExpertID != "" || body.ExpertGroupID != "" {
		snapshot, err := h.service.Get(r.Context(), chi.URLParam(r, "sessionID"), 0)
		if err != nil {
			writeDiagnosisError(w, r, err)
			return diagnosis.AppendMessageInput{}, false
		}
		if (body.SkillID != "" && !requireScopedUse(w, r, h.authorization, snapshot.Session.ScopeID, authorization.SkillExecute)) ||
			(body.ExpertID != "" && !requireScopedUse(w, r, h.authorization, snapshot.Session.ScopeID, authorization.ExpertUse)) ||
			(body.ExpertGroupID != "" && !requireScopedUse(w, r, h.authorization, snapshot.Session.ScopeID, authorization.ExpertGroupUse)) {
			return diagnosis.AppendMessageInput{}, false
		}
	}
	input := diagnosis.AppendMessageInput{Guide: body.Guide, ReplaceMessageID: body.ReplaceMessageID, Content: body.Content, SkillID: body.SkillID, ExpertID: body.ExpertID, ExpertGroupID: body.ExpertGroupID, Links: body.Links, Attachments: body.Attachments}
	return input, true
}

func (h diagnosisHandler) ask(w http.ResponseWriter, r *http.Request) {
	var body askDiagnosisRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	input, ok := h.messageInput(w, r, body)
	if !ok {
		return
	}
	item, err := h.service.AskMessage(r.Context(), chi.URLParam(r, "sessionID"), input)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.message.create", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	writeJSON(w, http.StatusCreated, item)
}

func (h diagnosisHandler) updateQueuedMessage(w http.ResponseWriter, r *http.Request) {
	editor, ok := h.service.(diagnosisQueuedMessageEditor)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "queued_message_edit_unavailable", "Queued diagnosis message editing is unavailable")
		return
	}
	var body askDiagnosisRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if body.ReplaceMessageID != "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Queue edits cannot replace historical messages")
		return
	}
	input, ok := h.messageInput(w, r, body)
	if !ok {
		return
	}
	item, err := editor.UpdateQueuedMessage(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "messageID"), input)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.message.update", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	writeJSON(w, http.StatusOK, item)
}

func (h diagnosisHandler) deleteQueuedMessage(w http.ResponseWriter, r *http.Request) {
	deleter, ok := h.service.(diagnosisQueuedMessageDeleter)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "queued_message_delete_unavailable", "Queued diagnosis message deletion is unavailable")
		return
	}
	if err := deleter.DeleteQueuedMessage(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "messageID")); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.message.delete", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) guideQueuedMessage(w http.ResponseWriter, r *http.Request) {
	guider, ok := h.service.(diagnosisQueuedMessageGuider)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "queued_message_guide_unavailable", "Queued diagnosis message guidance is unavailable")
		return
	}
	if err := guider.GuideQueuedMessage(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "messageID")); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.message.guide", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) fork(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(diagnosisForker)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "diagnosis_fork_unavailable", "Diagnosis fork unavailable")
		return
	}
	branch, err := service.Fork(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "messageID"))
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.fork", "diagnosis_session", branch.ID, branch.ScopeID)
	writeJSON(w, http.StatusCreated, branch)
}

func (h diagnosisHandler) reorderQueuedMessages(w http.ResponseWriter, r *http.Request) {
	reorderer, ok := h.service.(diagnosisQueuedMessageReorderer)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "queued_message_reorder_unavailable", "Queued diagnosis message reordering is unavailable")
		return
	}
	var body reorderDiagnosisQueuedMessagesRequest
	if !decodeRequest(w, r, &body) {
		return
	}
	if err := reorderer.ReorderQueuedMessages(r.Context(), chi.URLParam(r, "sessionID"), body.MessageIDs); err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.message.reorder", "diagnosis_session", chi.URLParam(r, "sessionID"), "")
	w.WriteHeader(http.StatusNoContent)
}

func (h diagnosisHandler) events(w http.ResponseWriter, r *http.Request) {
	after, err := eventCursor(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	const batchSize = 200
	sessionID := chi.URLParam(r, "sessionID")
	runID := strings.TrimSpace(r.URL.Query().Get("run_id"))
	attemptValue := strings.TrimSpace(r.URL.Query().Get("attempt"))
	attempt := 0
	if runID != "" || attemptValue != "" {
		parsed, parseErr := strconv.Atoi(attemptValue)
		if runID == "" || parseErr != nil || parsed < 1 || parsed > 100 {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "run_id and a valid attempt are required together")
			return
		}
		attempt = parsed
	}
	readEvents := func(ctx context.Context, cursor int64) ([]diagnosis.Event, error) {
		if runID != "" {
			if reader, ok := h.service.(diagnosisRunEventReader); ok {
				return reader.EventsAfterRun(ctx, sessionID, runID, attempt, cursor, batchSize)
			}
		}
		return h.service.EventsAfter(ctx, sessionID, cursor, batchSize)
	}
	var wake <-chan struct{}
	unsubscribe := func() {}
	if notifier, ok := h.service.(diagnosisEventNotifier); ok {
		wake, unsubscribe = notifier.SubscribeEvents(r.Context(), sessionID)
	}
	defer unsubscribe()
	// An authorization-aware service call validates the session before the
	// stream headers are committed, allowing normal JSON errors on rejection.
	events, err := readEvents(r.Context(), after)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	const activeInterval = 300 * time.Millisecond
	interval := activeInterval
	for {
		for _, event := range events {
			if err := writeSSEEvent(w, controller, event); err != nil {
				return
			}
			after = event.ID
			if terminalDiagnosisEvent(event) {
				return
			}
		}
		if len(events) < batchSize {
			select {
			case <-r.Context().Done():
				return
			case <-wake:
				interval = activeInterval
			case <-time.After(interval):
				if len(events) == 0 {
					interval = min(interval*2, 2*time.Second)
				} else {
					interval = activeInterval
				}
			}
		}
		events, err = readEvents(r.Context(), after)
		if err != nil {
			return
		}
	}
}

func terminalDiagnosisEvent(event diagnosis.Event) bool {
	switch event.Type {
	case "report.ready":
		var data struct {
			Pending bool `json:"chain_pending"`
		}
		return json.Unmarshal(event.Payload, &data) != nil || !data.Pending
	case "causal_chain.ready", "causal_chain.failed", "diagnosis.succeeded", "diagnosis.failed", "diagnosis.cancelled":
		return true
	default:
		return false
	}
}

func writeSSEEvent(w http.ResponseWriter, controller *http.ResponseController, event diagnosis.Event) error {
	if err := controller.SetWriteDeadline(time.Now().Add(20 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.ID, event.Type, event.Payload); err != nil {
		return err
	}
	return controller.Flush()
}

func eventCursor(r *http.Request) (int64, error) {
	value := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if value == "" {
		value = strings.TrimSpace(r.URL.Query().Get("after"))
	}
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, errors.New("Last-Event-ID must be a non-negative integer")
	}
	return parsed, nil
}

func writeDiagnosisError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, diagnosis.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Diagnosis session not found")
	case errors.Is(err, diagnosis.ErrConflict):
		writeError(w, r, http.StatusConflict, "conflict", "Diagnosis session is not available for this operation")
	case errors.Is(err, authorization.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "You do not have permission for this diagnosis")
	default:
		var modelError *llm.ValidationError
		if diagnosis.IsInvalid(err) || errors.As(err, &modelError) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		writeInternalError(w, r, "diagnosis operation", err)
	}
}

func (h diagnosisHandler) record(r *http.Request, action, targetType, targetID, scopeID string) {
	if h.auditor == nil {
		return
	}
	_ = h.auditor.Record(r.Context(), audit.Event{ActorUserID: currentUser(r).ID, Action: action, TargetType: targetType, TargetID: targetID, ScopeID: scopeID, RequestID: middleware.GetReqID(r.Context()), ClientIP: requestClientIP(r), Details: map[string]any{}})
}

func (h diagnosisHandler) evidenceDetail(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.EvidenceDetail(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "evidenceID"))
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h diagnosisHandler) evidenceHistory(w http.ResponseWriter, r *http.Request) {
	service, ok := h.service.(diagnosisEvidenceHistory)
	if !ok {
		writeError(w, r, http.StatusNotImplemented, "evidence_history_unavailable", "Diagnosis evidence history is unavailable")
		return
	}
	request, ok := parseCursorRequest(w, r)
	if !ok {
		return
	}
	var before *pagination.Position
	if request.Cursor != "" {
		position, err := pagination.DecodeCursor[pagination.Position](request.Cursor)
		if err != nil || position.CreatedAt.IsZero() || strings.TrimSpace(position.ID) == "" {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "cursor is invalid")
			return
		}
		before = &position
	}
	result, err := service.EvidenceHistory(r.Context(), chi.URLParam(r, "sessionID"), request.Limit, before)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h diagnosisHandler) setModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider_id"`
		Name     string `json:"model_name"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	service, ok := h.service.(interface {
		SetModel(context.Context, string, string, string) (diagnosis.Session, error)
	})
	if !ok {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	id := chi.URLParam(r, "sessionID")
	item, err := service.SetModel(r.Context(), id, body.Provider, body.Name)
	if err != nil {
		writeDiagnosisError(w, r, err)
		return
	}
	h.record(r, "diagnosis.model.update", "diagnosis_session", id, item.ScopeID)
	writeJSON(w, http.StatusOK, item)
}
