package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type ResourceReader interface {
	Get(context.Context, string) (resource.Resource, error)
	GetMetadataMany(context.Context, []string) ([]resource.Resource, error)
}

type ApplicationReader interface {
	Get(context.Context, string) (application.Application, error)
	ContextResourceIDs(context.Context, string, string) ([]string, error)
	DiagnosticContext(context.Context, string, string) (application.DiagnosticContext, error)
}

type executionResolver interface {
	engine.ExpertResolver
	engine.ExpertGroupResolver
}

type Service struct {
	plans                engine.PlanResolver
	experts              executionResolver
	modelAvailable       func(context.Context, string, string, string) error
	defaultCollaboration int
	store                Store
	resources            ResourceReader
	applications         ApplicationReader
	subMu                sync.Mutex
	subscribers          map[string]map[chan struct{}]struct{}
}

func NewService(store Store, resources ResourceReader, applications ApplicationReader) *Service {
	return &Service{store: store, resources: resources, applications: applications, subscribers: make(map[string]map[chan struct{}]struct{})}
}

func (s *Service) WithCapabilities(plans engine.PlanResolver, experts executionResolver) *Service {
	s.plans, s.experts = plans, experts
	return s
}

// Check visibility before enqueueing. Execution resolves the latest published version again.
func (s *Service) validateSelection(ctx context.Context, scope, skill, expert, group string) error {
	if expert != "" && group != "" {
		return invalid("expert_id and expert_group_id are mutually exclusive")
	}
	if skill != "" {
		if s.plans == nil {
			return invalid("skill resolver is unavailable")
		}
		plan, err := s.plans.ResolvePlan(ctx, scope, skill, "")
		if errors.Is(err, authorization.ErrForbidden) {
			return err
		}
		if err != nil || plan.SourceSkillID != skill || plan.SourceVersionID == "" {
			return invalid("skill version is unavailable")
		}
	}
	if expert == "" && group == "" {
		return nil
	}
	if s.experts == nil {
		return invalid("expert resolver is unavailable")
	}
	if expert != "" {
		profile, err := s.experts.Resolve(ctx, scope, expert)
		if errors.Is(err, authorization.ErrForbidden) {
			return err
		}
		if err != nil || profile.ExpertVersionID == "" {
			return invalid("expert version is unavailable")
		}
	} else {
		profile, err := s.experts.ResolveGroup(ctx, scope, group)
		if errors.Is(err, authorization.ErrForbidden) {
			return err
		}
		if err != nil || profile.ExpertGroupVersionID == "" {
			return invalid("expert group version is unavailable")
		}
	}
	return nil
}

func (s *Service) WithModelValidation(validate func(context.Context, string, string, string) error) *Service {
	s.modelAvailable = validate
	return s
}

func (s *Service) WithDefaultCollaboration(value int) *Service {
	s.defaultCollaboration = collaborationOrDefault(value)
	return s
}

func collaborationOrDefault(value int) int {
	if value < 1 || value > 5 {
		return 2
	}
	return value
}

// validateSessionModel protects execution paths from sessions whose model was
// removed or disabled after the session was created.
func (s *Service) validateSessionModel(ctx context.Context, session Session) error {
	if s.modelAvailable == nil {
		return nil
	}
	provider := strings.TrimSpace(session.ProviderID)
	model := strings.TrimSpace(session.ModelName)
	if provider == "" || model == "" {
		return invalid("provider_id and model_name are required")
	}
	return s.modelAvailable(ctx, session.ScopeID, provider, model)
}

func (s *Service) SetCollaboration(ctx context.Context, sessionID string, value int) (Session, error) {
	if value < 1 || value > 5 {
		return Session{}, invalid("collaboration must be between 1 and 5")
	}
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return Session{}, err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return Session{}, err
	}
	return s.store.SetCollaboration(ctx, session.ID, value)
}

