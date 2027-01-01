package diagnosis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	appdomain "opsseek/backend/application"
	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/pagination"
	"opsseek/backend/resource"
)

func TestServiceStartRequiresAuthorizedSameScopeTarget(t *testing.T) {
	store := &memoryStore{}
	resources := fakeResources{items: map[string]resource.Resource{
		"target-1": {ID: "target-1", ScopeID: "scope-1"},
		"target-2": {ID: "target-2", ScopeID: "scope-2"},
	}}
	service := NewService(store, resources, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"target-1"}})
	item, err := service.Start(ctx, StartInput{ScopeID: "scope-1", ActorUserID: "actor-1", Question: "inspect", TargetResourceIDs: []string{"target-1", "target-1"}})
	if err != nil || item.ID == "" || len(store.started.TargetResourceIDs) != 1 {
		t.Fatalf("Start() = %#v, %v", item, err)
	}
	if _, err := service.Start(ctx, StartInput{ScopeID: "scope-1", ActorUserID: "actor-1", Question: "inspect", TargetResourceIDs: []string{"target-2"}}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("cross-scope target error = %v", err)
	}
}

func TestServiceStartRejectsExpertAndExpertGroupTogether(t *testing.T) {
	service := NewService(&memoryStore{}, fakeResources{}, nil)
	_, err := service.Start(context.Background(), StartInput{
		ScopeID: "scope-1", ActorUserID: "actor-1", Question: "inspect",
		ExpertID: "expert-1", ExpertGroupID: "group-1",
	})
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected mutually exclusive expert selection error, got %v", err)
	}
}

func TestServiceStartAllowsAuthorizedCrossScopeTarget(t *testing.T) {
	store := &memoryStore{}
	resources := fakeResources{items: map[string]resource.Resource{
		"team-target": {ID: "team-target", ScopeID: "team-scope"},
	}}
	service := NewService(store, resources, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"project-scope", "team-scope"}})
	if _, err := service.Start(ctx, StartInput{ScopeID: "project-scope", ActorUserID: "actor-1", Question: "inspect", TargetResourceIDs: []string{"team-target"}}); err != nil {
		t.Fatalf("Start() with authorized team target error = %v", err)
	}
}

func TestServiceStartUsesResourceUsePermissionForTargets(t *testing.T) {
	store := &memoryStore{}
	resources := fakeResources{items: map[string]resource.Resource{
		"team-target": {ID: "team-target", ScopeID: "team-scope"},
	}}
	service := NewService(store, resources, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"project-scope"}})
	ctx = authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ScopeIDs: []string{"team-scope"}})
	if _, err := service.Start(ctx, StartInput{ScopeID: "project-scope", ActorUserID: "actor-1", Question: "inspect", TargetResourceIDs: []string{"team-target"}}); err != nil {
		t.Fatalf("Start() with resource-use-authorized target error = %v", err)
	}
}

func TestServiceStartAllowsProjectApplicationInAuthorizedTeamSession(t *testing.T) {
	store := &memoryStore{}
	resources := fakeResources{items: map[string]resource.Resource{
		"project-runtime": {ID: "project-runtime", ScopeID: "project-scope"},
	}}
	applications := fakeApplications{
		item:    appdomain.Application{ID: "app-1", ProjectScopeID: "project-scope", Status: "active"},
		context: appdomain.DiagnosticContext{Resources: []appdomain.DiagnosticResource{{ID: "project-runtime"}}},
	}
	service := NewService(store, resources, applications)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"team-scope", "project-scope"}})
	ctx = authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ScopeIDs: []string{"team-scope", "project-scope"}})
	if _, err := service.Start(ctx, StartInput{ScopeID: "team-scope", ActorUserID: "actor-1", ApplicationIDs: []string{"app-1"}, Question: "inspect"}); err != nil {
		t.Fatalf("Start() with project application in team session error = %v", err)
	}
	if got := store.started.TargetResourceIDs; len(got) != 1 || got[0] != "project-runtime" {
		t.Fatalf("session targets = %v, want project runtime resource", got)
	}
}

