package inspection

import (
	"context"
	"strings"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/expert"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type ResourceReader interface {
	GetMetadataMany(context.Context, []string) ([]resource.Resource, error)
}

type ExpertReader interface {
	GetExpert(context.Context, string) (expert.Expert, error)
}

type ExpertGroupReader interface {
	GetExpertGroup(context.Context, string) (expert.ExpertGroup, error)
}

type executionExpertResolver interface {
	Resolve(context.Context, string, string) (engine.Expert, error)
	ResolveVersion(context.Context, string, string, string) (engine.Expert, error)
	ResolveGroup(context.Context, string, string) (engine.ExpertGroup, error)
	ResolveGroupVersion(context.Context, string, string, string) (engine.ExpertGroup, error)
}

type Service struct {
	notificationService
	store         taskStore
	resources     ResourceReader
	applications  applicationReader
	experts       ExpertReader
	expertGroups  ExpertGroupReader
	execution     executionExpertResolver
	plans         engine.PlanResolver
	validateModel func(context.Context, string, string, string) error
}

func (s *Service) WithModelValidation(validate func(context.Context, string, string, string) error) *Service {
	s.validateModel = validate
	return s
}

type applicationReader interface {
	GetMetadataMany(context.Context, []string) ([]application.Application, error)
	DiagnosticCandidates(context.Context, string) ([]application.Application, error)
}

func (s *Service) WithApplications(reader applicationReader) *Service {
	s.applications = reader
	return s
}

func (s *Service) WithExpertGroups(reader ExpertGroupReader) *Service {
	s.expertGroups = reader
	return s
}

func (s *Service) WithExecutionResolver(resolver executionExpertResolver) *Service {
	s.execution = resolver
	return s
}

func (s *Service) WithPlanResolver(resolver engine.PlanResolver) *Service {
	s.plans = resolver
	return s
}

func (s *Service) ListApplications(ctx context.Context, scopeID string) ([]application.Application, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	if s.applications == nil {
		return nil, invalid("application targets are unavailable")
	}
	return s.applications.DiagnosticCandidates(ctx, scopeID)
}

type taskStore interface {
	UpdateTask(context.Context, Task, string) (Task, error)

	CreateManualRun(context.Context, Task, time.Time) (string, error)

	ListRunsPage(context.Context, string, RunFilter, int, *RunCursor) ([]Run, bool, error)

	EventNotifications(context.Context, string, string, int, int) (EventNotifications, error)
	ListEventsPage(context.Context, string, EventFilter, int, *pagination.Position) ([]Event, bool, error)
	Summary(context.Context, string, []string) (Summary, error)
	SetTaskStatus(context.Context, Task, string) error
	ContainsScopes(context.Context, string, []string) (bool, error)
	CreateTask(context.Context, Task, string) (Task, error)
	GetTask(context.Context, string, string) (Task, error)
	ListTasksPage(context.Context, string, TaskFilter, int, int) (Page[Task], error)
	DeleteTask(context.Context, string, string) error
	DebugProgress(context.Context, string, string, string, string) (DebugProgress, error)
}

type serviceStore interface {
	taskStore
	notificationStore
}

func NewService(store serviceStore, resources ResourceReader, experts ...ExpertReader) *Service {
	service := &Service{store: store, resources: resources, notificationService: newNotificationService(store)}
	if len(experts) > 0 {
		service.experts = experts[0]
	}
	return service
}

func (s *Service) CreateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	input = bindTaskVersions(input, Task{})
	task, err := s.prepareTask(ctx, input)
	if err != nil {
		return Task{}, err
	}
	return s.store.CreateTask(ctx, task, strings.TrimSpace(actorID))
}

