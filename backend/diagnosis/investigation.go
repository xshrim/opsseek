package diagnosis

import (
	"context"
	"fmt"

	"opsseek/backend/authorization"
	"opsseek/backend/engine"
	"opsseek/backend/resource"
)

func (o *Orchestrator) investigationPolicy(ctx context.Context, session Session, run Run) *engine.InvestigationPolicy {
	return &engine.InvestigationPolicy{
		RunID: run.ID, ExecutionID: run.executionID, Collaboration: collaborationOrDefault(session.Collaboration),
		MaxTasks: o.maxSubagents, Concurrency: o.subagentConcurrency,
		Authorize: func(check context.Context, ids []string) (context.Context, error) {
			check = withAuthorizationContext(check, ctx)
			return check, o.authorizeInvestigationResources(check, ids)
		},
	}
}

func (o *Orchestrator) authorizeInvestigationResources(ctx context.Context, ids []string) error {
	items, err := o.resources.GetMetadataMany(ctx, ids)
	if err != nil {
		return fmt.Errorf("查询调查目标失败: %w", err)
	}
	resourcesByID := make(map[string]resource.Resource, len(items))
	for _, item := range items {
		resourcesByID[item.ID] = item
	}
	for _, id := range ids {
		item, exists := resourcesByID[id]
		if !exists || !resourceVisible(ctx, item.ScopeID, item.ID, true) {
			return authorization.ErrForbidden
		}
		if item.Status == "disabled" {
			return engine.ErrTargetDisabled
		}
	}
	return nil
}
