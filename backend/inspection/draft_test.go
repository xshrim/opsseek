package inspection

import (
	"context"
	"testing"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

type draftStore struct {
	task        Task
	saved, runs int
	listReads   int
	getReads    int
}

func (s *draftStore) ContainsScope(_ context.Context, root, target string) (bool, error) {
	return root == target || root == "platform" && target == "project", nil
}

func (s *draftStore) CreateTask(_ context.Context, task Task, _ string) (Task, error) {
	s.saved++
	s.task = task
	return task, nil
}
func (s *draftStore) UpdateTask(_ context.Context, task Task, _ string) (Task, error) {
	s.saved++
	s.task = task
	return task, nil
}
func (s *draftStore) GetTask(_ context.Context, _, id string) (Task, error) {
	s.getReads++
	if s.task.ID != id {
		return Task{}, ErrNotFound
	}
	return s.task, nil
}
func (s *draftStore) ListTasksPage(context.Context, string, string, int, int) (Page[Task], error) {
	s.listReads++
	return Page[Task]{}, nil
}
func (s *draftStore) ResolveTargets(context.Context, Task) ([]string, error) {
	return []string{"resource"}, nil
}
func (s *draftStore) CreateManualRun(_ context.Context, task Task, _ time.Time, _ []string) (string, error) {
	s.runs++
	s.task = task
	return "run", nil
}
func (s *draftStore) ListRunsPage(context.Context, string, RunFilter, int, *RunCursor) ([]Run, bool, error) {
	return nil, false, nil
}
func (s *draftStore) ListEventsPage(context.Context, string, string, int, *pagination.Position) ([]Event, bool, error) {
	return nil, false, nil
}
func (s *draftStore) Summary(context.Context, string) (Summary, error) { return Summary{}, nil }
func (s *draftStore) SetTaskStatus(context.Context, string, string, string, *Task) error {
	s.saved++
	return nil
}
func (*draftStore) ListNotificationRecordsPage(context.Context, string, string, int, *pagination.Position) ([]NotificationRecord, bool, error) {
	return nil, false, nil
}

func TestDraftCanBeIncompleteButCannotActivate(t *testing.T) {
	task := validTask()
	task.Status = TaskDraft
	task.ID = "draft"
	task.Cron = ""
	task.Description = ""
	task.TargetResourceIDs = nil
	store := &draftStore{}
	service := NewService(store, nil)
	if _, err := service.CreateTask(context.Background(), task, "actor"); err != nil {
		t.Fatal(err)
	}
	if err := service.SetTaskStatus(context.Background(), task.ScopeID, task.ID, TaskActive); err == nil {
		t.Fatal("incomplete draft activated")
	}
	if store.saved != 1 {
		t.Fatal("invalid activation mutated task")
	}
}

func TestDebugFreezesFormWithoutSavingOrNotifying(t *testing.T) {
	task := validTask()
	task.ID = "saved-task"
	task.Status = TaskDraft
	task.Cron = "0 * * * *"
	task.ProviderID, task.ModelName = "channel", "model"
	task.TargetResourceIDs = nil
	task.TargetLabels = map[string]string{"env": "prod"}
	store := &draftStore{}
	id, err := NewService(store, nil).WithModelValidation(func(context.Context, string, string, string) error { return nil }).DebugTask(context.Background(), task, "actor", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if id != "run" || store.saved != 0 || store.runs != 1 || store.task.ID != "" || store.task.CreatedBy != "actor" {
		t.Fatalf("debug mutated task: %#v", store)
	}
}

func TestCronIsValidatedBeforeScheduling(t *testing.T) {
	task := validTask()
	task.Cron = "not cron"
	if _, err := normalizeTask(task); err == nil {
		t.Fatal("invalid cron accepted")
	}
}

func TestUpdateTaskReadsOnlyTheTaskBeingUpdated(t *testing.T) {
	existing := validTask()
	existing.ID = "task-1"
	existing.Status = TaskActive
	store := &draftStore{task: existing}
	task := existing
	task.Name = "更新后的任务"
	service := NewService(store, draftResources{})

	updated, err := service.UpdateTask(context.Background(), task.ID, TaskPatch{ScopeID: task.ScopeID, Name: &task.Name}, "actor")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != task.Name || store.getReads != 1 || store.listReads != 0 {
		t.Fatalf("updated=%+v direct reads=%d list reads=%d", updated, store.getReads, store.listReads)
	}
}

type inspectionVersionResolver struct {
	planVersions   []string
	expertVersions []string
	groupVersions  []string
}

func (r *inspectionVersionResolver) ResolvePlan(_ context.Context, _ string, skillID, versionID string) (engine.ExecutionPlan, error) {
	r.planVersions = append(r.planVersions, versionID)
	resolvedVersion := versionID
	if resolvedVersion == "" {
		resolvedVersion = "skill-current"
	}
	return engine.ExecutionPlan{SourceSkillID: skillID, SourceVersionID: resolvedVersion}, nil
}

func (r *inspectionVersionResolver) Resolve(_ context.Context, _ string, expertID string) (engine.Expert, error) {
	r.expertVersions = append(r.expertVersions, "latest")
	return engine.Expert{ExpertID: expertID, ExpertVersionID: "expert-current"}, nil
}

func (r *inspectionVersionResolver) ResolveVersion(_ context.Context, _, _, versionID string) (engine.Expert, error) {
	r.expertVersions = append(r.expertVersions, versionID)
	return engine.Expert{ExpertVersionID: versionID}, nil
}

func (r *inspectionVersionResolver) ResolveGroup(_ context.Context, _ string, groupID string) (engine.ExpertGroup, error) {
	r.groupVersions = append(r.groupVersions, "latest")
	return engine.ExpertGroup{GroupID: groupID, ExpertGroupVersionID: "group-current"}, nil
}

func (r *inspectionVersionResolver) ResolveGroupVersion(_ context.Context, _, _, versionID string) (engine.ExpertGroup, error) {
	r.groupVersions = append(r.groupVersions, versionID)
	return engine.ExpertGroup{ExpertGroupVersionID: versionID}, nil
}

func TestUpdateTaskKeepsFrozenVersionUntilObjectChanges(t *testing.T) {
	resolver := &inspectionVersionResolver{}
	existing := validTask()
	existing.ID = "task-versions"
	existing.SkillID, existing.SkillVersionID = "skill-old", "skill-frozen"
	store := &draftStore{task: existing}
	service := NewService(store, draftResources{}).
		WithExecutionResolver(resolver).
		WithPlanResolver(resolver)

	newSkill := "skill-old"
	oldVersion := "history-version"
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, SkillID: &newSkill, SkillVersionID: &oldVersion,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.planVersions) != 1 || resolver.planVersions[0] != existing.SkillVersionID {
		t.Fatalf("same skill must keep frozen version, resolver calls = %#v", resolver.planVersions)
	}
	if store.task.SkillVersionID != existing.SkillVersionID {
		t.Fatalf("same skill changed version: %q", store.task.SkillVersionID)
	}

	changedSkill := "skill-new"
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, SkillID: &changedSkill, SkillVersionID: &oldVersion,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.planVersions) != 2 || resolver.planVersions[1] != "" {
		t.Fatalf("changed skill must resolve latest version, resolver calls = %#v", resolver.planVersions)
	}
	if store.task.SkillVersionID != "skill-current" {
		t.Fatalf("changed skill did not resolve current version: %q", store.task.SkillVersionID)
	}
}

