package diagnosis

import (
	"context"
	"errors"

	"opsseek/backend/engine"
)

type diagnosisExecutionProfile struct {
	latestMessage        Message
	skillID              string
	skillVersionID       string
	expertID             string
	expertVersionID      string
	expertGroupID        string
	expertGroupVersionID string
	resolvedExpert       *engine.Expert
	resolvedExpertGroup  *engine.ExpertGroup
}

func (o *Orchestrator) resolveDiagnosisProfile(ctx context.Context, session Session, messages []Message) (diagnosisExecutionProfile, bool) {
	profile := diagnosisExecutionProfile{
		latestMessage: messages[len(messages)-1],
	}
	profile.skillID, profile.skillVersionID = effectiveUserSkillSelection(messages)
	profile.expertID, profile.expertVersionID, profile.expertGroupID, profile.expertGroupVersionID = effectiveExpertSelection(messages)

	if profile.expertID != "" {
		resolver, ok := o.engine.(interface {
			ResolveExpert(context.Context, string, string) (engine.Expert, error)
			ResolveExpertVersion(context.Context, string, string, string) (engine.Expert, error)
		})
		if !ok {
			o.fail(ctx, session.ID, "expert_resolution", errors.New("expert resolver is unavailable"))
			return diagnosisExecutionProfile{}, false
		}
		expert, err := resolver.ResolveExpert(ctx, session.ScopeID, profile.expertID)
		if profile.expertVersionID != "" {
			expert, err = resolver.ResolveExpertVersion(ctx, session.ScopeID, profile.expertID, profile.expertVersionID)
		}
		if err != nil {
			o.fail(ctx, session.ID, "expert_resolution", err)
			return diagnosisExecutionProfile{}, false
		}
		profile.resolvedExpert = &expert
		profile.expertVersionID = expert.ExpertVersionID
	}
	if profile.expertGroupID != "" {
		resolver, ok := o.engine.(interface {
			ResolveExpertGroup(context.Context, string, string) (engine.ExpertGroup, error)
			ResolveExpertGroupVersion(context.Context, string, string, string) (engine.ExpertGroup, error)
		})
		if !ok {
			o.fail(ctx, session.ID, "expert_group_resolution", errors.New("expert group resolver is unavailable"))
			return diagnosisExecutionProfile{}, false
		}
		group, err := resolver.ResolveExpertGroup(ctx, session.ScopeID, profile.expertGroupID)
		if profile.expertGroupVersionID != "" {
			group, err = resolver.ResolveExpertGroupVersion(ctx, session.ScopeID, profile.expertGroupID, profile.expertGroupVersionID)
		}
		if err != nil {
			o.fail(ctx, session.ID, "expert_group_resolution", err)
			return diagnosisExecutionProfile{}, false
		}
		profile.resolvedExpertGroup = &group
		profile.expertGroupVersionID = group.ExpertGroupVersionID
	}

	if profile.expertID != "" || profile.expertGroupID != "" {
		pinned, err := o.store.PinMessageExecutionVersions(context.WithoutCancel(ctx), session.ID, profile.latestMessage.ID, AppendMessageInput{
			SkillID: profile.latestMessage.SkillID, SkillVersionID: profile.latestMessage.SkillVersionID,
			ExpertID: profile.expertID, ExpertVersionID: profile.expertVersionID,
			ExpertGroupID: profile.expertGroupID, ExpertGroupVersionID: profile.expertGroupVersionID,
		})
		if err != nil {
			o.fail(ctx, session.ID, "execution_snapshot", err)
			return diagnosisExecutionProfile{}, false
		}
		profile.latestMessage = pinned
	}
	return profile, true
}