func TestServiceAddTargetAllowsAuthorizedCrossScopeResourceButRequiresSessionScope(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "project-scope", ActorUserID: testActor("actor-1"), Status: StatusQueued}}
	resources := fakeResources{items: map[string]resource.Resource{
		"team-target": {ID: "team-target", ScopeID: "team-scope"},
	}}
	service := NewService(store, resources, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "actor-1", ScopeIDs: []string{"project-scope", "team-scope"}})
	if _, err := service.AddTarget(ctx, "session-1", "team-target"); err != nil {
		t.Fatalf("AddTarget() with authorized team target error = %v", err)
	}
	unauthorizedSession := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "actor-1", ScopeIDs: []string{"team-scope"}})
	if _, err := service.AddTarget(unauthorizedSession, "session-1", "team-target"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("AddTarget() without session-scope permission error = %v, want ErrForbidden", err)
	}
}

func TestServiceAskReopensCompletedSession(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("actor-1"), Status: StatusSucceeded}}
	service := NewService(store, fakeResources{}, nil)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	message, err := service.AskMessage(ctx, "session-1", AppendMessageInput{Content: "continue"})
	if err != nil || !store.reopened || message.Role != "user" || message.Content != "continue" {
		t.Fatalf("Ask() = %#v, %v; reopened=%v", message, err, store.reopened)
	}
}

func TestServiceAskRequiresResourceUseForExistingTargets(t *testing.T) {
	store := &memoryStore{
		session: Session{ID: "session-1", ScopeID: "scope-1", Status: StatusSucceeded},
		targets: []Target{{SessionID: "session-1", ResourceID: "resource-1"}},
	}
	service := NewService(store, fakeResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1"},
	}}, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{ScopeIDs: []string{"scope-1"}})
	ctx = authorization.WithResourceUseFilter(ctx, authorization.ResourceFilter{ScopeIDs: []string{"scope-2"}})
	if _, err := service.AskMessage(ctx, "session-1", AppendMessageInput{Content: "continue"}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("Ask() without resource use error = %v, want ErrForbidden", err)
	}
}

type composerResolver struct{ executionResolver }

func (composerResolver) ResolvePlan(_ context.Context, scope, id, version string) (engine.ExecutionPlan, error) {
	if scope != "scope-1" || id != "skill-1" || version != "" {
		return engine.ExecutionPlan{}, authorization.ErrForbidden
	}
	return engine.ExecutionPlan{SourceSkillID: id, SourceVersionID: "skill-version-2"}, nil
}
func (composerResolver) Resolve(context.Context, string, string) (engine.Expert, error) {
	return engine.Expert{ExpertID: "expert-1", ExpertVersionID: "current"}, nil
}

func TestServiceAskMessagePersistsComposerMetadata(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("actor-1"), Status: StatusSucceeded}}
	service := NewService(store, fakeResources{}, nil).WithCapabilities(composerResolver{}, composerResolver{})
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	input := AppendMessageInput{
		Content:     "investigate",
		SkillID:     "skill-1",
		ExpertID:    "expert-1",
		Links:       []string{"https://example.test/runbook"},
		Attachments: []Attachment{{Name: "app.log", MediaType: "text/plain", Content: "failed to connect"}},
	}
	message, err := service.AskMessage(ctx, "session-1", input)
	if err != nil || message.Content != input.Content || store.appended.SkillID != input.SkillID || store.appended.ExpertID != input.ExpertID || len(store.appended.Links) != 1 || len(store.appended.Attachments) != 1 {
		t.Fatalf("AskMessage() = %#v, %v; stored=%#v", message, err, store.appended)
	}
	input.SkillID = "skill-out-of-scope"
	if _, err := service.AskMessage(ctx, "session-1", input); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("scope mismatch error: %v", err)
	}
}