func (s *Service) Start(ctx context.Context, input StartInput) (Session, error) {
	if input.Collaboration == 0 {
		input.Collaboration = collaborationOrDefault(s.defaultCollaboration)
	} else if input.Collaboration < 1 || input.Collaboration > 5 {
		return Session{}, invalid("collaboration must be between 1 and 5")
	}
	input.ScopeID = strings.TrimSpace(input.ScopeID)
	input.ActorUserID = strings.TrimSpace(input.ActorUserID)
	input.Title = strings.TrimSpace(input.Title)
	input.Question = strings.TrimSpace(input.Question)
	input.ApplicationIDs = distinctIDs(input.ApplicationIDs)
	input.ProviderID = strings.TrimSpace(input.ProviderID)
	input.ModelName = strings.TrimSpace(input.ModelName)
	if s.modelAvailable != nil {
		if input.ProviderID == "" || input.ModelName == "" {
			return Session{}, invalid("provider_id and model_name are required")
		}
		if err := s.modelAvailable(ctx, input.ScopeID, input.ProviderID, input.ModelName); err != nil {
			return Session{}, err
		}
	}
	input.SkillID = strings.TrimSpace(input.SkillID)
	input.ExpertID = strings.TrimSpace(input.ExpertID)
	input.ExpertGroupID = strings.TrimSpace(input.ExpertGroupID)
	if err := s.validateSelection(ctx, input.ScopeID, input.SkillID, input.ExpertID, input.ExpertGroupID); err != nil {
		return Session{}, err
	}
	input.Links = distinctStrings(input.Links)
	if len(input.Attachments) > 10 || len(input.Links) > 10 {
		return Session{}, invalid("a message may include at most 10 links or attachments")
	}
	if err := validateMessageExtras(input.Attachments, input.Links); err != nil {
		return Session{}, err
	}
	if input.ScopeID == "" || input.ActorUserID == "" || input.Question == "" {
		return Session{}, invalid("scope_id, actor_user_id and question are required")
	}
	if !allowsScope(ctx, input.ScopeID) {
		return Session{}, authorization.ErrForbidden
	}
	if len([]rune(input.Title)) > 200 || len([]rune(input.Question)) > 16000 {
		return Session{}, invalid("diagnosis title or question is too long")
	}
	if err := s.resolveSelection(ctx, &input); err != nil {
		return Session{}, err
	}
	if input.Title == "" {
		input.Title = titleFromQuestion(input.Question)
	}
	return s.store.Start(ctx, input)
}

// An explicit selection (including []) takes precedence over application defaults.
func (s *Service) resolveSelection(ctx context.Context, input *StartInput) error {
	var associatedResourceIDs []string
	input.ApplicationContext = json.RawMessage(`{}`)
	if len(input.ApplicationIDs) > 0 {
		if len(input.ApplicationIDs) > 20 {
			return invalid("a session may include at most 20 applications")
		}
		if s.applications == nil {
			return invalid("application context is unavailable")
		}
		contexts := make([]application.DiagnosticContext, 0, len(input.ApplicationIDs))
		for _, applicationID := range input.ApplicationIDs {
			app, err := s.applications.Get(ctx, applicationID)
			if err != nil {
				return err
			}
			if app.Status == "disabled" {
				return invalid("application is disabled")
			}
			if app.ProjectScopeID != "" && !allowsScope(ctx, app.ProjectScopeID) {
				return authorization.ErrForbidden
			}
			applicationScopeID := input.ScopeID
			if app.ProjectScopeID != "" {
				applicationScopeID = app.ProjectScopeID
			}
			applicationContext, contextErr := s.applications.DiagnosticContext(ctx, applicationID, applicationScopeID)
			if contextErr != nil {
				return contextErr
			}
			contexts = append(contexts, applicationContext)
			if input.TargetResourceIDs != nil {
				continue
			}
			associated, err := s.applications.ContextResourceIDs(ctx, applicationID, applicationScopeID)
			if err != nil {
				return err
			}
			associatedResourceIDs = append(associatedResourceIDs, associated...)
		}
		applicationContextJSON, err := json.Marshal(struct {
			Applications []application.DiagnosticContext `json:"applications"`
		}{Applications: contexts})
		if err != nil {
			return invalid("application context is not serializable")
		}
		// Bound persisted snapshots when an application has unusually many
		// instance or dependency bindings.
		if len(applicationContextJSON) > 1<<20 {
			return invalid("application diagnostic context is too large")
		}
		input.ApplicationContext = applicationContextJSON
	}
	explicit := distinctIDs(input.TargetResourceIDs)
	if len(explicit) > 20 {
		return invalid("a session may include at most 20 context resources")
	}
	visible, err := s.visibleResources(ctx, distinctIDs(append(associatedResourceIDs, explicit...)), true)
	if err != nil {
		return err
	}
	for _, id := range explicit {
		if !visible[id] {
			return authorization.ErrForbidden
		}
	}
	input.TargetResourceIDs = distinctIDs(append(slices.DeleteFunc(associatedResourceIDs, func(id string) bool { return !visible[id] }), explicit...))
	if len(input.TargetResourceIDs) > 20 {
		return invalid("a session may include at most 20 context resources")
	}
	return nil
}

