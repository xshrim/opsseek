package inspection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/expert"
	"opsseek/backend/notification"
	"opsseek/backend/resource"
	"opsseek/backend/secret"
)

type ResourceReader interface {
	Get(context.Context, string) (resource.Resource, error)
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
	store        taskStore
	resources    ResourceReader
	applications interface {
		Get(context.Context, string) (application.Application, error)
		DiagnosticContext(context.Context, string, string) (application.DiagnosticContext, error)
		DiagnosticCandidates(context.Context, string) ([]application.Application, error)
	}
	experts      ExpertReader
	expertGroups ExpertGroupReader
	execution    executionExpertResolver
	plans        engine.PlanResolver
	cipher       secret.Cipher
	providers    notification.ProviderRegistry
	tester       NotificationTester
}

func (s *Service) WithApplications(reader interface {
	Get(context.Context, string) (application.Application, error)
	DiagnosticContext(context.Context, string, string) (application.DiagnosticContext, error)
	DiagnosticCandidates(context.Context, string) ([]application.Application, error)
}) *Service {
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

type NotificationTester interface {
	Send(context.Context, string, map[string]string, string, string) (int, string, time.Duration, error)
}

type encryptedChannel struct {
	Channel    NotificationChannel
	Ciphertext []byte
	KeyVersion string
}

type notificationChannelStore interface {
	CreateConfiguredChannel(context.Context, NotificationChannel, []byte, string, string) (NotificationChannel, error)
	ListConfiguredChannels(context.Context, string) ([]encryptedChannel, error)
	ListConfiguredChannelsPage(context.Context, string, string, int, int) (Page[encryptedChannel], error)
	GetConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
	UpdateConfiguredChannel(context.Context, NotificationChannel, []byte, string, string) (NotificationChannel, error)
	DeleteConfiguredChannel(context.Context, string, string) error
	ReserveChannelTest(context.Context, string) error
	GetAccessibleConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
}

type notificationRuleStore interface {
	CreateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	UpdateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	ListNotificationRules(context.Context, string) ([]NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (Page[NotificationRule], error)
	ListNotificationRecords(context.Context, string, string) ([]NotificationRecord, error)
	ListNotificationRecordsPage(context.Context, string, string, int, *Cursor) ([]NotificationRecord, bool, error)
	DeleteNotificationRule(context.Context, string, string) error
}

type taskStore interface {
	ContainsScope(context.Context, string, string) (bool, error)
	CreateTask(context.Context, Task, string) (Task, error)
	GetTask(context.Context, string, string) (Task, error)
	ListTasks(context.Context, string) ([]Task, error)
	ListTasksPage(context.Context, string, string, int, int) (Page[Task], error)
}

func NewService(store taskStore, resources ResourceReader, experts ...ExpertReader) *Service {
	service := &Service{store: store, resources: resources, providers: notification.DefaultProviderRegistry(), tester: NotifySender{}}
	if len(experts) > 0 {
		service.experts = experts[0]
	}
	return service
}

func (s *Service) WithNotificationSecurity(cipher secret.Cipher, providers notification.ProviderRegistry) *Service {
	s.cipher = cipher
	s.providers = providers
	return s
}

func (s *Service) CreateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	input.SkillVersionID, input.ExpertVersionID, input.ExpertGroupVersionID = "", "", ""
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
	for _, targetID := range task.TargetScopeIDs {
		if err := s.validateTargetScope(ctx, task.ScopeID, targetID); err != nil {
			return Task{}, err
		}
	}
	for _, targetID := range task.TargetResourceIDs {
		if err := s.validateResource(ctx, task.ScopeID, targetID); err != nil {
			return Task{}, err
		}
	}
	for _, appID := range task.TargetApplicationIDs {
		if s.applications == nil {
			return Task{}, invalid("application targets are unavailable")
		}
		app, err := s.applications.Get(ctx, appID)
		if err != nil {
			return Task{}, err
		}
		if app.Status == "disabled" {
			return Task{}, authorization.ErrForbidden
		}
		if err := s.validateTargetScope(ctx, task.ScopeID, app.ProjectScopeID); err != nil {
			return Task{}, err
		}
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
	if strings.TrimSpace(task.ExpertID) != "" && strings.TrimSpace(task.ExpertGroupID) != "" {
		return Task{}, invalid("expert_id and expert_group_id are mutually exclusive")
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

func (s *Service) UpdateTask(ctx context.Context, input Task, actorID string) (Task, error) {
	existing, err := s.store.GetTask(ctx, input.ScopeID, input.ID)
	if err != nil {
		return Task{}, err
	}
	if input.SkillID == existing.SkillID {
		input.SkillVersionID = existing.SkillVersionID
	} else {
		input.SkillVersionID = ""
	}
	if input.ExpertID == existing.ExpertID {
		input.ExpertVersionID = existing.ExpertVersionID
	} else {
		input.ExpertVersionID = ""
	}
	if input.ExpertGroupID == existing.ExpertGroupID {
		input.ExpertGroupVersionID = existing.ExpertGroupVersionID
	} else {
		input.ExpertGroupVersionID = ""
	}
	task, err := s.prepareTask(ctx, input)
	if err != nil {
		return Task{}, err
	}
	store, ok := s.store.(interface {
		UpdateTask(context.Context, Task, string) (Task, error)
	})
	if !ok {
		return Task{}, invalid("inspection task store is unavailable")
	}
	return store.UpdateTask(ctx, task, actorID)
}

// DebugTask freezes the submitted form without saving or scheduling it.
func (s *Service) DebugTask(ctx context.Context, input Task, actorID string, now time.Time) (string, error) {
	input.ID, input.Status, input.CreatedBy = "", TaskActive, actorID
	input.SkillVersionID, input.ExpertVersionID, input.ExpertGroupVersionID = "", "", ""
	input.Retries = 0
	input.Cron = "0 * * * *"
	task, err := s.prepareTask(ctx, input)
	if err != nil {
		return "", err
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return "", invalid("inspection run store is unavailable")
	}
	targets, err := store.ResolveTargets(ctx, task)
	if err != nil {
		return "", err
	}
	if len(targets) == 0 {
		return "", invalid("no executable inspection targets")
	}
	return store.CreateManualRun(ctx, task, now, targets)
}

func (s *Service) ListTasks(ctx context.Context, scopeID string) ([]Task, error) {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	return s.store.ListTasks(ctx, scopeID)
}

func (s *Service) ListTasksPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[Task], error) {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return Page[Task]{}, authorization.ErrForbidden
	}
	return s.store.ListTasksPage(ctx, scopeID, query, page, pageSize)
}

type operationalStore interface {
	taskStore
	ResolveTargets(context.Context, Task) ([]string, error)
	CreateManualRun(context.Context, Task, time.Time, []string) (string, error)
	ListRuns(context.Context, string, int) ([]Run, error)
	ListTaskRuns(context.Context, string, string) ([]Run, error)
	ListRunsPage(context.Context, string, int, *RunCursor) ([]Run, bool, error)
	ListTaskRunsPage(context.Context, string, string, int, *RunCursor) ([]Run, bool, error)
	ListEvents(context.Context, string, string) ([]Event, error)
	ListEventsPage(context.Context, string, string, int, *Cursor) ([]Event, bool, error)
	Summary(context.Context, string) (Summary, error)
	SetTaskStatus(context.Context, string, string, string, *Task) error
}

func (s *Service) StartManualRun(ctx context.Context, scopeID, taskID string, now time.Time) (string, error) {
	if !allowsScope(ctx, scopeID) {
		return "", authorization.ErrForbidden
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return "", invalid("inspection run store is unavailable")
	}
	item, err := s.store.GetTask(ctx, scopeID, strings.TrimSpace(taskID))
	if err != nil {
		return "", err
	}
	if item.Status != TaskActive {
		return "", ErrConflict
	}
	targets, err := store.ResolveTargets(ctx, item)
	if err != nil {
		return "", err
	}
	if len(targets) == 0 {
		return "", ErrConflict
	}
	return store.CreateManualRun(ctx, item, now, targets)
}

func (s *Service) ListRuns(ctx context.Context, scopeID string, limit int) ([]Run, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, invalid("inspection run store is unavailable")
	}
	return store.ListRuns(ctx, scopeID, limit)
}

func (s *Service) ListTaskRuns(ctx context.Context, scopeID, taskID string) ([]Run, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	if _, err := s.store.GetTask(ctx, scopeID, strings.TrimSpace(taskID)); err != nil {
		return nil, err
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, invalid("inspection run store is unavailable")
	}
	return store.ListTaskRuns(ctx, scopeID, taskID)
}

func (s *Service) ListRunsPage(ctx context.Context, scopeID string, limit int, cursor *RunCursor) ([]Run, bool, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, false, authorization.ErrForbidden
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, false, invalid("inspection run store is unavailable")
	}
	if cursor != nil && (cursor.WindowStart.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("inspection run cursor is invalid")
	}
	return store.ListRunsPage(ctx, scopeID, limit, cursor)
}

