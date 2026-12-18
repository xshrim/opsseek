package skill

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

const mcpApplicableObjectPrefix = "mcp·"

// SelectBuiltinSkills uses versioned package metadata, not a resource-to-name
// table. Labels rank candidates; they are not permissions or execution gates.
func (s *Service) SelectBuiltinSkills(ctx context.Context, scopeID string, input engine.SkillSelectionContext) ([]engine.AutomaticSkill, error) {
	items := input.Catalog
	if items == nil {
		var err error
		items, err = s.ListBuiltinSkills(ctx, scopeID, input)
		if err != nil {
			return nil, err
		}
	}
	kinds, err := s.selectionObjects(ctx, input)
	if err != nil {
		return nil, err
	}
	return s.selectBuiltinSkills(input, items, kinds), nil
}

func (s *Service) ResolveBuiltinSkills(ctx context.Context, scopeID string, input engine.SkillSelectionContext) ([]engine.BuiltinSkillSummary, []engine.AutomaticSkill, error) {
	kinds, err := s.selectionObjects(ctx, input)
	if err != nil {
		return nil, nil, err
	}
	catalog := input.Catalog
	if catalog == nil {
		catalog, err = s.listBuiltinSkills(ctx, scopeID, input, kinds)
		if err != nil {
			return nil, nil, err
		}
	}
	return catalog, s.selectBuiltinSkills(input, catalog, kinds), nil
}

func (s *Service) selectBuiltinSkills(input engine.SkillSelectionContext, items []engine.BuiltinSkillSummary, kinds map[string]bool) []engine.AutomaticSkill {
	if len(kinds) == 0 {
		return []engine.AutomaticSkill{}
	}
	type candidate struct {
		skill engine.AutomaticSkill
		score int
	}
	candidates := []candidate{}
	for _, item := range items {
		if item.Source == "built-in" && !matchesPurpose(item.Tags, input.Purpose) {
			continue
		}
		score, reason := matchBuiltinSkill(item.ApplicableObjects, item.Tags, item.Description, input, kinds)
		if score == 0 {
			continue
		}
		preload := item.SkillID != "" || len(kinds) == 1 || strings.EqualFold(item.ApplicableObjects, "application")
		for _, tag := range strings.FieldsFunc(item.Tags, func(r rune) bool { return r == ',' || r == '，' }) {
			tag = strings.TrimSpace(tag)
			if tag != "" && tag != "诊断" && tag != "巡检" && tag != "监控" && tag != "报告" && tag != "优化" && tag != "维护" && strings.Contains(strings.ToLower(input.Question), strings.ToLower(tag)) {
				preload = true
			}
		}
		candidates = append(candidates, candidate{engine.AutomaticSkill{SkillID: item.SkillID, ID: item.ID, VersionID: item.VersionID, Reason: reason, Preload: preload}, score})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].skill.ID < candidates[j].skill.ID
	})
	result := make([]engine.AutomaticSkill, 0, len(candidates))
	for _, item := range candidates {
		result = append(result, item.skill)
	}
	return result
}

func (s *Service) ListBuiltinSkills(ctx context.Context, scopeID string, input engine.SkillSelectionContext) ([]engine.BuiltinSkillSummary, error) {
	objects, err := s.selectionObjects(ctx, input)
	if err != nil {
		return nil, err
	}
	return s.listBuiltinSkills(ctx, scopeID, input, objects)
}

func (s *Service) listBuiltinSkills(ctx context.Context, scopeID string, input engine.SkillSelectionContext, objects map[string]bool) ([]engine.BuiltinSkillSummary, error) {
	items, err := s.ListSkills(ctx, scopeID)
	if err != nil {
		return nil, err
	}
	versionIDs := make([]string, 0, len(items))
	versionsBySkill := make(map[string]string, len(items))
	for _, item := range items {
		if item.Status != "active" || item.DefaultVersionID == "" {
			continue
		}
		versionID := input.Versions[item.ID]
		if versionID == "" {
			versionID = item.DefaultVersionID
		}
		versionIDs = append(versionIDs, versionID)
		versionsBySkill[item.ID] = versionID
	}
	versions, err := s.store.GetVersions(ctx, distinctSkillIDs(versionIDs))
	if err != nil {
		return nil, err
	}
	versionsByID := make(map[string]Version, len(versions))
	for _, version := range versions {
		versionsByID[version.ID] = version
	}
	result := []engine.BuiltinSkillSummary{}
	for _, item := range items {
		versionID := versionsBySkill[item.ID]
		if versionID == "" {
			continue
		}
		version, exists := versionsByID[versionID]
		if !exists {
			return nil, ErrNotFound
		}
		if version.SkillID != item.ID || version.Status != "published" {
			return nil, ErrNotFound
		}
		fm := version.Document.FrontMatter
		applicable := fm.Metadata["objects"]
		if item.Source != "built-in" {
			if !hasExactMCPObject(applicable, objects) || !authorization.CapabilityAllowed(ctx, authorization.SkillExecute, scopeID) {
				continue
			}
		}
		skillID := ""
		if item.Source != "built-in" {
			skillID = item.ID
		}
		tags := normalizeSkillValues(skillMetadataValues(fm.Metadata["tags"]))
		result = append(result, engine.BuiltinSkillSummary{SkillID: skillID, Source: item.Source, ID: item.ID, VersionID: version.ID, Description: fm.Description, ApplicableObjects: applicable, Tags: strings.Join(tags, ",")})
	}
	return result, nil
}

