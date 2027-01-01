package engine

// A usable observation has a durable identity and a complete successful result.
func (e EvidenceReference) Complete() bool {
	return e.ID != "" && e.Status == StatusSucceeded && !e.Partial
}

func (e EvidenceReference) isKnowledge() bool {
	return e.KnowledgeBaseID != "" || e.Type == "knowledge"
}

type TargetEvidence struct {
	Complete, Partial, Failed int
	ExecutionID               string
}

type EvidenceSummary struct {
	IDs                                   []string
	Incomplete, HasResource, HasKnowledge bool
	Targets                               map[string]TargetEvidence
}

// AssessEvidence groups observations by the real source, not the selected
// citation. A nil selection accepts dynamically discovered targets. An empty
// non-nil selection accepts none. Zero counts mean the target was unchecked.
func (r Result) AssessEvidence(selection []string) EvidenceSummary {
	s := EvidenceSummary{Targets: make(map[string]TargetEvidence, len(selection)), Incomplete: r.EvidenceIncomplete}
	for _, id := range selection {
		s.Targets[id] = TargetEvidence{}
	}
	seen := make(map[string]bool, len(r.Evidence))
	for _, e := range r.Evidence {
		if e.ID != "" {
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			s.IDs = append(s.IDs, e.ID)
		}
		s.Incomplete = s.Incomplete || !e.Complete()
		if e.isKnowledge() {
			s.HasKnowledge = s.HasKnowledge || e.KnowledgeBaseID != "" && e.Complete()
			continue
		}
		t, selected := s.Targets[e.ResourceID]
		if e.ResourceID == "" || selection != nil && !selected {
			continue
		}
		switch {
		case e.Complete():
			t.Complete++
			s.HasResource = true
			source := e.ExecutionID
			if source == "" || t.ExecutionID != "" && t.ExecutionID != source {
				source = r.ExecutionID
			}
			t.ExecutionID = source
		case e.Partial && e.Status == StatusSucceeded && e.ID != "":
			t.Partial++
		default:
			t.Failed++
		}
		s.Targets[e.ResourceID] = t
	}
	return s
}