func TestServiceAskRejectsUnavailableSessionModel(t *testing.T) {
	store := &memoryStore{session: Session{
		ID:          "session-1",
		ScopeID:     "scope-1",
		ActorUserID: testActor("actor-1"),
		Status:      StatusSucceeded,
		ProviderID:  "provider-1",
		ModelName:   "removed-model",
	}}
	service := NewService(store, fakeResources{}, nil).WithModelValidation(
		func(context.Context, string, string, string) error {
			return errors.New("model is unavailable")
		},
	)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{
		SubjectID: "actor-1",
		ScopeIDs:  []string{"scope-1"},
	})
	if _, err := service.AskMessage(ctx, "session-1", AppendMessageInput{Content: "continue"}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("Ask() error = %v, want unavailable model error", err)
	}
	if store.appended.Content != "" {
		t.Fatal("unavailable model queued a message")
	}
}

func TestServiceAddTargetKeepsCompletedSession(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("actor-1"), Status: StatusSucceeded}}
	resources := fakeResources{items: map[string]resource.Resource{
		"host-1": {ID: "host-1", ScopeID: "scope-1"},
	}}
	service := NewService(store, resources, nil)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	if _, err := service.AddTarget(ctx, "session-1", "host-1"); err != nil || store.reopened {
		t.Fatalf("AddTarget() = %v; reopened=%v", err, store.reopened)
	}
}

func TestServiceReplaceTargetsValidatesAndReplacesAtomically(t *testing.T) {
	store := &memoryStore{
		session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("actor-1"), Status: StatusQueued},
		targets: []Target{{SessionID: "session-1", ResourceID: "old"}},
	}
	service := NewService(store, fakeResources{items: map[string]resource.Resource{
		"new-1": {ID: "new-1", ScopeID: "scope-1"},
		"new-2": {ID: "new-2", ScopeID: "scope-1"},
	}}, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	items, err := service.ReplaceTargets(ctx, "session-1", []string{"new-1", "new-1", "new-2"}, nil)
	if err != nil || len(items) != 2 || len(store.targets) != 2 {
		t.Fatalf("ReplaceTargets() = %#v, %v; stored=%#v", items, err, store.targets)
	}
	if _, err := service.ReplaceTargets(ctx, "session-1", []string{"hidden"}, nil); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("unauthorized replacement error = %v, want ErrForbidden", err)
	}
}

func TestSessionSelectionRespectsExplicitResourceChanges(t *testing.T) {
	store := &memoryStore{}
	service := NewService(store, fakeResources{items: map[string]resource.Resource{"repo": {ID: "repo", ScopeID: "scope-1"}}}, fakeApplications{
		item:    appdomain.Application{ProjectScopeID: "scope-1", Status: "active"},
		context: appdomain.DiagnosticContext{Resources: []appdomain.DiagnosticResource{{ID: "repo"}}},
	})
	ctx := authorization.WithResourceFilter(t.Context(), authorization.ResourceFilter{SubjectID: "actor", ScopeIDs: []string{"scope-1"}})
	if _, err := service.Start(ctx, StartInput{ScopeID: "scope-1", ActorUserID: "actor", ApplicationIDs: []string{"app"}, TargetResourceIDs: []string{}, Question: "hello"}); err != nil || len(store.started.TargetResourceIDs) != 0 {
		t.Fatalf("explicitly cleared resource returned: %v %v", store.started.TargetResourceIDs, err)
	}
	if _, err := service.ReplaceTargets(ctx, "session-1", []string{"repo"}, []string{"other"}); err != nil || !strings.Contains(string(store.session.ApplicationContext), `"id":"other"`) {
		t.Fatalf("selection=%s %v", store.session.ApplicationContext, err)
	}
	if _, err := service.ReplaceTargets(ctx, "session-1", []string{"hidden"}, []string{}); !errors.Is(err, authorization.ErrForbidden) || len(store.session.ApplicationIDs) != 1 || len(store.targets) != 1 {
		t.Fatalf("rejected update changed selection: %v", err)
	}
	if _, err := service.ReplaceTargets(ctx, "session-1", []string{}, []string{}); err != nil || string(store.session.ApplicationContext) != "{}" || len(store.targets) != 0 {
		t.Fatalf("clearing selection: %v", err)
	}
}

