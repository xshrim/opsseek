package inspection

import (
	"context"
	"testing"
	"time"

	"opsseek/backend/authorization"
)

type draftStore struct {
	task        Task
	saved, runs int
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
func (s *draftStore) ListTasks(context.Context, string) ([]Task, error) { return []Task{s.task}, nil }
func (s *draftStore) ResolveTargets(context.Context, Task) ([]string, error) {
	return []string{"resource"}, nil
}
func (s *draftStore) CreateManualRun(_ context.Context, task Task, _ time.Time, _ []string) (string, error) {
	s.runs++
	s.task = task
	return "run", nil
}
func (s *draftStore) ListRuns(context.Context, string, int) ([]Run, error)     { return nil, nil }
func (s *draftStore) ListAlerts(context.Context, string, int) ([]Alert, error) { return nil, nil }
func (s *draftStore) Summary(context.Context, string) (Summary, error)         { return Summary{}, nil }
func (s *draftStore) SetTaskStatus(context.Context, string, string, string, *Task) error {
	s.saved++
	return nil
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
	task.Cron = "not a valid schedule"
	task.TargetResourceIDs = nil
	task.TargetLabels = map[string]string{"env": "prod"}
	store := &draftStore{}
	id, err := NewService(store, nil).DebugTask(context.Background(), task, "actor", time.Now())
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