func (s *Service) Get(ctx context.Context, sessionID string, before int) (Snapshot, error) {
	result, err := s.store.Snapshot(ctx, strings.TrimSpace(sessionID), before)
	if err != nil {
		return Snapshot{}, err
	}
	if err = s.checkTargets(ctx, result.Targets, false); err != nil {
		return Snapshot{}, err
	}
	result.Evidence, err = s.filterEvidence(ctx, result.Evidence)
	if err != nil {
		return Snapshot{}, err
	}
	return result, nil
}

func (s *Service) EvidenceHistory(ctx context.Context, sessionID string, limit int, before *pagination.Position) (pagination.Result[Evidence], error) {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return pagination.Result[Evidence]{}, err
	}
	if err = ensureSessionAccess(ctx, session); err != nil {
		return pagination.Result[Evidence]{}, err
	}
	if err = s.validateSessionTargets(ctx, session, false); err != nil {
		return pagination.Result[Evidence]{}, err
	}
	items, more, next, err := s.store.EvidencePage(ctx, session.ID, limit, before)
	if err != nil {
		return pagination.Result[Evidence]{}, err
	}
	items, err = s.filterEvidence(ctx, items)
	if err != nil {
		return pagination.Result[Evidence]{}, err
	}
	var cursor *string
	if more && next != nil {
		value, encodeErr := pagination.EncodeCursor(*next)
		if encodeErr != nil {
			return pagination.Result[Evidence]{}, encodeErr
		}
		cursor = &value
	}
	return pagination.CursorResult(items, more, cursor), nil
}

func (s *Service) List(ctx context.Context, scopeID string, limit int, before *pagination.Position) ([]Session, error) {
	scopeID = strings.TrimSpace(scopeID)
	if !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	return s.store.List(ctx, scopeID, diagnosisActorID(ctx), limit, before)
}

func (s *Service) Delete(ctx context.Context, sessionID string) error {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	return s.store.Delete(ctx, session.ID)
}

func (s *Service) AddTarget(ctx context.Context, sessionID, resourceID string) (Target, error) {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return Target{}, err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return Target{}, err
	}
	if err := s.validateTargets(ctx, []string{strings.TrimSpace(resourceID)}, true); err != nil {
		return Target{}, err
	}
	item, err := s.store.AddTarget(ctx, session.ID, strings.TrimSpace(resourceID))
	if err != nil {
		return Target{}, err
	}
	// The target is persisted independently; event delivery is best-effort.
	_ = s.appendEvent(ctx, session.ID, CreateEventInput{Type: "target.added", Payload: map[string]any{"resource_id": item.ResourceID}})
	return item, nil
}

func (s *Service) RemoveTarget(ctx context.Context, sessionID, resourceID string) error {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	resourceID = strings.TrimSpace(resourceID)
	if err := s.store.RemoveTarget(ctx, session.ID, resourceID); err != nil {
		return err
	}
	_ = s.appendEvent(ctx, session.ID, CreateEventInput{Type: "target.removed", Payload: map[string]any{"resource_id": resourceID}})
	return nil
}