func (s *Service) selectionObjects(ctx context.Context, input engine.SkillSelectionContext) (map[string]bool, error) {
	objects := map[string]bool{}
	for _, kind := range input.ObjectKinds {
		if kind = strings.TrimSpace(kind); kind != "" {
			objects[strings.ToLower(kind)] = true
		}
	}
	if len(input.ResourceIDs) == 0 {
		return objects, nil
	}
	if s.resources == nil {
		return nil, fmt.Errorf("resource reader is unavailable for built-in skill selection")
	}
	items, err := s.resources.GetMetadataMany(ctx, input.ResourceIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]resource.Resource, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	agentIDs := []string{}
	for _, id := range input.ResourceIDs {
		item, exists := byID[id]
		if !exists {
			return nil, fmt.Errorf("resource %q is unavailable for skill selection", id)
		}
		if err := engine.AuthorizeResourceUse(ctx, engine.ContextResource{ID: item.ID, ScopeID: item.ScopeID}); err != nil {
			return nil, err
		}
		objects[strings.ToLower(item.Kind)] = true
		if strings.EqualFold(item.Kind, "MCP") {
			objects[mcpApplicableObjectPrefix+strings.ToLower(item.ID)] = true
		}
		if item.AgentRef == nil || strings.TrimSpace(*item.AgentRef) == "" {
			continue
		}
		agentIDs = append(agentIDs, strings.TrimSpace(*item.AgentRef))
	}
	agentIDs = distinctSkillIDs(agentIDs)
	if len(agentIDs) == 0 {
		return objects, nil
	}
	servers, err := s.resources.GetMetadataMany(ctx, agentIDs)
	if err != nil {
		return nil, err
	}
	serverByID := make(map[string]resource.Resource, len(servers))
	for _, server := range servers {
		serverByID[server.ID] = server
	}
	for _, id := range agentIDs {
		server, exists := serverByID[id]
		if !exists {
			return nil, fmt.Errorf("agent resource %q is unavailable for skill selection", id)
		}
		if err := engine.AuthorizeResourceUse(ctx, engine.ContextResource{ID: server.ID, ScopeID: server.ScopeID}); err != nil {
			return nil, err
		}
		if strings.EqualFold(server.Kind, "MCP") {
			objects[mcpApplicableObjectPrefix+strings.ToLower(server.ID)] = true
		}
	}
	return objects, nil
}

func distinctSkillIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func hasExactMCPObject(objects string, available map[string]bool) bool {
	for _, object := range splitApplicableObjects(objects) {
		if strings.HasPrefix(object, mcpApplicableObjectPrefix) && available[object] {
			return true
		}
	}
	return false
}

func splitApplicableObjects(value string) []string {
	return strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == ' '
	})
}

func matchBuiltinSkill(objects, usage, description string, input engine.SkillSelectionContext, kinds map[string]bool) (int, string) {
	matched := ""
	for _, object := range splitApplicableObjects(objects) {
		if kinds[object] {
			matched = object
			break
		}
	}
	if matched == "" {
		return 0, ""
	}
	score := 100
	question := strings.ToLower(input.Question)
	for _, tag := range splitApplicableObjects(usage) {
		if strings.Contains(question, tag) {
			score += 30
		}
		if matchesPurpose(tag, input.Purpose) {
			score += 10
		}
	}
	if matched == "application" {
		score += 5
	}
	// Description supplies plain-language relevance without another model call.
	for _, word := range strings.FieldsFunc(strings.ToLower(description), func(r rune) bool { return strings.ContainsRune("，。；、：（） ,;:/", r) }) {
		if len([]rune(word)) >= 2 && strings.Contains(question, word) {
			score += 5
		}
	}
	return score, fmt.Sprintf("适用对象匹配 %s；根据任务用途、问题与技能描述排序", matched)
}

func matchesPurpose(usage string, purpose engine.Purpose) bool {
	if purpose != engine.PurposeDiagnosis && purpose != engine.PurposeInspection {
		return true
	}
	expected := string(purpose)
	if purpose == engine.PurposeDiagnosis {
		expected = "诊断"
	} else {
		expected = "巡检"
	}
	for _, tag := range splitApplicableObjects(usage) {
		if tag == expected || tag == string(purpose) {
			return true
		}
	}
	return false
}