func (s *Service) ListTaskRunsPage(ctx context.Context, scopeID, taskID string, limit int, cursor *RunCursor) ([]Run, bool, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, false, authorization.ErrForbidden
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, false, invalid("inspection run store is unavailable")
	}
	if _, err := s.store.GetTask(ctx, scopeID, strings.TrimSpace(taskID)); err != nil {
		return nil, false, err
	}
	if cursor != nil && (cursor.WindowStart.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("inspection run cursor is invalid")
	}
	return store.ListTaskRunsPage(ctx, scopeID, taskID, limit, cursor)
}

func (s *Service) ListEventsPage(ctx context.Context, scopeID, level string, limit int, cursor *Cursor) ([]Event, bool, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, false, authorization.ErrForbidden
	}
	if level != "" && level != "critical" && level != "warning" && level != "notice" && level != "info" {
		return nil, false, invalid("inspection event level is invalid")
	}
	if cursor != nil && (cursor.CreatedAt.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("inspection event cursor is invalid")
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, false, invalid("inspection event store is unavailable")
	}
	return store.ListEventsPage(ctx, scopeID, level, limit, cursor)
}

func (s *Service) ListEvents(ctx context.Context, scopeID, level string) ([]Event, error) {
	if !allowsScope(ctx, scopeID) {
		return nil, authorization.ErrForbidden
	}
	if level != "" && level != "critical" && level != "warning" && level != "notice" && level != "info" {
		return nil, invalid("inspection event level is invalid")
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return nil, invalid("inspection event store is unavailable")
	}
	return store.ListEvents(ctx, scopeID, level)
}