func (s *Service) ReplaceTargets(ctx context.Context, sessionID string, resourceIDs, applicationIDs []string) ([]Target, error) {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return nil, err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return nil, err
	}
	selection := StartInput{ScopeID: session.ScopeID, TargetResourceIDs: distinctIDs(resourceIDs)}
	if applicationIDs != nil {
		selection.ApplicationIDs = distinctIDs(applicationIDs)
	}
	if err := s.resolveSelection(ctx, &selection); err != nil {
		return nil, err
	}
	items, err := s.store.ReplaceTargets(ctx, session.ID, selection.TargetResourceIDs, selection.ApplicationIDs, selection.ApplicationContext)
	if err != nil {
		return nil, err
	}
	_ = s.appendEvent(ctx, session.ID, CreateEventInput{Type: "targets.replaced", Payload: map[string]any{"resource_ids": selection.TargetResourceIDs, "application_ids": selection.ApplicationIDs}})
	return items, nil
}

func (s *Service) prepareUserMessage(ctx context.Context, sessionID string, input *AppendMessageInput) (Session, error) {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return Session{}, err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return Session{}, err
	}
	if err := s.validateSessionModel(ctx, session); err != nil {
		return Session{}, err
	}
	if err := s.validateSessionTargets(ctx, session, true); err != nil {
		return Session{}, err
	}
	input.Content = strings.TrimSpace(input.Content)
	input.SkillID = strings.TrimSpace(input.SkillID)
	input.ExpertID = strings.TrimSpace(input.ExpertID)
	input.ExpertGroupID = strings.TrimSpace(input.ExpertGroupID)
	if err := s.validateSelection(ctx, session.ScopeID, input.SkillID, input.ExpertID, input.ExpertGroupID); err != nil {
		return Session{}, err
	}
	input.Links = distinctStrings(input.Links)
	if len(input.Attachments) > 10 || len(input.Links) > 10 {
		return Session{}, invalid("a message may include at most 10 links or attachments")
	}
	if err := validateMessageExtras(input.Attachments, input.Links); err != nil {
		return Session{}, err
	}
	if input.Content == "" || len([]rune(input.Content)) > 16000 {
		return Session{}, invalid("message must contain 1 to 16000 characters")
	}
	input.Role = "user"
	return session, nil
}

func (s *Service) AskMessage(ctx context.Context, sessionID string, input AppendMessageInput) (Message, error) {
	session, err := s.prepareUserMessage(ctx, sessionID, &input)
	if err != nil {
		return Message{}, err
	}
	item, err := s.store.AppendMessage(ctx, session.ID, input)
	if err != nil {
		return Message{}, err
	}
	s.notifyEventSubscribers(session.ID)
	return item, nil
}

type queuedMessageEditor interface {
	UpdateQueuedMessage(context.Context, string, string, AppendMessageInput) (Message, error)
}

type queuedMessageDeleter interface {
	DeleteQueuedMessage(context.Context, string, string) error
}

type queuedMessageGuider interface {
	GuideQueuedMessage(context.Context, string, string) error
}

type queuedMessageReorderer interface {
	ReorderQueuedMessages(context.Context, string, []string) error
}

func (s *Service) UpdateQueuedMessage(ctx context.Context, sessionID, messageID string, input AppendMessageInput) (Message, error) {
	session, err := s.prepareUserMessage(ctx, sessionID, &input)
	if err != nil {
		return Message{}, err
	}
	editor, ok := s.store.(queuedMessageEditor)
	if !ok {
		return Message{}, errors.New("queued diagnosis message editing is unavailable")
	}
	item, err := editor.UpdateQueuedMessage(ctx, session.ID, strings.TrimSpace(messageID), input)
	if err == nil {
		s.notifyEventSubscribers(session.ID)
	}
	return item, err
}