func TestServiceKeepsPrivateSessionsWithTheirCreator(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("owner-1"), Status: StatusSucceeded}}
	service := NewService(store, fakeResources{}, nil)
	other := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "other-1", ScopeIDs: []string{"scope-1"}})
	if _, err := service.Get(other, "session-1", 0); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("private session Get() error = %v, want ErrForbidden", err)
	}
	if err := service.Delete(other, "session-1"); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("private session Delete() error = %v, want ErrForbidden", err)
	}

	owner := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "owner-1", ScopeIDs: []string{"scope-1"}})
	updated, err := service.SetScopeShared(owner, "session-1", true)
	if err != nil || !updated.ScopeShared {
		t.Fatalf("SetScopeShared() = %#v, %v", updated, err)
	}
	if _, err := service.Get(other, "session-1", 0); err != nil {
		t.Fatalf("shared session Get() error = %v", err)
	}
	if _, err := service.AskMessage(other, "session-1", AppendMessageInput{Content: "continue"}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("shared session Ask() error = %v, want ErrForbidden", err)
	}
	if _, err := service.SetScopeShared(other, "session-1", false); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("shared session SetScopeShared() error = %v, want ErrForbidden", err)
	}
}

func TestServiceSharedSnapshotRequiresResourceReadForTargets(t *testing.T) {
	store := &memoryStore{
		session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("owner-1"), ScopeShared: true, Status: StatusSucceeded},
		targets: []Target{{SessionID: "session-1", ResourceID: "resource-1"}},
	}
	service := NewService(store, fakeResources{items: map[string]resource.Resource{
		"resource-1": {ID: "resource-1", ScopeID: "scope-1"},
	}}, nil)
	noRead := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "reader-1", ScopeIDs: []string{"scope-1"}})
	noRead = authorization.WithResourceUseFilter(noRead, authorization.ResourceFilter{SubjectID: "reader-1"})
	noRead = authorization.WithResourceReadFilter(noRead, authorization.ResourceFilter{SubjectID: "reader-1"})
	if _, err := service.Get(noRead, "session-1", 0); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("shared snapshot without resource read error = %v, want ErrForbidden", err)
	}
	read := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "reader-1", ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{"resource-1"}})
	read = authorization.WithResourceUseFilter(read, authorization.ResourceFilter{SubjectID: "reader-1"})
	read = authorization.WithResourceReadFilter(read, authorization.ResourceFilter{SubjectID: "reader-1", ResourceIDs: []string{"resource-1"}})
	if _, err := service.Get(read, "session-1", 0); err != nil {
		t.Fatalf("shared snapshot with resource read error = %v", err)
	}
}

