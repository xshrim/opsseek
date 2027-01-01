package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	resourcetool "opsseek/backend/tool"
)

type investigationRequest struct {
	Objective string   `json:"objective"`
	Targets   []string `json:"targets"`
	Expert    string   `json:"expert,omitempty"`
	Reason    string   `json:"reason"`
	Expected  string   `json:"expected"`
}

type investigationResult struct {
	Facts       []string `json:"facts"`
	Inferences  []string `json:"inferences"`
	Unchecked   []string `json:"unchecked"`
	Suggestions []string `json:"suggestions"`
}

// InvestigationTask is an event-sourced, first-level task belonging to one Run.
type InvestigationTask struct {
	Ref                  string   `json:"task_ref"`
	RunID                string   `json:"run_id,omitempty"`
	Objective            string   `json:"objective"`
	Reason               string   `json:"reason"`
	Expected             string   `json:"expected"`
	Targets              []string `json:"targets"`
	registry             *TargetRegistry
	Expert               string              `json:"expert"`
	ExpertResponsibility string              `json:"expert_responsibility,omitempty"`
	Status               string              `json:"status"`
	Tools                []string            `json:"tools"`
	EvidenceIDs          []string            `json:"evidence_ids"`
	Result               investigationResult `json:"result"`
	StartedAt            time.Time           `json:"started_at"`
	CompletedAt          *time.Time          `json:"completed_at,omitempty"`
}

const MaxInvestigationTasks = 128

func investigationRef(index int) string { return fmt.Sprintf("investigation_%d", index) }

const investigationOutputSchema = `{"type":"object","required":["facts","inferences","unchecked","suggestions"],"additionalProperties":false,"properties":{
 "facts":{"type":"array","maxItems":30,"items":{"type":"string","minLength":1,"maxLength":600}},
 "inferences":{"type":"array","maxItems":20,"items":{"type":"string","minLength":1,"maxLength":600}},
 "unchecked":{"type":"array","maxItems":20,"items":{"type":"string","minLength":1,"maxLength":600}},
 "suggestions":{"type":"array","maxItems":10,"items":{"type":"string","minLength":1,"maxLength":600}}
}}`

func decodeInvestigationResult(output string) (investigationResult, error) {
	var report investigationResult
	err := json.Unmarshal([]byte(output), &report)
	return report, err
}

func investigationFailureReasons(result Result, err error) []string {
	if result.ErrorCode == "tool_budget" {
		return []string{"调查范围较大，单轮工具调用预算已用尽；此前收集的证据已保留，主智能体可据此继续分析或缩小范围后补充调查。"}
	}
	reasons := make([]string, 0, 2)
	message := safeProgressText(result.ErrorMessage, 1000)
	if message != "" {
		reasons = append(reasons, message)
	}
	if errText := safeProgressText(fmt.Sprint(err), 1000); err != nil && errText != "" && errText != message {
		reasons = append(reasons, errText)
	}
	if len(reasons) == 0 {
		return []string{"调查未完成，未返回具体原因"}
	}
	return reasons
}

// InvestigationPolicy is a server-only grant for first-level delegation.
// The host supplies identity, scope checks and execution keys, never executable tools.
type InvestigationPolicy struct {
	RunID                                string
	Collaboration, MaxTasks, Concurrency int
	MembersOnly                          bool
	Authorize                            func(context.Context, []string) (context.Context, error)
	ExecutionID                          func(string) string
}

// InvestigationUsage excludes the parent and is kept separate from its own model usage.
type InvestigationUsage struct {
	ExecutionID   string
	ToolCallCount int
	TotalTokens   int64
	Estimated     bool
}

// ExecutionTotals reports the cost of the whole execution tree. Per-execution
// trace events keep their own usage so observation queries never count it twice.
type ExecutionTotals struct {
	ExecutionIDs  []string
	ToolCallCount int
	TotalTokens   int64
	Estimated     bool
}

