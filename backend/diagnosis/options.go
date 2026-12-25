package diagnosis

import (
	"context"
	"errors"
	"opsseek/backend/authorization"
	"opsseek/backend/skill"
)

type CapabilityOption struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}
type CapabilityOptions struct {
	Skills  []CapabilityOption `json:"skills"`
	Experts []CapabilityOption `json:"experts"`
	Groups  []CapabilityOption `json:"expert_groups"`
}

func (s *Service) DiagnosisOptions(ctx context.Context, scope string) (CapabilityOptions, error) {
	result := CapabilityOptions{[]CapabilityOption{}, []CapabilityOption{}, []CapabilityOption{}}
	if scope == "" || !allowsScope(ctx, scope) {
		return result, authorization.ErrForbidden
	}
	if authorization.CapabilityAllowed(ctx, authorization.SkillExecute, scope) {
		catalog, ok := s.plans.(interface {
			ListSkills(context.Context, string) ([]skill.Skill, error)
		})
		if !ok {
			return result, errors.New("skill catalog unavailable")
		}
		items, err := catalog.ListSkills(ctx, scope)
		if err != nil {
			return result, err
		}
		for _, item := range items {
			if item.Status == "active" && item.DefaultVersionID != "" {
				result.Skills = append(result.Skills, CapabilityOption{item.ID, item.Name, item.Description, item.Tags})
			}
		}
	}
	reader, ok := s.store.(interface {
		expertOptions(context.Context, string, bool, bool) ([]CapabilityOption, []CapabilityOption, error)
	})
	if !ok {
		return result, errors.New("expert catalog unavailable")
	}
	var err error
	result.Experts, result.Groups, err = reader.expertOptions(ctx, scope, authorization.CapabilityAllowed(ctx, authorization.ExpertUse, scope), authorization.CapabilityAllowed(ctx, authorization.ExpertGroupUse, scope))
	return result, err
}

func (s *store) expertOptions(ctx context.Context, scope string, allowExpert, allowGroup bool) ([]CapabilityOption, []CapabilityOption, error) {
	experts, groups := []CapabilityOption{}, []CapabilityOption{}
	if !allowExpert && !allowGroup {
		return experts, groups, nil
	}
	rows, err := s.pool.Query(ctx, `
    SELECT false,e.id,e.name,coalesce(v.config->>'description',e.description),e.tags FROM experts e
    JOIN LATERAL (SELECT config FROM expert_versions WHERE expert_id=e.id AND status='published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1) v ON true
    WHERE $2 AND e.status='active' AND e.deleted_at IS NULL AND resource_scope_contains(e.scope_id,$1)
    UNION ALL
    SELECT true,g.id,g.name,coalesce(v.config->>'description',g.description),g.tags FROM expert_groups g
    JOIN LATERAL (SELECT config FROM expert_group_versions WHERE group_id=g.id AND status='published' AND deleted_at IS NULL ORDER BY version DESC LIMIT 1) v ON true
    WHERE $3 AND g.status='active' AND g.deleted_at IS NULL AND resource_scope_contains(g.scope_id,$1)
    ORDER BY 3,2`, scope, allowExpert, allowGroup)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var isGroup bool
		var item CapabilityOption
		if err := rows.Scan(&isGroup, &item.ID, &item.Name, &item.Description, &item.Tags); err != nil {
			return nil, nil, err
		}
		if isGroup {
			groups = append(groups, item)
		} else {
			experts = append(experts, item)
		}
	}
	return experts, groups, rows.Err()
}