func TestServiceFilterEvidenceKeepsUnscopedEvidenceAndRemovesHiddenSources(t *testing.T) {
	visibleID := "resource-visible"
	hiddenID := "resource-hidden"
	service := NewService(&memoryStore{}, fakeResources{items: map[string]resource.Resource{
		visibleID: {ID: visibleID, ScopeID: "scope-1"},
		hiddenID:  {ID: hiddenID, ScopeID: "scope-2"},
	}}, nil)
	ctx := authorization.WithResourceReadFilter(context.Background(), authorization.ResourceFilter{
		SubjectID: "reader-1", ScopeIDs: []string{"scope-1"}, ResourceIDs: []string{visibleID},
	})
	withSource := func(id string) Evidence { return Evidence{ID: id, SourceResourceID: &id} }
	items, err := service.filterEvidence(ctx, []Evidence{
		{ID: "scope-evidence"},
		withSource(visibleID),
		withSource(hiddenID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "scope-evidence" || items[1].ID != visibleID {
		t.Fatalf("filtered evidence = %#v", items)
	}
}

func TestServiceListsSessionsForCurrentActor(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("owner-1")}}
	service := NewService(store, fakeResources{}, nil)
	ctx := authorization.WithResourceFilter(context.Background(), authorization.ResourceFilter{SubjectID: "owner-1", ScopeIDs: []string{"scope-1"}})
	if _, err := service.List(ctx, "scope-1", 50, nil); err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if store.listActor != "owner-1" {
		t.Fatalf("List actor = %q, want owner-1", store.listActor)
	}
}

func TestServiceStartAddsApplicationContextResources(t *testing.T) {
	store := &memoryStore{}
	resources := &countingFakeResources{fakeResources: fakeResources{items: map[string]resource.Resource{
		"runtime-1":  {ID: "runtime-1", ScopeID: "scope-1"},
		"database-1": {ID: "database-1", ScopeID: "scope-1"},
		"explicit-1": {ID: "explicit-1", ScopeID: "scope-1"},
	}}}
	applications := fakeApplications{
		item: appdomain.Application{ID: "app-1", ProjectScopeID: "scope-1", Status: "active"},

		context: appdomain.DiagnosticContext{
			Application:  appdomain.DiagnosticApplication{ID: "app-1", Name: "Orders"},
			Resources:    []appdomain.DiagnosticResource{{ID: "runtime-1"}, {ID: "database-1", Type: "数据库", Relation: "association", Binding: map[string]any{"database": "orders"}}},
			Dependencies: []appdomain.DiagnosticApplicationReference{{ID: "linked-app", Type: "应用", Name: "Payments"}},
		},
	}
	service := NewService(store, resources, applications)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{ScopeIDs: []string{"scope-1"}})
	if _, err := service.Start(ctx, StartInput{ScopeID: "scope-1", ActorUserID: "actor-1", ApplicationIDs: []string{"app-1", "app-2"}, Question: "inspect"}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if resources.metadataCalls != 1 {
		t.Fatalf("application resource metadata queries = %d, want one batch", resources.metadataCalls)
	}
	want := []string{"runtime-1", "database-1"}
	if len(store.started.TargetResourceIDs) != len(want) {
		t.Fatalf("context resources = %v, want %v", store.started.TargetResourceIDs, want)
	}
	if len(store.started.ApplicationIDs) != 2 || store.started.ApplicationIDs[0] != "app-1" {
		t.Fatalf("stored application ids = %v", store.started.ApplicationIDs)
	}
	for index, id := range want {
		if store.started.TargetResourceIDs[index] != id {
			t.Fatalf("context resources = %v, want %v", store.started.TargetResourceIDs, want)
		}
	}
	var snapshot struct {
		Applications []appdomain.DiagnosticContext `json:"applications"`
	}
	if err := json.Unmarshal(store.started.ApplicationContext, &snapshot); err != nil {
		t.Fatalf("application context snapshot is not JSON: %v", err)
	}
	if len(snapshot.Applications) != 2 || snapshot.Applications[0].Application.Name != "Orders" || snapshot.Applications[1].Application.ID != "app-2" || len(snapshot.Applications[0].Resources) != 2 || snapshot.Applications[0].Resources[1].Type != "数据库" || snapshot.Applications[0].Resources[1].Binding["database"] != "orders" || snapshot.Applications[0].Dependencies[0].Type != "应用" {
		t.Fatalf("application context snapshot = %#v", snapshot)
	}
}

func TestExecutionSelectionChecksLinkedResourcesAfterQueueing(t *testing.T) {
	service := Service{resources: fakeResources{items: map[string]resource.Resource{"db": {ID: "db", ScopeID: "team"}}}, applications: fakeApplications{item: appdomain.Application{ID: "app", ProjectScopeID: "project"}}}
	session := Session{ApplicationIDs: []string{"app"}, ApplicationContext: json.RawMessage(`{"applications":[{"application":{"id":"app"},"resources":[{"id":"db"}]}]}`)}
	allowed := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ScopeIDs: []string{"team"}})
	if err := service.checkExecutionSelection(allowed, session, nil); err != nil {
		t.Fatal(err)
	}
	denied := authorization.WithResourceUseFilter(t.Context(), authorization.ResourceFilter{ScopeIDs: []string{"project"}})
	if err := service.checkExecutionSelection(denied, session, nil); err != authorization.ErrForbidden {
		t.Fatalf("revoked resource: %v", err)
	}
}

