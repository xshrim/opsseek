package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestAutomaticSkillsAreNotCutOffAfterTwo(t *testing.T) {
	plans := routingPlanResolver{builtinPlans: map[string]ExecutionPlan{}}
	request := Request{ScopeID: "scope", Purpose: PurposeDiagnosis, Task: "inspect"}
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("skill-%d", i)
		plans.builtinPlans[id] = ExecutionPlan{SourceSkillID: id, SourceVersionID: "v1", Name: id, Instruction: id}
		request.AutomaticSkills = append(request.AutomaticSkills, AutomaticSkill{ID: id})
	}
	runtime := New(fakeRunner{run: func(_ context.Context, r Request) (Result, error) {
		for id := range plans.builtinPlans {
			if !strings.Contains(r.Instruction, id) {
				t.Errorf("missing %s", id)
			}
		}
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plans)
	if _, err := runtime.Execute(context.Background(), request); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitSkillReservesBudgetAndInspectionKeepsTaskDescription(t *testing.T) {
	plans := routingPlanResolver{builtinPlans: map[string]ExecutionPlan{"large": {SourceSkillID: "auto", SourceVersionID: "v1", Instruction: strings.Repeat("x", maxSkillInstructionBytes)}}, plans: map[string]ExecutionPlan{"chosen:v1": {SourceSkillID: "chosen", SourceVersionID: "v1", Instruction: "用户技能"}}}
	skipped := false
	runtime := New(fakeRunner{run: func(_ context.Context, r Request) (Result, error) {
		if !strings.Contains(r.Instruction, "仅汇总版本") || !strings.Contains(r.Instruction, "巡检任务描述优先") || !strings.Contains(r.Instruction, "用户技能") {
			t.Fatalf("instruction lost: %q", r.Instruction)
		}
		return Result{Output: "ok"}, nil
	}}).WithPlanResolver(plans)
	_, err := runtime.Execute(context.Background(), Request{ScopeID: "scope", Purpose: PurposeInspection, Task: "inspect", Instruction: "仅汇总版本", SkillID: "chosen", SkillVersionID: "v1", AutomaticSkills: []AutomaticSkill{{ID: "large"}}, EventSink: func(e Event) error {
		if e.Type == "execution.skill.skipped" {
			skipped = true
		}
		return nil
	}})
	if err != nil || !skipped {
		t.Fatalf("err=%v skipped=%v", err, skipped)
	}
}

type selectingPlans struct {
	routingPlanResolver
	called bool
}

func (p *selectingPlans) ResolveBuiltinSkills(context.Context, string, SkillSelectionContext) ([]BuiltinSkillSummary, []AutomaticSkill, error) {
	p.called = true
	return nil, []AutomaticSkill{{ID: "automatic"}}, nil
}

func TestExplicitSkillAndExpertDoNotDisableAutomaticSelection(t *testing.T) {
	plans := &selectingPlans{routingPlanResolver: routingPlanResolver{
		plans: map[string]ExecutionPlan{
			"chosen:v1":       {SourceSkillID: "chosen", SourceVersionID: "v1", Instruction: "用户方法"},
			"expert-skill:v2": {SourceSkillID: "expert-skill", SourceVersionID: "v2", Instruction: "专家方法"},
		},
		builtinPlans: map[string]ExecutionPlan{"automatic": {SourceSkillID: "automatic", SourceVersionID: "v3", Instruction: "平台方法"}},
	}}
	request := Request{ScopeID: "scope", SkillID: "chosen", SkillVersionID: "v1", SkillSelection: &SkillSelectionContext{Purpose: PurposeDiagnosis}, ResolvedExpert: &Expert{SkillBindings: []SkillBinding{{SkillID: "expert-skill", SkillVersionID: "v2"}}}}
	runtime := New(nil).WithPlanResolver(plans)
	if err := runtime.activateSkills(context.Background(), &request, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !plans.called {
		t.Fatal("explicit selection disabled automatic routing")
	}
	for _, content := range []string{"用户方法", "专家方法", "平台方法"} {
		if !strings.Contains(request.Instruction, content) {
			t.Fatalf("missing %s in combined instructions", content)
		}
	}
}