func (s *Service) Summary(ctx context.Context, scopeID string) (Summary, error) {
	if !allowsScope(ctx, scopeID) {
		return Summary{}, authorization.ErrForbidden
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return Summary{}, invalid("inspection summary store is unavailable")
	}
	return store.Summary(ctx, scopeID)
}
func (s *Service) ListChannels(ctx context.Context, scopeID string) ([]NotificationChannel, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return nil, err
	}
	if s.cipher != nil {
		store, err := s.channelStore()
		if err != nil {
			return nil, err
		}
		encrypted, err := store.ListConfiguredChannels(ctx, scopeID)
		if err != nil {
			return nil, err
		}
		items := make([]NotificationChannel, 0, len(encrypted))
		for _, item := range encrypted {
			config, err := s.decryptConfig(item)
			if err != nil {
				return nil, fmt.Errorf("decrypt notification channel configuration")
			}
			item.Channel.Config = s.providers.PublicConfig(item.Channel.Kind, config)
			items = append(items, item.Channel)
		}
		return items, nil
	}
	return nil, invalid("notification configuration encryption is unavailable")
}

func (s *Service) ListChannelsPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[NotificationChannel], error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return Page[NotificationChannel]{}, err
	}
	store, err := s.channelStore()
	if err != nil {
		return Page[NotificationChannel]{}, err
	}
	result, err := store.ListConfiguredChannelsPage(ctx, scopeID, query, page, pageSize)
	if err != nil {
		return Page[NotificationChannel]{}, err
	}
	items := make([]NotificationChannel, 0, len(result.Items))
	for _, item := range result.Items {
		config, decryptErr := s.decryptConfig(item)
		if decryptErr != nil {
			return Page[NotificationChannel]{}, fmt.Errorf("decrypt notification channel configuration")
		}
		item.Channel.Config = s.providers.PublicConfig(item.Channel.Kind, config)
		items = append(items, item.Channel)
	}
	return Page[NotificationChannel]{Items: items, Page: result.Page, PageSize: result.PageSize, Total: result.Total}, nil
}

