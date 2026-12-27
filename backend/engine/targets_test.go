package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"opsseek/backend/authorization"
)

func TestDynamicTargetsPreserveBindingsAcrossDiscoveryAndPages(t *testing.T) {
	repo := ContextResource{ID: "private-repo", Name: "opsseek", Kind: "Repository", Application: "A", Binding: map[string]any{"branch": "main", "resource_id": "private-repo", "password": "private-value"}}
	items := map[string]ContextResource{repo.ID: repo}
	bindings := BindingOptions{}
	bindings.Add(repo.ID, repo.Binding, repo.Application)
	req := Request{Context: ContextRequest{ResourceIDs: []string{repo.ID}, BindingOptions: bindings, DynamicResources: true}, InternalTools: []Tool{ToolFunc{Def: ToolDefinition{Source: "diagnosis-scope"}}}}
	runtime := Runtime{resolver: NewResourceContextResolver(fakeContextResourceReader{resources: items})}
	cleanup, err := runtime.setupDynamicContext(t.Context(), &req)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	prompt, err := executionPrompt(req)
	if err != nil || strings.Contains(prompt, "private-") || !strings.Contains(prompt, `"targets":["target_1"]`) || !strings.Contains(prompt, `"branch":"main"`) {
		t.Fatalf("unexpected prompt %s, %v", prompt, err)
	}
	second := repo
	second.Application = "B"
	release := repo
	release.Binding = map[string]any{"branch": "release"}
	discovery := []ContextResource{repo, second, release, {ID: repo.ID}, {ID: "off", Status: "disabled"}}
	for i := 0; i < 15; i++ {
		item := ContextResource{ID: fmt.Sprintf("private-%d", i), Name: fmt.Sprintf("db-%d", i)}
		items[item.ID] = item
		discovery = append(discovery, item)
	}
	for range 2 {
		result := req.Context.registerResources(discovery)
		if len(result["targets"].([]string)) != 16 {
			t.Fatal(result)
		}
		data, _ := json.Marshal(result)
		if strings.Contains(string(data), "private-") || !strings.Contains(string(data), `"applications":["A","B"]`) {
			t.Fatalf("discovery %s", data)
		}
	}
	registry := req.Context.Targets
	list := req.InternalTools[1]
	for _, offset := range []int{0, 16} {
		response, err := list.Invoke(t.Context(), map[string]any{"offset": float64(offset)})
		if err != nil {
			t.Fatal(err)
		}
		page := response.Output.(map[string]any)
		if page["total"] != 17 || offset == 0 && page["next_offset"] != 16 || offset == 16 && !slices.Equal(page["targets"].([]string), []string{"target_17"}) {
			t.Fatal(page)
		}
	}
	child, err := registry.Subset([]string{"target_17", "target_2", "target_1"})
	if err != nil || !slices.Equal(child.ResourceIDs(), []string{"private-14", repo.ID}) {
		t.Fatalf("subset %v %v", child, err)
	}
	target, err := child.lookup("target_2")
	if err != nil || target.Locator["branch"] != "release" {
		t.Fatalf("wrong branch %+v, %v", target, err)
	}
	for _, keys := range [][]string{nil, {"target_1", "target_1"}} {
		if _, err := registry.Subset(keys); !errors.Is(err, ErrToolInvalid) {
			t.Fatalf("accepted %v", keys)
		}
	}
}