func (r Result) Totals() ExecutionTotals {
	out := ExecutionTotals{ToolCallCount: r.ToolCallCount, TotalTokens: r.TotalTokens, Estimated: r.Estimated}
	if r.ExecutionID != "" {
		out.ExecutionIDs = []string{r.ExecutionID}
	}
	for _, child := range r.Investigations {
		out.ExecutionIDs = append(out.ExecutionIDs, child.ExecutionID)
		out.ToolCallCount += child.ToolCallCount
		out.TotalTokens += child.TotalTokens
		out.Estimated = out.Estimated || child.Estimated
	}
	return out
}

type investigationExpert struct {
	profile        Expert
	responsibility string
}

type investigationDispatcher struct {
	experts           map[string]investigationExpert
	slots             chan struct{}
	created, maxTasks int
	runtime           *Runtime
	parent            Request
	evidenceSink      EvidenceSink
	mu                sync.Mutex
	usage             []InvestigationUsage
}

func (d *investigationDispatcher) tools() ([]Tool, string) {
	parent := d.parent
	policy, registry := parent.Investigation, parent.Context.Targets
	if policy == nil || registry == nil || registry.delegated || policy.Authorize == nil || policy.ExecutionID == nil {
		return nil, ""
	}
	degree := policy.Collaboration
	if degree < 2 || degree > 5 {
		return nil, "协同度 1：严格串行，由主助手顺序调查。"
	}
	resolvedExpert, resolvedExpertGroup := parent.ResolvedExpert, parent.ResolvedExpertGroup
	if policy.MembersOnly && (resolvedExpertGroup == nil || len(resolvedExpertGroup.Members) == 0) {
		return nil, ""
	}

	experts := make(map[string]investigationExpert)
	if resolvedExpert != nil {
		experts["expert_1"] = investigationExpert{profile: *resolvedExpert}
	}
	if resolvedExpertGroup != nil {
		for index, member := range resolvedExpertGroup.Members {
			if policy.MembersOnly && (member.Expert.ExpertID == "" || member.Expert.ExpertVersionID == "") {
				return nil, ""
			}
			experts[fmt.Sprintf("expert_%d", index+1)] = investigationExpert{profile: member.Expert, responsibility: strings.TrimSpace(member.Responsibility)}
		}
	}
	maxTasks, concurrency := policy.MaxTasks, policy.Concurrency
	if maxTasks <= 0 {
		maxTasks = 8
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	d.experts = experts
	maxTasks = min(maxTasks, MaxInvestigationTasks)
	d.maxTasks = maxTasks
	d.slots = make(chan struct{}, min(concurrency, maxTasks))
	preferences := []string{"", "严格串行", "谨慎协同：只有独立分支且收益明显时拆分", "适度协同：仅拆分部分独立分支", "积极协同：倾向拆分独立分支", "并行优先：优先并行独立分支，简单问题仍不拆分"}
	instruction := fmt.Sprintf("\n协同度 %d（%s）。仅拆分独立且不重复的调查，简单任务无需委派。核对结果和冲突，按需补查并说明未查范围。", degree, preferences[degree])
	toolDescription := "并行调查明确且独立的任务，返回证据和边界而非最终答案。每个任务的 targets 使用本轮已登记的目标编号。expert 可省略以使用内置资源调查能力，或选择 investigation_experts 中的 ref。可在审阅结果后再次调用；任务限额按整个执行累计。"
	if policy.MembersOnly {
		instruction += " 仅可委派给 investigation_experts 中的成员，每项必须提供 expert。仅按任务需要选择目标，不要求检查所有候选。"
		toolDescription = "按需委派独立调查。每项必须从 investigation_experts 选择 expert，targets 仅限本次候选目标。主助手负责复核和汇总。"
	}
	instruction += fmt.Sprintf(" 本次执行最多委派 %d 项，同时最多 %d 项。", maxTasks, min(concurrency, maxTasks))
	tool := ToolFunc{Def: ToolDefinition{
		Name: "investigate", Source: "engine-investigation", ReadOnly: true,
		ShortDescription: toolDescription,
		Description:      resourcetool.StandardDescription(toolDescription),
		InputSchema:      investigationSchema(policy.MembersOnly, maxTasks),
	}, Fn: d.invoke}

	expertViews := make(map[string]map[string]string)
	for ref, expert := range experts {
		expertViews[ref] = map[string]string{"name": expert.profile.Name, "responsibility": expert.responsibility}
	}
	expertJSON, _ := json.Marshal(expertViews)
	instruction += "\ninvestigation_experts=" + string(expertJSON)
	return []Tool{tool}, instruction
}

func investigationSchema(membersOnly bool, maxTasks int) json.RawMessage {
	required := []string{"objective", "targets", "reason", "expected"}
	expertDescription := "可选专家引用，必须来自 investigation_experts；省略时使用内置资源调查能力。"
	if membersOnly {
		required = append(required, "expert")
		expertDescription = "必须来自 investigation_experts。"
	}
	fields, _ := json.Marshal(required)
	return json.RawMessage(fmt.Sprintf(`{"type":"object","required":["tasks"],"properties":{"tasks":{"type":"array","minItems":1,"maxItems":%d,"description":"本批次要并行调查的任务，与此前批次共享累计任务预算。","items":{"type":"object","required":%s,"properties":{"objective":{"type":"string","minLength":1,"maxLength":2000,"description":"要回答的具体调查问题，最多 2000 字符。"},
 "targets":{"type":"array","minItems":1,"maxItems":20,"description":"从本轮 targets 中原样选取一个或多个不重复的编号，与 load_resource_context 通用。","items":{"type":"string","maxLength":80}},
 "expert":{"type":"string","maxLength":80,"description":"%s"},
 "reason":{"type":"string","minLength":1,"maxLength":1000,"description":"说明该任务为何有助于当前任务，最多 1000 字符。"},
 "expected":{"type":"string","minLength":1,"maxLength":2000,"description":"期望返回的证据或判断范围，最多 2000 字符。"}},"additionalProperties":false}}},"additionalProperties":false}`, min(maxTasks, MaxInvestigationTasks), fields, expertDescription))
}

func (d *investigationDispatcher) invoke(toolCtx context.Context, args map[string]any) (ToolResult, error) {
	policy, registry, experts := d.parent.Investigation, d.parent.Context.Targets, d.experts
	encoded, err := json.Marshal(args)
	if err != nil || len(encoded) > 1<<20 {
		return ToolResult{}, errors.New("investigation request is too large or invalid")
	}
	var batch struct {
		Tasks []investigationRequest `json:"tasks"`
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&batch); err != nil || len(batch.Tasks) == 0 || len(batch.Tasks) > MaxInvestigationTasks {
		return ToolResult{}, errors.New("investigation tasks are invalid")
	}
	resolved := make([]*TargetRegistry, len(batch.Tasks))
	resourceIDs := make([]string, 0)
	seenResources := make(map[string]struct{})
	for index, task := range batch.Tasks {
		if strings.TrimSpace(task.Objective) == "" || strings.TrimSpace(task.Reason) == "" || strings.TrimSpace(task.Expected) == "" || utf8.RuneCountInString(task.Objective) > 2000 || utf8.RuneCountInString(task.Reason) > 1000 || utf8.RuneCountInString(task.Expected) > 2000 || len(task.Targets) == 0 || len(task.Targets) > 20 {
			return ToolResult{}, errors.New("task objective, scope, reason and expected result are required and bounded")
		}
		if policy.MembersOnly || task.Expert != "" {
			if _, ok := experts[task.Expert]; !ok {
				return ToolResult{}, errors.New("unknown investigation expert")
			}
		}
		subset, err := registry.Subset(task.Targets)
		if err != nil {
			return ToolResult{}, err
		}
		resolved[index] = subset
		for _, id := range subset.ResourceIDs() {
			if _, exists := seenResources[id]; !exists {
				seenResources[id] = struct{}{}
				resourceIDs = append(resourceIDs, id)
			}
		}
	}
	caller := toolCtx
	toolCtx, err = policy.Authorize(toolCtx, resourceIDs)
	if err != nil {
		return ToolResult{}, err
	}
	toolCtx = InheritExecutionBudget(toolCtx, caller)
	d.mu.Lock()
	if len(batch.Tasks) > d.maxTasks-d.created {
		d.mu.Unlock()
		return ToolResult{Output: map[string]any{"status": "not_started", "unchecked": "single-turn task limit reached; continue serially or report unchecked scope"}}, nil
	}
	base := d.created
	d.created += len(batch.Tasks)
	d.mu.Unlock()
	results := make([]InvestigationTask, len(batch.Tasks))
	var wg sync.WaitGroup
	failures := make([]error, len(results))
	for index, task := range batch.Tasks {
		results[index] = InvestigationTask{Ref: investigationRef(base + index + 1), RunID: policy.RunID,
			Objective: safeProgressText(task.Objective, 2000), Reason: safeProgressText(task.Reason, 1000), Expected: safeProgressText(task.Expected, 2000),
			Targets: task.Targets, registry: resolved[index], Expert: "内置资源调查",
			Status: "queued", Tools: []string{}, EvidenceIDs: []string{},
			Result: investigationResult{Facts: []string{}, Inferences: []string{}, Unchecked: []string{}, Suggestions: []string{}}, StartedAt: time.Now().UTC()}
		if worker, ok := experts[task.Expert]; ok {
			results[index].Expert = worker.profile.Name
			results[index].ExpertResponsibility = worker.responsibility
		}
		if err := d.record(results[index]); err != nil {
			return ToolResult{}, err
		}
	}
	for index, task := range batch.Tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			failures[index] = d.runTask(toolCtx, &results[index], experts[task.Expert].profile)
		}()
	}
	wg.Wait()
	if err := errors.Join(failures...); err != nil {
		return ToolResult{}, err
	}
	for index := range results {
		results[index].RunID = ""
	}
	d.mu.Lock()
	remaining := d.maxTasks - d.created
	d.mu.Unlock()
	return ToolResult{Output: map[string]any{"tasks": results, "remaining_tasks": remaining, "next_step": "Review evidence and contradictions; continue with tools or another independent batch when needed. This is not a final answer."}, Untrusted: true}, nil
}