func (s *Service) DeleteQueuedMessage(ctx context.Context, sessionID, messageID string) error {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err = ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	deleter, ok := s.store.(queuedMessageDeleter)
	if !ok {
		return errors.New("queued diagnosis message deletion is unavailable")
	}
	err = deleter.DeleteQueuedMessage(ctx, session.ID, strings.TrimSpace(messageID))
	if err == nil {
		s.notifyEventSubscribers(session.ID)
	}
	return err
}

func (s *Service) GuideQueuedMessage(ctx context.Context, sessionID, messageID string) error {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err = ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	if err = s.validateSessionModel(ctx, session); err != nil {
		return err
	}
	guider, ok := s.store.(queuedMessageGuider)
	if !ok {
		return errors.New("queued diagnosis message guidance is unavailable")
	}
	err = guider.GuideQueuedMessage(ctx, session.ID, strings.TrimSpace(messageID))
	if err == nil {
		s.notifyEventSubscribers(session.ID)
	}
	return err
}

func (s *Service) ReorderQueuedMessages(ctx context.Context, sessionID string, messageIDs []string) error {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err = ensureSessionOwner(ctx, session); err != nil {
		return err
	}
	ordered := make([]string, 0, len(messageIDs))
	seen := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return invalid("queued message ids must not be empty")
		}
		if _, exists := seen[id]; exists {
			return invalid("queued message ids must be unique")
		}
		seen[id] = struct{}{}
		ordered = append(ordered, id)
	}
	if len(ordered) < 2 {
		return invalid("at least two queued messages are required to reorder")
	}
	reorderer, ok := s.store.(queuedMessageReorderer)
	if !ok {
		return errors.New("queued diagnosis message reordering is unavailable")
	}
	err = reorderer.ReorderQueuedMessages(ctx, session.ID, ordered)
	if err == nil {
		s.notifyEventSubscribers(session.ID)
	}
	return err
}

func validateMessageExtras(attachments []Attachment, links []string) error {
	totalBytes := 0
	for _, attachment := range attachments {
		if strings.TrimSpace(attachment.Name) == "" || strings.TrimSpace(attachment.Content) == "" {
			return invalid("attachment name and text content are required")
		}
		totalBytes += len(attachment.Content)
	}
	if totalBytes > 128*1024 {
		return invalid("text attachments may not exceed 128 KiB per message")
	}
	for _, link := range links {
		if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://") {
			return invalid("links must use http or https")
		}
	}
	return nil
}

func distinctStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// appendEvent publishes a local wake hint after the store commits the event.
// The store serializes event IDs per session across all replicas.
func (s *Service) appendEvent(ctx context.Context, sessionID string, input CreateEventInput) error {
	_, err := s.store.AppendEvent(ctx, sessionID, input)
	if err == nil {
		s.notifyEventSubscribers(sessionID)
	}
	return err
}

// SubscribeEvents wakes an SSE consumer immediately after an event has been
// durably appended. The channel is only a wake-up hint; consumers must still
// use their event cursor to fetch the authoritative ordered rows.
func (s *Service) SubscribeEvents(ctx context.Context, sessionID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	subID := strings.TrimSpace(sessionID)
	s.subMu.Lock()
	if s.subscribers == nil {
		s.subscribers = make(map[string]map[chan struct{}]struct{})
	}
	if s.subscribers[subID] == nil {
		s.subscribers[subID] = make(map[chan struct{}]struct{})
	}
	s.subscribers[subID][ch] = struct{}{}
	s.subMu.Unlock()
	var removeOnce sync.Once
	done := make(chan struct{})
	remove := func() {
		removeOnce.Do(func() {
			close(done)
			s.subMu.Lock()
			if group := s.subscribers[subID]; group != nil {
				delete(group, ch)
				if len(group) == 0 {
					delete(s.subscribers, subID)
				}
			}
			s.subMu.Unlock()
		})
	}
	if ctx != nil {
		go func() {
			select {
			case <-ctx.Done():
				remove()
			case <-done:
			}
		}()
	}
	return ch, remove
}