func (s *Service) ListNotificationProviders(ctx context.Context, scopeID string) ([]NotificationProvider, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return nil, err
	}
	return s.providers.List(), nil
}

func (s *Service) CreateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	rule, err := s.prepareNotificationRule(ctx, input)
	if err != nil {
		return NotificationRule{}, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return NotificationRule{}, invalid("notification rule store is unavailable")
	}
	return store.CreateNotificationRule(ctx, rule)
}

func (s *Service) UpdateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	rule, err := s.prepareNotificationRule(ctx, input)
	if err != nil {
		return NotificationRule{}, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return NotificationRule{}, invalid("notification rule store is unavailable")
	}
	return store.UpdateNotificationRule(ctx, rule)
}

func (s *Service) ListNotificationRules(ctx context.Context, scopeID string) ([]NotificationRule, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return nil, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return nil, invalid("notification rule store is unavailable")
	}
	return store.ListNotificationRules(ctx, scopeID)
}

func (s *Service) ListNotificationRulesPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[NotificationRule], error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return Page[NotificationRule]{}, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return Page[NotificationRule]{}, invalid("notification rule store is unavailable")
	}
	return store.ListNotificationRulesPage(ctx, scopeID, query, page, pageSize)
}

func (s *Service) ListNotificationRecords(ctx context.Context, scopeID, ruleID string) ([]NotificationRecord, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return nil, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return nil, invalid("notification rule store is unavailable")
	}
	return store.ListNotificationRecords(ctx, scopeID, ruleID)
}

func (s *Service) ListNotificationRecordsPage(ctx context.Context, scopeID, ruleID string, limit int, cursor *Cursor) ([]NotificationRecord, bool, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return nil, false, err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return nil, false, invalid("notification rule store is unavailable")
	}
	if cursor != nil && (cursor.CreatedAt.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("notification record cursor is invalid")
	}
	return store.ListNotificationRecordsPage(ctx, scopeID, ruleID, limit, cursor)
}

func (s *Service) DeleteNotificationRule(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return err
	}
	store, ok := s.store.(notificationRuleStore)
	if !ok {
		return invalid("notification rule store is unavailable")
	}
	return store.DeleteNotificationRule(ctx, id, scopeID)
}

func (s *Service) prepareNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	rule, err := normalizeNotificationRule(input)
	if err != nil {
		return NotificationRule{}, err
	}
	if err = validateNotificationScope(ctx, rule.ScopeID); err != nil {
		return NotificationRule{}, err
	}
	channels, err := s.channelStore()
	if err != nil {
		return NotificationRule{}, err
	}
	for _, channelID := range rule.ChannelIDs {
		channel, readErr := channels.GetAccessibleConfiguredChannel(ctx, channelID, rule.ScopeID)
		if readErr != nil {
			return NotificationRule{}, readErr
		}
		if channel.Channel.Status != "active" {
			return NotificationRule{}, ErrConflict
		}
	}
	return rule, nil
}

