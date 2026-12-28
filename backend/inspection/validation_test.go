package inspection

import (
	"errors"
	"testing"
	"time"
)

func validTask() Task {
	return Task{ProviderID: "channel", ModelName: "model",
		ScopeID:           "scope-1",
		Name:              "数据库状态",
		Description:       "汇总连接数与慢查询。",
		Cron:              "0 * * * *",
		TargetResourceIDs: []string{"resource-1", "resource-1"},
		Timeout:           time.Minute,
		MaxToolCalls:      12,
		MaxTokens:         20000,
	}
}

func TestNormalizeTaskRequiresTargetAndBusinessInstruction(t *testing.T) {
	task, err := normalizeTask(validTask())
	if err != nil {
		t.Fatalf("normalizeTask() error = %v", err)
	}
	if task.Status != TaskActive || len(task.TargetResourceIDs) != 1 {
		t.Fatalf("normalized task = %#v", task)
	}

	withoutTarget := validTask()
	withoutTarget.TargetResourceIDs = nil
	withoutTarget.Labels = map[string]string{"env": "prod"}
	if _, err := normalizeTask(withoutTarget); !errors.As(err, new(*ValidationError)) {
		t.Fatalf("missing target error = %v", err)
	}

	withoutInstruction := validTask()
	withoutInstruction.Description = ""
	if _, err := normalizeTask(withoutInstruction); !errors.As(err, new(*ValidationError)) {
		t.Fatalf("missing instruction error = %v", err)
	}
}

func TestNormalizeTaskAcceptsDistinctScopeTargets(t *testing.T) {
	task := validTask()
	task.TargetResourceIDs = nil
	task.TargetScopeIDs = []string{"project-1", "project-1"}

	normalized, err := normalizeTask(task)
	if err != nil {
		t.Fatalf("normalizeTask() error = %v", err)
	}
	if len(normalized.TargetScopeIDs) != 1 || normalized.TargetScopeIDs[0] != "project-1" {
		t.Fatalf("scope targets = %#v, want one project target", normalized.TargetScopeIDs)
	}
}

func TestNormalizeTaskAllowsSkillWithoutDescriptionAndNormalizesTaskLabels(t *testing.T) {
	task := validTask()
	task.Description = ""
	task.SkillID = "skill-1"
	task.Labels = map[string]string{" env ": " prod "}
	normalized, err := normalizeTask(task)
	if err != nil {
		t.Fatalf("normalizeTask() error = %v", err)
	}
	if normalized.Labels["env"] != "prod" {
		t.Fatalf("labels = %#v", normalized.Labels)
	}
}