func (s *Service) notifyEventSubscribers(sessionID string) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subscribers[strings.TrimSpace(sessionID)] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Service) EventsAfter(ctx context.Context, sessionID string, after int64, limit int) ([]Event, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, invalid("session id is required")
	}
	if after < 0 {
		return nil, invalid("event id must not be negative")
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	return s.store.EventsAfter(ctx, strings.TrimSpace(sessionID), after, limit)
}

func (s *Service) EventsAfterRun(ctx context.Context, sessionID, runID string, attempt int, after int64, limit int) ([]Event, error) {
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	if sessionID == "" || runID == "" {
		return nil, invalid("session id and run id are required")
	}
	if attempt < 1 || attempt > 100 {
		return nil, invalid("attempt must be between 1 and 100")
	}
	if after < 0 {
		return nil, invalid("event id must not be negative")
	}
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	return s.store.EventsAfterRun(ctx, sessionID, runID, attempt, after, limit)
}

// SetScopeShared lets only the session creator opt in or out of sharing the
// entire diagnosis with users that have diagnosis:read in the same scope.
func (s *Service) SetScopeShared(ctx context.Context, sessionID string, shared bool) (Session, error) {
	session, err := s.store.Get(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return Session{}, err
	}
	if err := ensureSessionOwner(ctx, session); err != nil {
		return Session{}, err
	}
	return s.store.SetScopeShared(ctx, session.ID, shared)
}

func (s *Service) visibleResources(ctx context.Context, ids []string, requireUse bool) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s.resources == nil {
		return nil, invalid("target resources unavailable")
	}
	items, err := s.resources.GetMetadataMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	visible := make(map[string]bool, len(items))
	for _, item := range items {
		visible[item.ID] = (!requireUse || item.Status != "disabled") && resourceVisible(ctx, item.ScopeID, item.ID, requireUse)
	}
	return visible, nil
}
func (s *Service) validateTargets(ctx context.Context, ids []string, requireUse bool) error {
	visible, err := s.visibleResources(ctx, ids, requireUse)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !visible[id] {
			return authorization.ErrForbidden
		}
	}
	return nil
}

// Keep the claimed selection fixed, including its linked metadata, but always
// validate it using the execution actor's current permissions.
func (s *Service) checkExecutionSelection(ctx context.Context, session Session, ids []string) error {
	var snapshot rawApplicationResourceContext
	if len(session.ApplicationContext) > 0 {
		if err := json.Unmarshal(session.ApplicationContext, &snapshot); err != nil {
			return err
		}
	}
	apps := distinctIDs(session.ApplicationIDs)
	targets := slices.Clone(ids)
	for _, entry := range snapshot.Applications {
		if !slices.Contains(apps, entry.Application.ID) {
			return authorization.ErrForbidden
		}
		for _, link := range entry.Resources {
			targets = append(targets, link.ID)
		}
	}
	for _, id := range apps {
		if s.applications == nil {
			return authorization.ErrForbidden
		}
		app, err := s.applications.Get(ctx, id)
		if err != nil {
			return err
		}
		if app.Status == "disabled" || !allowsScope(ctx, app.ProjectScopeID) {
			return authorization.ErrForbidden
		}
	}
	return s.validateTargets(ctx, distinctIDs(targets), true)
}

func (s *Service) validateSessionTargets(ctx context.Context, session Session, requireUse bool) error {
	targets, err := s.store.Targets(ctx, session.ID)
	if err != nil {
		return err
	}
	return s.checkTargets(ctx, targets, requireUse)
}

func (s *Service) checkTargets(ctx context.Context, targets []Target, requireUse bool) error {
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.ResourceID)
	}
	return s.validateTargets(ctx, ids, requireUse)
}

func allowsScope(ctx context.Context, scopeID string) bool {
	if filter, ok := authorization.ScopeFilterFromContext(ctx); ok {
		return filter.Allows(scopeID)
	}
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok && (filter.Permission == authorization.DiagnosisStart || filter.Permission == authorization.DiagnosisRead) {
		return filter.Allows(scopeID, "")
	}
	return true
}

