package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type SkillActivation struct{ Source, Identifier, SkillID, VersionID string }

func (event Event) SkillActivation() (SkillActivation, bool) {
	if event.Type != "execution.skill.activated" {
		return SkillActivation{}, false
	}
	get := func(key string) string { value, _ := event.Payload[key].(string); return strings.TrimSpace(value) }
	return SkillActivation{Source: get("source"), Identifier: get("id"), SkillID: get("skill_id"), VersionID: get("skill_version_id")}, true
}

type skillCandidate struct {
	started        time.Time
	onDemand       bool
	carryover      bool
	source         string
	reason         string
	id             string
	skillID        string
	skillVersionID string
}

type activatedSkill struct {
	source string
	plan   ExecutionPlan
}

func (r *Runtime) activateSkills(ctx context.Context, request *Request, sink EventSink) error {
	catalog, candidates, err := r.skillCandidates(ctx, request, sink)
	if err != nil {
		return err
	}
	activated, instructionBytes, err := r.activateSkillCandidates(ctx, request, candidates, sink)
	if err != nil {
		return err
	}
	request.Instruction = skillInstructions(*request, activated)
	return r.addBuiltinSkillReader(ctx, request, catalog, activated, instructionBytes, sink)
}

func (r *Runtime) skillCandidates(ctx context.Context, request *Request, sink EventSink) ([]BuiltinSkillSummary, []skillCandidate, error) {
	var catalog []BuiltinSkillSummary
	if request.SkillSelection != nil {
		request.SkillSelection.ResourceIDs = request.Context.ResourceIDs
		resolver, ok := r.plans.(BuiltinSkillResolver)
		if !ok {
			return nil, nil, errors.New("built-in skill resolver is unavailable")
		}
		var err error
		catalog, request.AutomaticSkills, err = resolver.ResolveBuiltinSkills(ctx, request.ScopeID, *request.SkillSelection)
		if err != nil {
			return nil, nil, err
		}
		request.SkillSelection.Catalog = catalog
	}

	candidates := make([]skillCandidate, 0, len(request.AutomaticSkills)+1)
	seenAutomatic := make(map[string]struct{}, len(request.AutomaticSkills))
	for _, item := range request.AutomaticSkills {
		if catalog != nil && !item.Preload {
			continue
		}
		id, versionID := strings.TrimSpace(item.ID), strings.TrimSpace(item.VersionID)
		identity := id
		if item.SkillID != "" {
			identity = item.SkillID
		}
		if _, exists := seenAutomatic[identity]; exists {
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{
				"source": "context", "id": id, "reason": "duplicate context skill",
			}})
			continue
		}
		seenAutomatic[identity] = struct{}{}
		candidates = append(candidates, skillCandidate{
			source: "context", skillID: item.SkillID, id: id,
			skillVersionID: versionID, reason: item.Reason, carryover: item.Carryover,
		})
	}
	if request.SkillID != "" || request.SkillVersionID != "" {
		candidates = append(candidates, skillCandidate{
			source: "user", reason: "用户指定的技能",
			skillID: request.SkillID, skillVersionID: request.SkillVersionID,
		})
	}
	if request.ResolvedExpert != nil {
		for _, binding := range request.ResolvedExpert.SkillBindings {
			candidates = append(candidates, skillCandidate{
				source: "expert", reason: "专家绑定的技能",
				skillID: binding.SkillID, skillVersionID: binding.SkillVersionID,
			})
		}
	}
	if request.ResolvedExpertGroup != nil {
		for _, member := range request.ResolvedExpertGroup.Members {
			for _, binding := range member.Expert.SkillBindings {
				candidates = append(candidates, skillCandidate{
					source: "expert", reason: "专家组成员绑定的技能",
					skillID: binding.SkillID, skillVersionID: binding.SkillVersionID,
				})
			}
		}
	}
	prioritizeSkillCandidates(candidates)
	if len(candidates) > 0 && r.plans == nil {
		return nil, nil, errors.New("execution plan resolver is unavailable")
	}
	return catalog, candidates, nil
}

func prioritizeSkillCandidates(candidates []skillCandidate) {
	sourcePriority := map[string]int{"user": 0, "expert": 1, "context": 2}
	sort.SliceStable(candidates, func(left, right int) bool {
		return sourcePriority[candidates[left].source] < sourcePriority[candidates[right].source]
	})
}

func (r *Runtime) activateSkillCandidates(ctx context.Context, request *Request, candidates []skillCandidate, sink EventSink) ([]activatedSkill, int, error) {
	activated := make([]activatedSkill, 0, len(candidates))
	seenSkills := make(map[string]struct{}, len(candidates))
	instructionBytes := 0
	for _, candidate := range candidates {
		candidate.started = time.Now()
		plan, err := r.resolveSkillCandidate(ctx, request.ScopeID, candidate)
		if err != nil {
			return nil, 0, err
		}
		if strings.TrimSpace(plan.SourceSkillID) == "" || strings.TrimSpace(plan.Instruction) == "" {
			return nil, 0, fmt.Errorf("%s skill plan is incomplete", candidate.source)
		}
		if _, exists := seenSkills[plan.SourceSkillID]; exists {
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{
				"source": candidate.source, "skill_id": plan.SourceSkillID,
				"skill_version_id": plan.SourceVersionID, "name": plan.Name,
				"reason": "higher-priority skill is already active",
			}})
			continue
		}
		if instructionBytes+len(plan.Instruction) > maxSkillInstructionBytes {
			if candidate.source != "context" {
				return nil, 0, fmt.Errorf("explicit skill instructions exceed the %d-byte budget", maxSkillInstructionBytes)
			}
			_ = sink(Event{Type: "execution.skill.skipped", Status: StatusRunning, Payload: map[string]any{
				"source": candidate.source, "skill_id": plan.SourceSkillID,
				"skill_version_id": plan.SourceVersionID, "name": plan.Name,
				"reason": "combined skill instruction budget exceeded",
			}})
			continue
		}
		seenSkills[plan.SourceSkillID] = struct{}{}
		instructionBytes += len(plan.Instruction)
		activated = append(activated, activatedSkill{source: candidate.source, plan: plan})
		if candidate.source == "user" {
			request.InputSchema = plan.InputSchema
			if len(request.OutputSchema) == 0 {
				request.OutputSchema = plan.OutputSchema
			}
			request.Requirements.Capabilities = append(request.Requirements.Capabilities, plan.Capabilities...)
		}
		if !candidate.carryover {
			if err := emitSkillActivated(sink, candidate, plan); err != nil {
				return nil, 0, err
			}
		}
	}
	return activated, instructionBytes, nil
}