func (s *Service) CreateConfiguredChannel(ctx context.Context, item NotificationChannel, config map[string]string) (NotificationChannel, error) {
	item.ScopeID, item.Name = strings.TrimSpace(item.ScopeID), strings.TrimSpace(item.Name)
	item.Kind = strings.TrimSpace(item.Kind)
	if err := validateNotificationScope(ctx, item.ScopeID); err != nil {
		return NotificationChannel{}, err
	}
	if item.Name == "" || len(item.Name) > 120 {
		return NotificationChannel{}, invalid("channel name must contain 1 to 120 characters")
	}
	if err := s.providers.Validate(item.Kind, config); err != nil {
		return NotificationChannel{}, invalid(err.Error())
	}
	if item.Status == "" {
		item.Status = "active"
	}
	if item.Status != "active" && item.Status != "disabled" {
		return NotificationChannel{}, invalid("invalid channel status")
	}
	if item.RateLimitPerMinute == 0 {
		item.RateLimitPerMinute = 30
	}
	if item.RateLimitPerMinute < 1 || item.RateLimitPerMinute > 600 {
		return NotificationChannel{}, invalid("channel rate limit must be between 1 and 600 per minute")
	}
	store, err := s.channelStore()
	if err != nil {
		return NotificationChannel{}, err
	}
	ciphertext, keyVersion, hash, err := s.encryptConfig(config)
	if err != nil {
		return NotificationChannel{}, err
	}
	created, err := store.CreateConfiguredChannel(ctx, item, ciphertext, keyVersion, hash)
	if err == nil {
		created.Config = s.providers.PublicConfig(created.Kind, config)
	}
	return created, err
}

func (s *Service) UpdateConfiguredChannel(ctx context.Context, scopeID, id string, patch NotificationChannel, config map[string]string) (NotificationChannel, error) {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return NotificationChannel{}, err
	}
	store, err := s.channelStore()
	if err != nil {
		return NotificationChannel{}, err
	}
	current, err := store.GetConfiguredChannel(ctx, id, scopeID)
	if err != nil {
		return NotificationChannel{}, err
	}
	if current.Channel.ScopeID != scopeID {
		return NotificationChannel{}, authorization.ErrForbidden
	}
	currentConfig, err := s.decryptConfig(current)
	if err != nil {
		return NotificationChannel{}, fmt.Errorf("decrypt notification channel configuration")
	}
	merged := s.providers.MergeConfig(current.Channel.Kind, currentConfig, config)
	if err := s.providers.Validate(current.Channel.Kind, merged); err != nil {
		return NotificationChannel{}, invalid(err.Error())
	}
	if patch.Name != "" {
		patch.Name = strings.TrimSpace(patch.Name)
		if patch.Name == "" || len(patch.Name) > 120 {
			return NotificationChannel{}, invalid("channel name must contain 1 to 120 characters")
		}
		current.Channel.Name = patch.Name
	}
	if patch.Status != "" {
		if patch.Status != "active" && patch.Status != "disabled" {
			return NotificationChannel{}, invalid("invalid channel status")
		}
		current.Channel.Status = patch.Status
	}
	if patch.RateLimitPerMinute != 0 {
		if patch.RateLimitPerMinute < 1 || patch.RateLimitPerMinute > 600 {
			return NotificationChannel{}, invalid("channel rate limit must be between 1 and 600 per minute")
		}
		current.Channel.RateLimitPerMinute = patch.RateLimitPerMinute
	}
	if patch.ShareWithChildrenSet {
		current.Channel.ShareWithChildren = patch.ShareWithChildren
	}
	current.Channel.ShareWithChildrenSet = patch.ShareWithChildrenSet
	ciphertext, keyVersion, hash, err := s.encryptConfig(merged)
	if err != nil {
		return NotificationChannel{}, err
	}
	updated, err := store.UpdateConfiguredChannel(ctx, current.Channel, ciphertext, keyVersion, hash)
	if err != nil {
		return NotificationChannel{}, err
	}
	updated.Config = s.providers.PublicConfig(updated.Kind, merged)
	return updated, nil
}

func (s *Service) DeleteConfiguredChannel(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return err
	}
	store, err := s.channelStore()
	if err != nil {
		return err
	}
	return store.DeleteConfiguredChannel(ctx, id, scopeID)
}

