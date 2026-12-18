package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
	"opsseek/backend/authorization"
)

type hybridSkillPlans struct {
	body string
}

func (p hybridSkillPlans) ResolvePlan(context.Context, string, string, string) (ExecutionPlan, error) {
	return ExecutionPlan{SourceSkillID: "db", SourceVersionID: "explicit-v1", Instruction: "用户指定旧版本"}, nil
}
func (p hybridSkillPlans) ResolveBuiltinPlanVersion(_ context.Context, _, id, v string) (ExecutionPlan, error) {
	if id != "database" || v != "v2" {
		return ExecutionPlan{}, errors.New("unexpected version")
	}
	return ExecutionPlan{SourceSkillID: "db", SourceVersionID: v, Name: id, Instruction: p.body}, nil
}
func (p hybridSkillPlans) ResolveBuiltinSkills(ctx context.Context, _ string, in SkillSelectionContext) ([]BuiltinSkillSummary, []AutomaticSkill, error) {
	catalog := []BuiltinSkillSummary{{ID: "database", VersionID: "v2", Description: "数据库方法", ApplicableObjects: "PostgreSQL"}}
	if f, ok := authorization.ResourceUseFilterFromContext(ctx); ok {
		for _, id := range in.ResourceIDs {
			if !f.Allows("scope", id) {
				return nil, nil, ErrToolDenied
			}
		}
	}
	if !slices.Contains(in.ResourceIDs, "db-resource") {
		return catalog, nil, nil
	}
	return catalog, []AutomaticSkill{{ID: "database", VersionID: "v2"}}, nil
}

func hybridRequest() Request {
	return Request{ActorID: "actor", ScopeID: "scope", Purpose: PurposeDiagnosis, SkillSelection: &SkillSelectionContext{}, Budget: DefaultBudget(), Task: "检查应用", InternalTools: []Tool{ToolFunc{Def: ToolDefinition{Name: "lookup_application", Source: "diagnosis-scope", ReadOnly: true}, Fn: func(context.Context, map[string]any) (ToolResult, error) {
		return ToolResult{Output: "应用关联数据库", SkillContext: &SkillSelectionContext{ResourceIDs: []string{"db-resource"}}}, nil
	}}}}
}
func hybridContext() context.Context {
	return authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"db-resource", "outside-expert"}})
}
func readerOf(t *testing.T, r Request) Tool {
	t.Helper()
	for _, tool := range r.InternalTools {
		if tool.Definition().Name == "read_builtin_skill" {
			return tool
		}
	}
	t.Fatal("reader missing")
	return nil
}
func readArgs() map[string]any {
	return map[string]any{"id": "database", "reason": "新线索指向数据库"}
}
func discoverDatabase(t *testing.T, request Request) {
	t.Helper()
	if _, err := request.InternalTools[0].Invoke(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestHybridSkillReaderAuthorizationBudgetAndDedup(t *testing.T) {
	request := hybridRequest()
	var events []Event
	runtime := New(nil).WithPlanResolver(hybridSkillPlans{body: "按需方法正文"})
	if err := runtime.activateSkills(hybridContext(), &request, func(e Event) error { events = append(events, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(request.Instruction, "按需方法正文") {
		t.Fatal("deferred body eagerly loaded")
	}
	tool := readerOf(t, request)
	for _, args := range []map[string]any{{"id": "user-copy", "reason": "same labels"}, {"id": "database", "reason": "forged facts", "resource_ids": []string{"db-resource"}}, {"id": "database", "reason": "no concrete object"}} {
		if _, err := tool.Invoke(context.Background(), args); err == nil {
			t.Fatalf("unauthorized read accepted: %v", args)
		}
	}
	discoverDatabase(t, request)
	result, err := tool.Invoke(context.Background(), readArgs())
	if err != nil {
		t.Fatal(err)
	}
	if result.Output.(map[string]any)["instructions"] != "按需方法正文" {
		t.Fatalf("body missing: %v", result)
	}
	result, err = tool.Invoke(context.Background(), readArgs())
	if err != nil || result.Output.(map[string]any)["status"] != "already_loaded" {
		t.Fatalf("dedup: %v %v", result, err)
	}
	if len(events) != 1 || events[0].Payload["skill_version_id"] != "v2" {
		t.Fatalf("activation not pinned: %v", events)
	}

	request = hybridRequest()
	request.ResolvedExpert = &Expert{Description: "general expert context"}
	if err = runtime.activateSkills(hybridContext(), &request, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	discoverDatabase(t, request)
	if _, err = readerOf(t, request).Invoke(context.Background(), readArgs()); err != nil {
		t.Fatalf("expert must not narrow caller-selected targets: %v", err)
	}

	request = hybridRequest()
	request.SkillID = "db"
	request.SkillVersionID = "explicit-v1"
	if err = runtime.activateSkills(hybridContext(), &request, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	discoverDatabase(t, request)
	result, err = readerOf(t, request).Invoke(context.Background(), readArgs())
	if err != nil || result.Output.(map[string]any)["version_id"] != "explicit-v1" {
		t.Fatalf("explicit version replaced: %v %v", result, err)
	}

	request = hybridRequest()
	runtime = New(nil).WithPlanResolver(hybridSkillPlans{body: strings.Repeat("x", maxSkillInstructionBytes+1)})
	if err = runtime.activateSkills(hybridContext(), &request, func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	discoverDatabase(t, request)
	if _, err = readerOf(t, request).Invoke(context.Background(), readArgs()); err == nil {
		t.Fatal("dynamic budget bypassed")
	}
}

type skillReadingModel struct {
	body  string
	turns int
}

func (*skillReadingModel) Capabilities() model.Capabilities { return model.Capabilities{} }

func (*skillReadingModel) Name() string { return "skill-reader-test" }
func (m *skillReadingModel) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		m.turns++
		if m.turns == 1 {
			yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: "scope-1", Name: "lookup_application", Args: map[string]any{}}}}}}, nil)
			return
		}
		if m.turns == 2 {
			yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: "read-1", Name: "read_builtin_skill", Args: readArgs()}}}}}, nil)
			return
		}
		found := false
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				if p.FunctionResponse != nil && strings.Contains(fmt.Sprint(p.FunctionResponse.Response), m.body) {
					found = true
				}
			}
		}
		if !found {
			yield(nil, errors.New("skill body lost between model turns"))
			return
		}
		yield(&model.LLMResponse{Content: genai.NewContentFromText("已按补充方法分析", genai.RoleModel)}, nil)
	}
}