type fakeResources struct{ items map[string]resource.Resource }

type countingFakeResources struct {
	fakeResources
	metadataCalls int
}

func (f *countingFakeResources) GetMetadataMany(ctx context.Context, ids []string) ([]resource.Resource, error) {
	f.metadataCalls++
	return f.fakeResources.GetMetadataMany(ctx, ids)
}

func (f fakeResources) Get(_ context.Context, id string) (resource.Resource, error) {
	item, ok := f.items[id]
	if !ok {
		return resource.Resource{}, resource.ErrNotFound
	}
	return item, nil
}

func (f fakeResources) GetMetadataMany(_ context.Context, ids []string) ([]resource.Resource, error) {
	items := make([]resource.Resource, 0, len(ids))
	for _, id := range ids {
		if item, ok := f.items[id]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

type fakeApplications struct {
	item    appdomain.Application
	context appdomain.DiagnosticContext
}

func (f fakeApplications) GetMetadataMany(_ context.Context, ids []string) ([]appdomain.Application, error) {
	items := make([]appdomain.Application, len(ids))
	for i, id := range ids {
		items[i] = f.item
		items[i].ID = id
	}
	return items, nil
}
func (f fakeApplications) DiagnosticContexts(_ context.Context, ids []string) ([]appdomain.DiagnosticContext, error) {
	items := make([]appdomain.DiagnosticContext, len(ids))
	for i, id := range ids {
		items[i] = f.context
		items[i].Application.ID = id
		items[i].Application.Status = f.item.Status
		items[i].Project.ScopeID = f.item.ProjectScopeID
	}
	return items, nil
}

type memoryStore struct {
	session   Session
	started   StartInput
	appended  AppendMessageInput
	reopened  bool
	targets   []Target
	listActor string
}

func testActor(id string) *string { return &id }

func (m *memoryStore) Start(_ context.Context, input StartInput) (Session, error) {
	m.started = input
	m.session = Session{ID: "session-1", ScopeID: input.ScopeID, ActorUserID: testActor(input.ActorUserID), ScopeShared: input.ScopeShared, Status: StatusQueued}
	return m.session, nil
}
func (m *memoryStore) Get(context.Context, string) (Session, error) { return m.session, nil }
func (m *memoryStore) List(_ context.Context, _ string, actorID string, _ int, _ *pagination.Position) ([]Session, error) {
	m.listActor = actorID
	return []Session{m.session}, nil
}
func (m *memoryStore) SetScopeShared(_ context.Context, _ string, shared bool) (Session, error) {
	m.session.ScopeShared = shared
	return m.session, nil
}
func (m *memoryStore) SetCollaboration(_ context.Context, _ string, value int) (Session, error) {
	m.session.Collaboration = value
	return m.session, nil
}
func (*memoryStore) Delete(context.Context, string) error                      { return nil }
func (m *memoryStore) Targets(context.Context, string) ([]Target, error)       { return m.targets, nil }
func (*memoryStore) AddTarget(context.Context, string, string) (Target, error) { return Target{}, nil }
func (*memoryStore) RemoveTarget(context.Context, string, string) error        { return nil }
func (m *memoryStore) ReplaceTargets(_ context.Context, sessionID string, resourceIDs, applicationIDs []string, snapshot json.RawMessage) ([]Target, error) {
	if applicationIDs != nil {
		m.session.ApplicationIDs, m.session.ApplicationContext = applicationIDs, snapshot
	}
	m.targets = make([]Target, 0, len(resourceIDs))
	for _, resourceID := range resourceIDs {
		m.targets = append(m.targets, Target{SessionID: sessionID, ResourceID: resourceID})
	}
	return m.targets, nil
}
func (*memoryStore) Messages(context.Context, string, int) ([]Message, error) { return nil, nil }
func (m *memoryStore) AppendMessage(_ context.Context, id string, input AppendMessageInput) (Message, error) {
	m.appended = input
	if input.Role == "user" && terminalDiagnosisStatus(m.session.Status) {
		_, _ = m.Reopen(context.Background(), id)
	}
	return Message{ID: "message-1", SessionID: id, Role: input.Role, Content: input.Content, CreatedAt: time.Now()}, nil
}
func (*memoryStore) PinMessageExecutionVersions(context.Context, string, string, ExecutionVersions) (Message, error) {
	return Message{}, nil
}
func (*memoryStore) AppendEvent(context.Context, string, CreateEventInput) (Event, error) {
	return Event{}, nil
}
func (*memoryStore) SaveEvidence(context.Context, string, CreateEvidenceInput) (Evidence, error) {
	return Evidence{}, nil
}
func (*memoryStore) Evidence(context.Context, string, string) ([]Evidence, error) { return nil, nil }
func (*memoryStore) EvidencePage(context.Context, string, int, *pagination.Position) ([]Evidence, bool, *pagination.Position, error) {
	return []Evidence{}, false, nil, nil
}
func (*memoryStore) RecentEvidence(context.Context, string, []string, string) ([]Evidence, error) {
	return nil, nil
}
func (*memoryStore) EvidenceForRun(context.Context, string, string) ([]Evidence, error) {
	return nil, nil
}
func (*memoryStore) RecentEvents(context.Context, string, string, int, int) ([]Event, error) {
	return nil, nil
}
func (*memoryStore) Runs(context.Context, string) ([]Run, error)                 { return nil, nil }
func (*memoryStore) CausalChains(context.Context, string) ([]CausalChain, error) { return nil, nil }
func (*memoryStore) Report(context.Context, string) (Report, error)              { return Report{}, ErrNotFound }
func (m *memoryStore) SetStatus(context.Context, string, Status) error {
	return nil
}
func (*memoryStore) ClaimRunLease(context.Context, string, string, time.Duration) (Session, bool, error) {
	return Session{}, false, nil
}
func (*memoryStore) HeartbeatRun(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}
func (*memoryStore) ReleaseRunLease(context.Context, string, string) error { return nil }
func (m *memoryStore) Reopen(context.Context, string) (Session, error) {
	m.reopened = true
	m.session.Status = StatusQueued
	return m.session, nil
}
func (*memoryStore) Finish(context.Context, string, Completion) error { return nil }
func TestInvalidFollowUpDoesNotReopenSession(t *testing.T) {
	store := &memoryStore{session: Session{ID: "session-1", ScopeID: "scope-1", ActorUserID: testActor("actor-1"), Status: StatusSucceeded}}
	service := NewService(store, fakeResources{}, nil)
	ctx := authorization.WithScopeFilter(context.Background(), authorization.ScopeFilter{SubjectID: "actor-1", ScopeIDs: []string{"scope-1"}})
	if _, err := service.AskMessage(ctx, "session-1", AppendMessageInput{Content: " "}); err == nil {
		t.Fatal("invalid question accepted")
	}
	if store.reopened || store.session.Status != StatusSucceeded {
		t.Fatal("invalid question queued the old question")
	}
}

func (*memoryStore) QueuedMessages(context.Context, string) ([]Message, error) { return nil, nil }

func (s *memoryStore) Snapshot(ctx context.Context, id string, _ int) (Snapshot, error) {
	session, err := s.Get(ctx, id)
	if err != nil {
		return Snapshot{}, err
	}
	if err = ensureSessionAccess(ctx, session); err != nil {
		return Snapshot{}, err
	}
	return readSnapshot(ctx, s, session, false)
}
func (s *memoryStore) EventsAfter(ctx context.Context, id string, after int64, limit int) ([]Event, error) {
	if err := ensureSessionAccess(ctx, s.session); err != nil {
		return nil, err
	}
	return nil, nil
}

func (*memoryStore) SetModel(context.Context, string, string, string) (Session, error) {
	return Session{}, nil
}