func (s *Service) prepareTask(ctx context.Context, input Task) (Task, error) {
	task, err := normalizeTask(input)
	if err != nil {
		return Task{}, err
	}
	if !allowsScope(ctx, task.ScopeID) {
		return Task{}, authorization.ErrForbidden
	}
	if task.ProviderID != "" {
		if s.validateModel == nil || s.validateModel(ctx, task.ScopeID, task.ProviderID, task.ModelName) != nil {
			return Task{}, invalid("所选巡检模型在当前范围不可用，请重新选择")
		}
	}
	if err := s.validateTargets(ctx, task); err != nil {
		return Task{}, err
	}
	if task.ExpertID != "" {
		if s.experts != nil {
			item, readErr := s.experts.GetExpert(ctx, task.ExpertID)
			if readErr != nil {
				return Task{}, readErr
			}
			if !allowsScope(ctx, item.ScopeID) {
				return Task{}, authorization.ErrForbidden
			}
		}
	}

	if task.ExpertGroupID != "" && s.expertGroups != nil {
		group, readErr := s.expertGroups.GetExpertGroup(ctx, task.ExpertGroupID)
		if readErr != nil {
			return Task{}, readErr
		}
		if group.Status != "active" || !allowsScope(ctx, group.ScopeID) {
			return Task{}, authorization.ErrForbidden
		}
	}
	if task.SkillID != "" {
		if s.plans == nil {
			return Task{}, invalid("skill plan resolver is unavailable")
		}
		plan, resolveErr := s.plans.ResolvePlan(ctx, task.ScopeID, task.SkillID, task.SkillVersionID)
		if resolveErr != nil {
			return Task{}, resolveErr
		}
		if strings.TrimSpace(plan.SourceSkillID) == "" || strings.TrimSpace(plan.SourceVersionID) == "" {
			return Task{}, invalid("skill plan did not resolve an exact version")
		}
		task.SkillID, task.SkillVersionID = plan.SourceSkillID, plan.SourceVersionID
	}
	if task.ExpertID != "" {
		if s.execution == nil {
			return Task{}, invalid("expert resolver is unavailable")
		}
		var (
			profile    engine.Expert
			resolveErr error
		)
		if task.ExpertVersionID != "" {
			profile, resolveErr = s.execution.ResolveVersion(ctx, task.ScopeID, task.ExpertID, task.ExpertVersionID)
		} else {
			profile, resolveErr = s.execution.Resolve(ctx, task.ScopeID, task.ExpertID)
		}
		if resolveErr != nil {
			return Task{}, resolveErr
		}
		if strings.TrimSpace(profile.ExpertVersionID) == "" {
			return Task{}, invalid("expert did not resolve an exact version")
		}
		task.ExpertVersionID = profile.ExpertVersionID
	}
	if task.ExpertGroupID != "" {
		if s.execution == nil {
			return Task{}, invalid("expert group resolver is unavailable")
		}
		var (
			group      engine.ExpertGroup
			resolveErr error
		)
		if task.ExpertGroupVersionID != "" {
			group, resolveErr = s.execution.ResolveGroupVersion(ctx, task.ScopeID, task.ExpertGroupID, task.ExpertGroupVersionID)
		} else {
			group, resolveErr = s.execution.ResolveGroup(ctx, task.ScopeID, task.ExpertGroupID)
		}
		if resolveErr != nil {
			return Task{}, resolveErr
		}
		if strings.TrimSpace(group.ExpertGroupVersionID) == "" {
			return Task{}, invalid("expert group did not resolve an exact version")
		}
		task.ExpertGroupVersionID = group.ExpertGroupVersionID
	}
	return task, nil
}

func (s *Service) UpdateTask(ctx context.Context, id string, patch TaskPatch, actorID string) (Task, error) {
	if !allowsScope(ctx, patch.ScopeID) {
		return Task{}, authorization.ErrForbidden
	}
	existing, err := s.store.GetTask(ctx, patch.ScopeID, id)
	if err != nil {
		return Task{}, err
	}
	if patch.Revision != nil && *patch.Revision != existing.Revision {
		return Task{}, ErrConflict
	}
	// Refresh only explicitly submitted selectors, which passed the HTTP use checks.
	if patch.RefreshVersions {
		if patch.SkillID != nil {
			existing.SkillVersionID = ""
		}
		if patch.ExpertID != nil {
			existing.ExpertVersionID = ""
		}
		if patch.ExpertGroupID != nil {
			existing.ExpertGroupVersionID = ""
		}
	}
	task, err := s.prepareTask(ctx, bindTaskVersions(patch.apply(existing), existing))
	if err != nil {
		return Task{}, err
	}
	return s.store.UpdateTask(ctx, task, actorID)
}