func (r *Runtime) resolveSkillCandidate(ctx context.Context, scopeID string, candidate skillCandidate) (ExecutionPlan, error) {
	if candidate.source != "context" || candidate.skillID != "" {
		plan, err := r.capabilities().Skill(ctx, scopeID, candidate.skillID, candidate.skillVersionID)
		if err != nil {
			return ExecutionPlan{}, fmt.Errorf("resolve %s skill: %w", candidate.source, err)
		}
		return plan, nil
	}
	resolver, ok := r.plans.(BuiltinPlanResolver)
	if !ok {
		return ExecutionPlan{}, errors.New("built-in skill resolver is unavailable")
	}
	if candidate.skillVersionID == "" {
		plan, err := resolver.ResolveBuiltinPlan(ctx, scopeID, candidate.id)
		if err != nil {
			return ExecutionPlan{}, fmt.Errorf("resolve %s skill: %w", candidate.source, err)
		}
		return plan, nil
	}
	versionResolver, ok := r.plans.(BuiltinPlanVersionResolver)
	if !ok {
		return ExecutionPlan{}, errors.New("built-in skill version resolver is unavailable")
	}
	plan, err := versionResolver.ResolveBuiltinPlanVersion(ctx, scopeID, candidate.id, candidate.skillVersionID)
	if err == nil && plan.SourceVersionID != candidate.skillVersionID {
		return ExecutionPlan{}, ErrCapabilityVersion
	}
	if err != nil {
		return ExecutionPlan{}, fmt.Errorf("resolve %s skill: %w", candidate.source, err)
	}
	return plan, nil
}

func emitSkillActivated(sink EventSink, candidate skillCandidate, plan ExecutionPlan) error {
	payload := map[string]any{
		"source": candidate.source, "skill_id": plan.SourceSkillID,
		"skill_version_id": plan.SourceVersionID, "content_sha256": plan.ContentSHA256,
		"name": plan.Name, "reason": candidate.reason,
	}
	payload["duration_us"] = time.Since(candidate.started).Microseconds()
	if candidate.onDemand {
		payload["activation"] = "on_demand"
	}
	if candidate.carryover {
		payload["activation"] = "carryover"
	}
	if candidate.id != "" {
		payload["id"] = candidate.id
	}
	return sink(Event{Type: "execution.skill.activated", Status: StatusRunning, Payload: payload})
}

func skillInstructions(request Request, activated []activatedSkill) string {
	sections := []string{strings.TrimSpace(request.Instruction)}
	if len(activated) > 0 || request.ResolvedExpert != nil || request.ResolvedExpertGroup != nil {
		priority := "技能和专家补充方法与领域知识，用户本次明确要求优先。"
		if request.Purpose == PurposeInspection {
			priority = "结合巡检任务描述、技能和专家要求执行。业务要求冲突时，巡检任务描述优先。"
		}
		sections = append(sections, priority+"遵守平台权限和只读执行边界。")
	}
	for _, source := range []string{"context", "user"} {
		for _, item := range activated {
			if item.source == source {
				sections = append(sections, "## "+diagnosisSkillSectionTitle(source, item.plan.Name)+"\n"+strings.TrimSpace(item.plan.Instruction))
			}
		}
	}
	if request.ResolvedExpert != nil && strings.TrimSpace(request.ResolvedExpert.Description) != "" {
		sections = append(sections, "## 专家描述\n"+strings.TrimSpace(request.ResolvedExpert.Description))
	}
	if request.ResolvedExpertGroup != nil && strings.TrimSpace(request.ResolvedExpertGroup.Description) != "" {
		sections = append(sections, "## 专家组描述\n"+strings.TrimSpace(request.ResolvedExpertGroup.Description))
	}
	for _, item := range activated {
		if item.source == "expert" {
			sections = append(sections, "## "+diagnosisSkillSectionTitle(item.source, item.plan.Name)+"\n"+strings.TrimSpace(item.plan.Instruction))
		}
	}
	return strings.TrimSpace(strings.Join(sections, "\n\n"))
}

func (r *Runtime) addBuiltinSkillReader(ctx context.Context, request *Request, catalog []BuiltinSkillSummary, activated []activatedSkill, instructionBytes int, sink EventSink) error {
	if catalog == nil {
		return nil
	}
	builtinCatalog := make([]BuiltinSkillSummary, 0, len(catalog))
	for _, item := range catalog {
		if item.SkillID == "" {
			builtinCatalog = append(builtinCatalog, item)
		}
	}
	return r.attachSkillReader(ctx, request, builtinCatalog, activated, instructionBytes, sink)
}