func TestAgentCanReadFullSkillAndContinue(t *testing.T) {
	body := strings.Repeat("完整技能正文", 1500)
	m := &skillReadingModel{body: body}
	runner := NewAgentRunner(func(context.Context, string, string, string, Purpose) (ModelBuildResult, error) {
		return ModelBuildResult{Client: m, Capabilities: []string{"text", "tool_calling"}}, nil
	})
	runtime := New(runner).WithPlanResolver(hybridSkillPlans{body: body})
	result, err := runtime.Execute(hybridContext(), hybridRequest())
	if err != nil || result.Output != "已按补充方法分析" {
		t.Fatalf("dynamic execution: %v %v", result, err)
	}
}

func TestSkillReaderConcurrentReadsAndAuditFailure(t *testing.T) {
	runtime := New(nil).WithPlanResolver(hybridSkillPlans{body: "正文"})
	request := hybridRequest()
	var activated atomic.Int32
	if err := runtime.activateSkills(hybridContext(), &request, func(Event) error { activated.Add(1); return nil }); err != nil {
		t.Fatal(err)
	}
	discoverDatabase(t, request)
	tool := readerOf(t, request)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := tool.Invoke(context.Background(), readArgs()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if activated.Load() != 1 {
		t.Fatalf("duplicate activation: %d", activated.Load())
	}
	request = hybridRequest()
	if err := runtime.activateSkills(hybridContext(), &request, func(Event) error { return errors.New("audit unavailable") }); err != nil {
		t.Fatal(err)
	}
	discoverDatabase(t, request)
	if _, err := readerOf(t, request).Invoke(context.Background(), readArgs()); err == nil || !strings.Contains(err.Error(), "audit unavailable") {
		t.Fatalf("audit failure ignored: %v", err)
	}
}

func TestSkillReaderKeepsResourcePermissionsAndSharedBudget(t *testing.T) {
	for _, scenario := range []string{"forbidden", "preloaded-budget"} {
		t.Run(scenario, func(t *testing.T) {
			request := hybridRequest()
			ctx := hybridContext()
			used := 0
			if scenario == "forbidden" {
				ctx = authorization.WithResourceUseFilter(context.Background(), authorization.ResourceFilter{ResourceIDs: []string{"other"}})
			} else {
				used = maxSkillInstructionBytes - 1
			}
			runtime := New(nil).WithPlanResolver(hybridSkillPlans{body: "正文"})
			catalog, _, _ := (hybridSkillPlans{}).ResolveBuiltinSkills(ctx, "scope", SkillSelectionContext{})
			if err := runtime.attachSkillReader(ctx, &request, catalog, nil, used, func(Event) error { return nil }); err != nil {
				t.Fatal(err)
			}
			discoverDatabase(t, request)
			if _, err := readerOf(t, request).Invoke(context.Background(), readArgs()); err == nil {
				t.Fatal("permission or shared budget bypassed")
			}
		})
	}
}