func TestTargetHintsAndApplicationReadRespectAccess(t *testing.T) {
	c := newExecutionCoverage()
	registry := NewTargetRegistry()
	app := TargetBinding{Applications: []string{"Orders"}}
	target := registry.register("repo", app, c, false)
	unrelated := registry.register("db", TargetBinding{}, c, false)
	c.observe(ToolObservation{Target: unrelated.key, ResourceID: "db", Status: StatusSucceeded, EvidenceID: "other"})
	req := Request{AllowedTools: []string{"list", "search", "write"}, ResolvedExpert: &Expert{AllowedTools: []string{"list", "read", "write"}}}
	req.Context = ContextRequest{InvestigateApplication: true, coverage: c, ToolCatalog: func(string) []ToolDefinition {
		return []ToolDefinition{
			{Name: "list", ReadOnly: true, ShortDescription: "目录"},
			{Name: "search", ReadOnly: true, ShortDescription: "搜索"},
			{Name: "read", ReadOnly: true, ShortDescription: "文件"},
			{Name: "write", ShortDescription: "写入"},
		}
	}}
	item := ContextResource{ID: "repo", Kind: "Repository"}
	summary := func() string {
		page := req.targetSummary([]executionTarget{target}, []ContextResource{item})
		data, _ := json.Marshal(page)
		return string(data)
	}
	if got := summary(); !strings.Contains(got, `"capability_hints":["目录"]`) || !c.needsApplicationRead(registry) {
		t.Fatalf("unexpected read permissions: %s", got)
	}
	for _, reason := range []string{"disabled", "kind", "tools", "loaded without tools"} {
		switch reason {
		case "disabled":
			item.Status = "disabled"
		case "kind":
			item.Status = ""
			req.Context.RestrictKinds = true
		case "tools":
			req.Context.RestrictKinds = false
			req.AllowedTools = []string{"search"}
		case "loaded without tools":
			c.loaded(target.key, false)
			req.AllowedTools = nil
		}
		if got := summary(); c.needsApplicationRead(registry) || (reason != "loaded without tools" && strings.Contains(got, "capability_hints")) {
			t.Fatalf("%s: %s", reason, got)
		}
	}
	c.loaded(target.key, true)
	if !c.needsApplicationRead(registry) {
		t.Fatal("loading alone should not count as an observation")
	}
	other := registry.register("host", app, c, false)
	c.setCandidate(other.key, true)
	lifecycle := executionLifecycle{request: &Request{Context: ContextRequest{TrackTargetStates: true, coverage: c}}}
	lifecycle.addDelegatedEvidence([]EvidenceReference{{ID: "delegated", Type: "tool", ResourceID: "repo", Target: target.key, Status: StatusSucceeded}})
	if c.needsApplicationRead(registry) {
		t.Fatal("delegated read should satisfy the application inquiry")
	}
}

func TestLargeTargetPagePreservesSelectionAndReadback(t *testing.T) {
	items := []ContextResource{{ID: "a", Name: "first"}, {ID: "b", Name: "second"}}
	targets := []executionTarget{{resourceID: "a", key: "target_1", TargetBinding: TargetBinding{Applications: []string{strings.Repeat("large", 3000)}}}, {resourceID: "b", key: "target_2"}}
	page := (&Request{}).targetSummary(targets, items)
	if !slices.Equal(page["targets"].([]string), []string{"target_1"}) {
		t.Fatal("page must stop at first oversized item")
	}
	page["next_offset"] = 1
	state := newExecutionState()
	output := boundedToolOutput(state, page).(map[string]any)
	if output["next_offset"] != 1 || output["targets"].([]string)[0] != "target_1" || output["read_tool"] != "read_observation" {
		t.Fatal("lost selection or paging")
	}
	full, ok := state.read(observationReference(output), 0, 20000)
	if !ok || !strings.Contains(full.(map[string]any)["content"].(string), "largelarge") {
		t.Fatal("missing details")
	}
	state = newExecutionState()
	state.observationBytes = maxObservationStoreBytes
	if boundedToolOutput(state, page).(map[string]any)["read_tool"] != nil {
		t.Fatal("advertised unavailable observation")
	}
}

func TestTargetLoadDistinguishesValidationAvailabilityAndAccess(t *testing.T) {
	item := ContextResource{ID: "repo", ScopeID: "scope", Status: "disabled"}
	tooling := NewContextTooling(fakeContextResourceReader{resources: map[string]ContextResource{item.ID: item}})
	runtime := Runtime{resolver: tooling.Resolver}
	req := Request{Context: ContextRequest{ResourceIDs: []string{item.ID}, DynamicResources: true, TrackTargetStates: true}}
	cleanup, err := runtime.setupDynamicContext(t.Context(), &req)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	load := req.InternalTools[1]
	for _, args := range []map[string]any{nil, {"targets": "target_1"}, {"targets": []any{}}, {"targets": []any{2}}, {"targets": []string{"target_1", "target_2"}}, {"targets": []string{"target_1"}, "binding": 2}} {
		if _, err := load.Invoke(t.Context(), args); !errors.Is(err, ErrToolInvalid) {
			t.Fatalf("accepted %+v: %v", args, err)
		}
	}
	if _, err := load.Invoke(t.Context(), map[string]any{"targets": []string{"target_9"}}); !errors.Is(err, ErrUnknownTarget) {
		t.Fatalf("unexpected error %v", err)
	}
	args := map[string]any{"targets": []any{"target_1"}}
	denied := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ResourceIDs: []string{"other"}})
	if _, err := load.Invoke(denied, args); !errors.Is(err, ErrToolDenied) {
		t.Fatalf("denied %v", err)
	}
	if _, err := load.Invoke(t.Context(), args); !errors.Is(err, ErrTargetDisabled) {
		t.Fatalf("disabled %v", err)
	}
	if state := req.Context.coverage.snapshot(false, false)[0]; state.ErrorCode != "target_disabled" {
		t.Fatalf("coverage %+v", state)
	}
}