func bindTaskVersions(input, existing Task) Task {
	// Only unchanged selectors may reuse a pinned version.
	input.SkillVersionID, input.ExpertVersionID, input.ExpertGroupVersionID = "", "", ""
	if input.SkillID == existing.SkillID {
		input.SkillVersionID = existing.SkillVersionID
	}
	if input.ExpertID == existing.ExpertID {
		input.ExpertVersionID = existing.ExpertVersionID
	}
	if input.ExpertGroupID == existing.ExpertGroupID {
		input.ExpertGroupVersionID = existing.ExpertGroupVersionID
	}
	return input
}

// DebugTask freezes the submitted form without saving or scheduling it.
func (s *Service) DebugTask(ctx context.Context, input Task, refreshVersions bool, actorID string, now time.Time) (string, error) {
	if !allowsScope(ctx, input.ScopeID) || actorID == "" {
		return "", authorization.ErrForbidden
	}
	var original Task
	if input.ID != "" {
		var err error
		original, err = s.store.GetTask(ctx, input.ScopeID, input.ID)
		if err != nil {
			return "", err
		}
		if input.Revision != original.Revision {
			return "", ErrConflict
		}
	}
	if refreshVersions {
		original = Task{}
	}
	input = bindTaskVersions(input, original)
	input.debugTaskID = input.ID
	input.ID, input.Status, input.CreatedBy, input.UpdatedBy = "", TaskActive, actorID, actorID
	input.Retries = 0
	task, err := s.prepareTask(ctx, input)
	if err != nil {
		return "", err
	}
	return s.store.CreateManualRun(ctx, task, now)
}

func (s *Service) ListTasksPage(ctx context.Context, scopeID string, filter TaskFilter, page, pageSize int) (Page[Task], error) {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return Page[Task]{}, authorization.ErrForbidden
	}
	return s.store.ListTasksPage(ctx, scopeID, filter, page, pageSize)
}

func (s *Service) StartManualRun(ctx context.Context, scopeID, taskID string, now time.Time) (string, error) {
	if authorization.ActorID(ctx) == "" || !allowsScope(ctx, scopeID) {
		return "", authorization.ErrForbidden
	}
	item, err := s.store.GetTask(ctx, scopeID, strings.TrimSpace(taskID))
	if err != nil {
		return "", err
	}
	if item.Status != TaskActive {
		return "", ErrConflict
	}
	return s.store.CreateManualRun(ctx, item, now)
}

func (s *Service) ListRunsPage(ctx context.Context, scopeID string, filter RunFilter, limit int, cursor *RunCursor) ([]Run, bool, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, false, authorization.ErrForbidden
	}
	if len(filter.IDs) > 100 {
		return nil, false, invalid("too many inspection run IDs")
	}
	for _, id := range filter.IDs {
		if strings.TrimSpace(id) == "" || len(id) > 128 {
			return nil, false, invalid("invalid inspection run ID")
		}
	}
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	if filter.TaskID != "" {
		if _, err := s.store.GetTask(ctx, scopeID, filter.TaskID); err != nil {
			return nil, false, err
		}
	}
	if cursor != nil && (cursor.WindowStart.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("inspection run cursor is invalid")
	}
	return s.store.ListRunsPage(ctx, scopeID, filter, limit, cursor)
}

func (s *Service) ListEventsPage(ctx context.Context, scopeID string, filter EventFilter, limit int, cursor *pagination.Position) ([]Event, bool, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, false, authorization.ErrForbidden
	}
	for _, level := range filter.Levels {
		if !ValidResultLevel(level) {
			return nil, false, invalid("inspection event level is invalid")
		}
	}
	if cursor != nil && (cursor.CreatedAt.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("inspection event cursor is invalid")
	}
	return s.store.ListEventsPage(ctx, scopeID, filter, limit, cursor)
}

