package diagnosis

import "testing"

func TestDefaultCapabilitySelectionResolvesAgain(t *testing.T) {
	messages := []Message{{Role: "user", SkillID: "skill", SkillVersionID: "old", SkillVersionDefault: true, ExpertID: "expert", ExpertVersionID: "old-expert", ExpertVersionDefault: true}, {Role: "assistant"}, {Role: "user", Content: "继续"}}
	if id, _ := effectiveUserSkillSelection(messages); id != "" {
		t.Fatal("inherited previous skill")
	}
	if id, _, _, _ := effectiveExpertSelection(messages); id != "" {
		t.Fatal("inherited previous expert")
	}
	messages = messages[:1]
	if id, version := effectiveUserSkillSelection(messages); id != "skill" || version != "" {
		t.Fatalf("default pinned stale version: %s %s", id, version)
	}
	if id, version, _, _ := effectiveExpertSelection(messages); id != "expert" || version != "" {
		t.Fatalf("default expert pinned: %s %s", id, version)
	}
	messages[0].SkillVersionDefault = false
	messages[0].ExpertVersionDefault = false
	if _, version := effectiveUserSkillSelection(messages); version != "old" {
		t.Fatal("explicit skill version lost")
	}
	if _, version, _, _ := effectiveExpertSelection(messages); version != "old-expert" {
		t.Fatal("explicit expert version lost")
	}
}

func TestReselectingSameCapabilityUsesLatest(t *testing.T) {
	messages := []Message{
		{Role: "user", SkillID: "skill", SkillVersionID: "old", ExpertID: "expert", ExpertVersionID: "old-expert"},
		{Role: "assistant"},
		{Role: "user", SkillID: "skill", SkillVersionDefault: true, ExpertID: "expert", ExpertVersionDefault: true},
	}
	if id, version := effectiveUserSkillSelection(messages); id != "skill" || version != "" {
		t.Fatalf("reselected skill should resolve latest, got %q/%q", id, version)
	}
	if id, version, _, _ := effectiveExpertSelection(messages); id != "expert" || version != "" {
		t.Fatalf("reselected expert should resolve latest, got %q/%q", id, version)
	}
}