func (s *Service) TestConfiguredChannel(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID); err != nil {
		return err
	}
	store, err := s.channelStore()
	if err != nil {
		return err
	}
	item, err := store.GetConfiguredChannel(ctx, id, scopeID)
	if err != nil {
		return err
	}
	if item.Channel.Status != "active" {
		return ErrConflict
	}
	config, err := s.decryptConfig(item)
	if err != nil {
		return fmt.Errorf("decrypt notification channel configuration")
	}
	if err := store.ReserveChannelTest(ctx, id); err != nil {
		return err
	}
	if s.tester == nil {
		return invalid("notification test sender is unavailable")
	}
	_, _, _, err = s.tester.Send(ctx, item.Channel.Kind, config, "OpsSeek notification test", "This is a test notification from OpsSeek.")
	if err != nil {
		return fmt.Errorf("notification channel test failed")
	}
	return nil
}

func (s *Service) channelStore() (notificationChannelStore, error) {
	store, ok := s.store.(notificationChannelStore)
	if !ok {
		return nil, invalid("notification store is unavailable")
	}
	if s.cipher == nil {
		return nil, invalid("notification configuration encryption is unavailable")
	}
	return store, nil
}

func (s *Service) encryptConfig(config map[string]string) ([]byte, string, string, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, "", "", err
	}
	ciphertext, keyVersion, err := s.cipher.Encrypt(encoded)
	if err != nil {
		return nil, "", "", fmt.Errorf("encrypt notification channel configuration")
	}
	hash := sha256.Sum256(encoded)
	return ciphertext, keyVersion, hex.EncodeToString(hash[:]), nil
}

func (s *Service) decryptConfig(item encryptedChannel) (map[string]string, error) {
	if len(item.Ciphertext) == 0 && item.Channel.WebhookURL != "" {
		return map[string]string{"url": item.Channel.WebhookURL}, nil
	}
	encoded, err := s.cipher.Decrypt(item.Ciphertext, item.KeyVersion)
	if err != nil {
		return nil, err
	}
	config := map[string]string{}
	if err := json.Unmarshal(encoded, &config); err != nil {
		return nil, err
	}
	return config, nil
}
func (s *Service) SetTaskStatus(ctx context.Context, scopeID, taskID, status string) error {
	if !allowsScope(ctx, scopeID) {
		return authorization.ErrForbidden
	}
	if status != TaskActive && status != TaskDisabled {
		return invalid("invalid task status")
	}
	store, ok := s.store.(operationalStore)
	if !ok {
		return invalid("inspection task store is unavailable")
	}
	var prepared *Task
	if status == TaskActive {
		item, err := s.store.GetTask(ctx, scopeID, taskID)
		if err != nil {
			return err
		}
		item.Status = TaskActive
		if _, err := s.prepareTask(ctx, item); err != nil {
			return err
		}
		prepared = &item
	}
	return store.SetTaskStatus(ctx, taskID, scopeID, status, prepared)
}

func (s *Service) validateResource(ctx context.Context, scopeID, id string) error {
	if s.resources == nil {
		return invalid("resource service is unavailable")
	}
	item, err := s.resources.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.validateTargetScope(ctx, scopeID, item.ScopeID); err != nil {
		return err
	}
	if filter, ok := authorization.ResourceFilterFromContext(ctx); ok && !filter.Allows(item.ScopeID, item.ID) {
		return authorization.ErrForbidden
	}
	if filter, ok := authorization.ResourceUseFilterFromContext(ctx); ok && !filter.Allows(item.ScopeID, item.ID) {
		return authorization.ErrForbidden
	}
	return nil
}

func (s *Service) validateTargetScope(ctx context.Context, root, target string) error {
	if !allowsScope(ctx, target) {
		return authorization.ErrForbidden
	}
	if filter, ok := authorization.ResourceUseFilterFromContext(ctx); ok && !filter.Allows(target, "") {
		return authorization.ErrForbidden
	}
	contains, err := s.store.ContainsScope(ctx, root, target)
	if err != nil {
		return err
	}
	if !contains {
		return authorization.ErrForbidden
	}
	return nil
}

func allowsScope(ctx context.Context, scopeID string) bool {
	filter, ok := authorization.ScopeFilterFromContext(ctx)
	return !ok || filter.Allows(scopeID)
}

func validateNotificationScope(ctx context.Context, scopeID string) error {
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	if strings.TrimSpace(scopeID) == "" || !restricted || !filter.Allows(scopeID) {
		return authorization.ErrForbidden
	}
	return nil
}