func (s *Service) Summary(ctx context.Context, scopeID string, taskIDs []string) (Summary, error) {
	if !allowsScope(ctx, scopeID) {
		return Summary{}, authorization.ErrForbidden
	}
	if len(taskIDs) > 100 {
		return Summary{}, invalid("too many inspection task IDs")
	}
	return s.store.Summary(ctx, scopeID, taskIDs)
}
func (s *Service) SetTaskStatus(ctx context.Context, scopeID, taskID, status string) error {
	if !allowsScope(ctx, scopeID) {
		return authorization.ErrForbidden
	}
	if status != TaskActive && status != TaskDisabled {
		return invalid("invalid task status")
	}
	item, err := s.store.GetTask(ctx, scopeID, taskID)
	if err != nil {
		return err
	}
	if item.Status == status {
		return nil
	}
	if item.Status == TaskDraft && status == TaskDisabled {
		return ErrConflict
	}
	item.Status = status
	if status == TaskActive {
		item, err = s.prepareTask(ctx, item)
		if err != nil {
			return err
		}
	}
	return s.store.SetTaskStatus(ctx, item, authorization.ActorID(ctx))
}

func (s *Service) validateTargets(ctx context.Context, task Task) error {
	scopes := append([]string{}, task.TargetScopeIDs...)
	var resourceScopes []string
	if len(task.TargetResourceIDs) > 0 {
		if s.resources == nil {
			return invalid("resource service is unavailable")
		}
		items, err := s.resources.GetMetadataMany(ctx, task.TargetResourceIDs)
		if err != nil {
			return err
		}
		if len(items) != len(task.TargetResourceIDs) {
			return authorization.ErrForbidden
		}
		access, restricted := authorization.ResourceFilterFromContext(ctx)
		use, limited := authorization.ResourceUseFilterFromContext(ctx)
		for _, r := range items {
			if r.Status == "disabled" || restricted && !access.Allows(r.ScopeID, r.ID) || limited && !use.Allows(r.ScopeID, r.ID) {
				return authorization.ErrForbidden
			}
			resourceScopes = append(resourceScopes, r.ScopeID)
		}
	}
	if len(task.TargetApplicationIDs) > 0 {
		if s.applications == nil {
			return invalid("application targets are unavailable")
		}
		apps, err := s.applications.GetMetadataMany(ctx, task.TargetApplicationIDs)
		if err != nil {
			return err
		}
		if len(apps) != len(task.TargetApplicationIDs) {
			return authorization.ErrForbidden
		}
		for _, app := range apps {
			if app.Status == "disabled" {
				return authorization.ErrForbidden
			}
			scopes = append(scopes, app.ProjectScopeID)
		}
	}
	if err := s.validateTargetScopes(ctx, task.ScopeID, distinctIDs(scopes)); err != nil {
		return err
	}
	return s.checkScopeContainment(ctx, task.ScopeID, distinctIDs(resourceScopes))
}
func (s *Service) validateTargetScopes(ctx context.Context, root string, scopes []string) error {
	if len(scopes) == 0 {
		return nil
	}
	use, restricted := authorization.ResourceUseFilterFromContext(ctx)
	for _, target := range scopes {
		if restricted && !use.Allows(target, "") {
			return authorization.ErrForbidden
		}
	}
	return s.checkScopeContainment(ctx, root, scopes)
}
func (s *Service) checkScopeContainment(ctx context.Context, root string, scopes []string) error {
	if len(scopes) == 0 {
		return nil
	}
	for _, target := range scopes {
		if !allowsScope(ctx, target) {
			return authorization.ErrForbidden
		}
	}
	ok, err := s.store.ContainsScopes(ctx, root, scopes)
	if err != nil {
		return err
	}
	if !ok {
		return authorization.ErrForbidden
	}
	return nil
}
func allowsScope(ctx context.Context, scopeID string) bool {
	filter, ok := authorization.ScopeFilterFromContext(ctx)
	return !ok || filter.Allows(scopeID)
}