func (d *investigationDispatcher) runTask(ctx context.Context, task *InvestigationTask, expert Expert) error {
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
	}
	var auditErr error
	if ctx.Err() != nil {
		task.Status = "cancelled"
		task.Result.Unchecked = []string{"cancelled before investigation started"}
	} else {
		task.Status = "running"
		if auditErr = d.record(*task); auditErr != nil {
			task.Status = "failed"
			task.Result.Unchecked = []string{"task audit unavailable; investigation not executed"}
		} else {
			d.execute(ctx, task, expert)
		}
	}
	now := time.Now().UTC()
	task.CompletedAt = &now
	return errors.Join(auditErr, d.record(*task))
}

func (d *investigationDispatcher) record(task InvestigationTask) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	var payload map[string]any
	if err = json.Unmarshal(data, &payload); err != nil {
		return err
	}
	return d.parent.EventSink(Event{Type: "investigation.updated", Status: StatusRunning, Payload: payload})
}

func (d *investigationDispatcher) execute(ctx context.Context, task *InvestigationTask, expert Expert) {
	parent := d.parent
	policy := parent.Investigation
	resourceIDs := task.registry.ResourceIDs()
	budget := parent.Budget
	budget.MaxOutputTokens = min(8192, budget.MaxOutputTokens)
	budget.MaxOutputBytes = min(32<<10, budget.MaxOutputBytes)

	objectKinds := []string{}
	if task.registry.HasApplications() {
		objectKinds = append(objectKinds, "application")
	}
	instruction := "仅调查指定目标，复用已有证据，足以回答子任务时结束。facts 写核实的事实，inferences 写推断，suggestions 写后续建议。说明调查范围，不代替主助手作最终答复。"
	if strings.TrimSpace(task.ExpertResponsibility) != "" {
		instruction += "\n\n所选专家的职责范围：" + safeProgressText(task.ExpertResponsibility, 1000)
	}
	id := policy.ExecutionID(task.Ref)
	profile := parent.Profile
	if parent.Purpose == PurposeDiagnosis {
		profile = ProfileDiagnosis
	}
	result, err := d.runtime.Execute(ctx, Request{
		ExecutionID: id, ActorID: parent.ActorID, ScopeID: parent.ScopeID,
		Purpose: parent.Purpose, Profile: profile, ProviderID: parent.ProviderID, ModelName: parent.ModelName, ExpertID: expert.ExpertID, ExpertVersionID: expert.ExpertVersionID,
		Task: task.Objective, Instruction: instruction,
		Input:          map[string]any{"objective": task.Objective, "expected": task.Expected},
		Context:        ContextRequest{ResourceIDs: resourceIDs, Targets: task.registry, DynamicResources: true},
		SkillSelection: &SkillSelectionContext{ResourceIDs: resourceIDs, ObjectKinds: objectKinds, Purpose: parent.Purpose, Question: task.Objective},
		Budget:         budget, OutputSchema: json.RawMessage(investigationOutputSchema),
		EventSink: func(event Event) error {
			if !strings.HasPrefix(event.Type, "tool.") && !strings.HasPrefix(event.Type, "knowledge.") && !strings.HasPrefix(event.Type, "execution.skill.") && event.Type != "assistant.progress" {
				return nil
			}
			payload := map[string]any{"run_id": policy.RunID, "task_ref": task.Ref, "expert": task.Expert, "event_type": event.Type, "detail": event.Payload}
			return parent.EventSink(Event{Type: "investigation.progress", Status: StatusRunning, Payload: payload})
		},
		EvidenceSink: d.evidenceSink, RequireEvidenceStorage: true, EvidenceAccess: parent.EvidenceAccess,
	})
	evidence := result.AssessEvidence(resourceIDs)
	task.EvidenceIDs = evidence.IDs
	for _, e := range result.Evidence {
		if e.Type == "tool" && !slices.Contains(task.Tools, e.Source) {
			task.Tools = append(task.Tools, e.Source)
		}
	}
	d.mu.Lock()
	d.usage = append(d.usage, InvestigationUsage{ExecutionID: id, ToolCallCount: result.ToolCallCount, TotalTokens: result.TotalTokens, Estimated: result.Estimated})
	d.mu.Unlock()
	ShareDelegatedEvidence(ctx, result.Evidence)
	task.Status = string(result.Status)
	if ctx.Err() != nil || result.Status == StatusCancelled {
		task.Status = "cancelled"
	} else if err != nil || result.Status != StatusSucceeded {
		task.Status = "failed"
	}
	if task.Status == "succeeded" {
		decoded, decodeErr := decodeInvestigationResult(result.Output)
		if decodeErr != nil {
			task.Status = "failed"
			task.Result.Unchecked = []string{"investigation returned an invalid evidence report"}
		} else {
			task.Result = decoded
		}
	} else {
		task.Result.Unchecked = investigationFailureReasons(result, err)
		if result.ErrorCode == "evidence_storage" {
			task.Result.Unchecked = append(task.Result.Unchecked, "evidence persistence failed; findings cannot be verified")
		}
	}
	if !evidence.HasResource {
		task.Result.Facts = nil
		task.Result.Unchecked = append(task.Result.Unchecked, "no tool evidence collected; resource state has not been verified")
	}
}
