package diagnosis

import (
	"context"
	"opsseek/backend/engine"
	"testing"
)

type latestExpertEngine struct{ fakeEngine }

func (latestExpertEngine) ResolveExpert(context.Context, string, string) (engine.Expert, error) {
	return engine.Expert{ExpertVersionID: "latest"}, nil
}
func (latestExpertEngine) ResolveExpertGroup(context.Context, string, string) (engine.ExpertGroup, error) {
	return engine.ExpertGroup{ExpertGroupVersionID: "latest"}, nil
}
func TestDiagnosisResolvesLatestPublishedSelection(t *testing.T) {
	for _, question := range []Message{
		{Role: "user", ID: "q", SkillID: "skill", SkillVersionID: "old", ExpertID: "e", ExpertVersionID: "old"},
		{Role: "user", ID: "q", ExpertGroupID: "g", ExpertGroupVersionID: "old"},
	} {
		store := newRecordingStore()
		question.SessionID = store.session.ID
		store.messages = []Message{question}
		o := NewOrchestrator(&Service{store: store}, latestExpertEngine{}, 0)
		profile, ok := o.resolveDiagnosisProfile(context.Background(), store.session, store.messages)
		if !ok || profile.skillID != question.SkillID || question.ExpertID != "" && profile.expertVersionID != "latest" || question.ExpertGroupID != "" && profile.expertGroupVersionID != "latest" {
			t.Fatalf("selection = %+v", profile)
		}
	}
}