func TestUpdateTaskKeepsExpertAndGroupVersionsUntilObjectChanges(t *testing.T) {
	resolver := &inspectionVersionResolver{}
	existing := validTask()
	existing.ID = "task-expert-versions"
	existing.ExpertID, existing.ExpertVersionID = "expert-old", "expert-frozen"
	store := &draftStore{task: existing}
	service := NewService(store, draftResources{}).WithExecutionResolver(resolver)

	expertID, history := existing.ExpertID, "expert-history"
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, ExpertID: &expertID, ExpertVersionID: &history,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.expertVersions) != 1 || resolver.expertVersions[0] != existing.ExpertVersionID || store.task.ExpertVersionID != existing.ExpertVersionID {
		t.Fatalf("same expert did not keep frozen version: calls=%#v task=%q", resolver.expertVersions, store.task.ExpertVersionID)
	}
	changedExpert := "expert-new"
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, ExpertID: &changedExpert, ExpertVersionID: &history,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.expertVersions) != 2 || resolver.expertVersions[1] != "latest" || store.task.ExpertVersionID != "expert-current" {
		t.Fatalf("changed expert did not resolve latest version: calls=%#v task=%q", resolver.expertVersions, store.task.ExpertVersionID)
	}

	groupID, groupHistory := "group-old", "group-history"
	existing = store.task
	existing.ExpertID, existing.ExpertVersionID = "", ""
	existing.ExpertGroupID, existing.ExpertGroupVersionID = groupID, "group-frozen"
	store.task = existing
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, ExpertGroupID: &groupID, ExpertGroupVersionID: &groupHistory,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.groupVersions) != 1 || resolver.groupVersions[0] != "group-frozen" || store.task.ExpertGroupVersionID != "group-frozen" {
		t.Fatalf("same expert group did not keep frozen version: calls=%#v task=%q", resolver.groupVersions, store.task.ExpertGroupVersionID)
	}
	changedGroup := "group-new"
	if _, err := service.UpdateTask(context.Background(), existing.ID, TaskPatch{
		ScopeID: existing.ScopeID, ExpertGroupID: &changedGroup, ExpertGroupVersionID: &groupHistory,
	}, "actor"); err != nil {
		t.Fatal(err)
	}
	if len(resolver.groupVersions) != 2 || resolver.groupVersions[1] != "latest" || store.task.ExpertGroupVersionID != "group-current" {
		t.Fatalf("changed expert group did not resolve latest version: calls=%#v task=%q", resolver.groupVersions, store.task.ExpertGroupVersionID)
	}
}

type draftResources struct{}

func (draftResources) Get(_ context.Context, id string) (resource.Resource, error) {
	return resource.Resource{ID: id, ScopeID: "scope-1", Kind: "PostgreSQL"}, nil
}

func TestTargetsRequireContainmentAndAuthorization(t *testing.T) {
	service := NewService(&draftStore{}, nil)
	for _, tc := range []struct {
		root, target string
		allowed      bool
	}{
		{"platform", "project", true}, {"project", "project", true}, {"project", "other-project", false},
	} {
		if err := service.validateTargetScope(context.Background(), tc.root, tc.target); (err == nil) != tc.allowed {
			t.Fatalf("%s -> %s: %v", tc.root, tc.target, err)
		}
	}
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{})
	if err := service.validateTargetScope(ctx, "platform", "project"); err == nil {
		t.Fatal("scope containment bypassed authorization")
	}
	ctx = authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"resource"}})
	if err := service.validateTargetScope(ctx, "platform", "project"); err == nil {
		t.Fatal("scope target bypassed resource use authorization")
	}
	ctx = authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"project"}})
	if err := service.validateTargetScope(ctx, "platform", "project"); err != nil {
		t.Fatalf("authorized scope target rejected: %v", err)
	}
}