func diagnosisActorID(ctx context.Context) string {
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok {
		return strings.TrimSpace(filter.SubjectID)
	}
	if filter, ok := authorization.ScopeFilterFromContext(ctx); ok {
		return strings.TrimSpace(filter.SubjectID)
	}
	return ""
}

func ensureSessionAccess(ctx context.Context, session Session) error {
	if !allowsScope(ctx, session.ScopeID) {
		return authorization.ErrForbidden
	}
	if sessionOwnedByActor(ctx, session) {
		return nil
	}
	if session.ScopeShared {
		return nil
	}
	return authorization.ErrForbidden
}

func sessionOwnedByActor(ctx context.Context, session Session) bool {
	actorID := diagnosisActorID(ctx)
	return actorID != "" && session.ActorUserID != nil && strings.TrimSpace(*session.ActorUserID) == actorID
}

func ensureSessionOwner(ctx context.Context, session Session) error {
	if !allowsScope(ctx, session.ScopeID) || !sessionOwnedByActor(ctx, session) {
		return authorization.ErrForbidden
	}
	return nil
}

func resourceVisible(ctx context.Context, scopeID, resourceID string, requireUse bool) bool {
	var filter authorization.ResourceFilter
	var ok bool
	if requireUse {
		filter, ok = authorization.ResourceUseFilterFromContext(ctx)
	} else if readFilter, readOK := authorization.ResourceReadFilterFromContext(ctx); readOK {
		if readFilter.Allows(scopeID, resourceID) {
			return true
		}
		if useFilter, useOK := authorization.ResourceUseFilterFromContext(ctx); useOK {
			return useFilter.Allows(scopeID, resourceID)
		}
		return false
	}
	if !ok {
		filter, ok = authorization.ResourceFilterFromContext(ctx)
	}
	return !ok || filter.Allows(scopeID, resourceID)
}

func applicationResourceVisible(ctx context.Context, resourceScopeID, resourceID string) bool {
	return resourceVisible(ctx, resourceScopeID, resourceID, true)
}

func distinctIDs(values []string) []string { return distinctStrings(values) }

func titleFromQuestion(question string) string {
	runes := []rune(question)
	if len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return question
}

func (s *Service) filterEvidence(ctx context.Context, evidence []Evidence) ([]Evidence, error) {
	if filter, ok := authorization.ResourceReadFilterFromContext(ctx); ok {
		visible := make(map[string]bool)
		var ids []string
		for _, e := range evidence {
			if id := dereference(e.SourceResourceID); id != "" {
				ids = append(ids, id)
			}
		}
		if ids = distinctIDs(ids); len(ids) > 0 && s.resources != nil {
			sources, err := s.resources.GetMetadataMany(authorization.WithResourceFilter(ctx, filter), ids)
			if err != nil {
				return nil, err
			}
			for _, source := range sources {
				visible[source.ID] = filter.Allows(source.ScopeID, source.ID)
			}
		}
		evidence = slices.DeleteFunc(evidence, func(e Evidence) bool {
			sourceID := dereference(e.SourceResourceID)
			// Scope-level, topology and knowledge evidence has no resource source.
			// It is authorized by the session access check rather than discarded as
			// an unknown resource.
			return sourceID != "" && !visible[sourceID]
		})
	}
	return evidence, nil
}

func (s *Service) EvidenceDetail(ctx context.Context, sessionID, evidenceID string) (Evidence, error) {
	if evidenceID == "" {
		return Evidence{}, ErrNotFound
	}
	session, err := s.store.Get(ctx, sessionID)
	if err != nil {
		return Evidence{}, err
	}
	if err = ensureSessionAccess(ctx, session); err != nil {
		return Evidence{}, err
	}
	if err = s.validateSessionTargets(ctx, session, false); err != nil {
		return Evidence{}, err
	}
	items, err := s.store.Evidence(ctx, sessionID, evidenceID)
	if err != nil {
		return Evidence{}, err
	}
	items, err = s.filterEvidence(ctx, items)
	if err != nil {
		return Evidence{}, err
	}
	if len(items) != 1 {
		return Evidence{}, ErrNotFound
	}
	return items[0], nil
}
