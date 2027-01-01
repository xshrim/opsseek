package engine

import (
	"context"
	"errors"
	"strings"
)

// CapabilityVersions contains server-selected pins. An empty version means
// resolve the current publication, never silently replace an explicit pin.
type CapabilityVersions struct {
	SkillID, SkillVersionID             string
	ExpertID, ExpertVersionID           string
	ExpertGroupID, ExpertGroupVersionID string
}

type CapabilityResolver struct {
	Plans   PlanResolver
	Experts ExpertResolver
}

var ErrCapabilityVersion = errors.New("capability did not resolve the requested published version")

func matchesVersion(id, pin, resolved, version string) bool {
	return strings.TrimSpace(resolved) != "" && (id == "" || id == resolved) && strings.TrimSpace(version) != "" && (pin == "" || pin == version)
}

func (r CapabilityResolver) Skill(ctx context.Context, scope, id, pin string) (ExecutionPlan, error) {
	if r.Plans == nil {
		return ExecutionPlan{}, ErrCapabilityVersion
	}
	plan, err := r.Plans.ResolvePlan(ctx, scope, id, pin)
	if err == nil && !matchesVersion(id, pin, plan.SourceSkillID, plan.SourceVersionID) {
		return ExecutionPlan{}, ErrCapabilityVersion
	}
	return plan, err
}

func (r CapabilityResolver) Expert(ctx context.Context, scope, id, pin string) (Expert, error) {
	var p Expert
	var err error
	if r.Experts == nil {
		return p, ErrCapabilityVersion
	}
	if pin == "" {
		p, err = r.Experts.Resolve(ctx, scope, id)
	} else {
		resolver, ok := r.Experts.(ExpertVersionResolver)
		if !ok {
			return p, ErrCapabilityVersion
		}
		p, err = resolver.ResolveVersion(ctx, scope, id, pin)
	}
	if err == nil && !matchesVersion(id, pin, p.ExpertID, p.ExpertVersionID) {
		return Expert{}, ErrCapabilityVersion
	}
	return p, err
}

func (r CapabilityResolver) Group(ctx context.Context, scope, id, pin string) (ExpertGroup, error) {
	var g ExpertGroup
	var err error
	if pin == "" {
		resolver, ok := r.Experts.(ExpertGroupResolver)
		if !ok {
			return g, ErrCapabilityVersion
		}
		g, err = resolver.ResolveGroup(ctx, scope, id)
	} else {
		resolver, ok := r.Experts.(ExpertGroupVersionResolver)
		if !ok {
			return g, ErrCapabilityVersion
		}
		g, err = resolver.ResolveGroupVersion(ctx, scope, id, pin)
	}
	if err != nil {
		return ExpertGroup{}, err
	}
	if !g.matchesVersion(id, pin) {
		return ExpertGroup{}, ErrCapabilityVersion
	}
	return g, nil
}

func (g ExpertGroup) matchesVersion(id, pin string) bool {
	if !matchesVersion(id, pin, g.GroupID, g.ExpertGroupVersionID) {
		return false
	}
	for _, member := range g.Members {
		if !matchesVersion("", "", member.Expert.ExpertID, member.Expert.ExpertVersionID) {
			return false
		}
	}
	return true
}

// Pin verifies a selection without executing it. Callers decide when to save
// the returned identities and whether the next question should refresh them.
func (r CapabilityResolver) Pin(ctx context.Context, scope string, v CapabilityVersions) (CapabilityVersions, error) {
	if v.ExpertID != "" && v.ExpertGroupID != "" || v.SkillID == "" && v.SkillVersionID != "" || v.ExpertID == "" && v.ExpertVersionID != "" || v.ExpertGroupID == "" && v.ExpertGroupVersionID != "" {
		return CapabilityVersions{}, ErrCapabilityVersion
	}
	if v.SkillID != "" {
		p, err := r.Skill(ctx, scope, v.SkillID, v.SkillVersionID)
		if err != nil {
			return CapabilityVersions{}, err
		}
		v.SkillVersionID = p.SourceVersionID
	}
	if v.ExpertID != "" {
		p, err := r.Expert(ctx, scope, v.ExpertID, v.ExpertVersionID)
		if err != nil {
			return CapabilityVersions{}, err
		}
		v.ExpertVersionID = p.ExpertVersionID
	}
	if v.ExpertGroupID != "" {
		g, err := r.Group(ctx, scope, v.ExpertGroupID, v.ExpertGroupVersionID)
		if err != nil {
			return CapabilityVersions{}, err
		}
		v.ExpertGroupVersionID = g.ExpertGroupVersionID
	}
	return v, nil
}

func (r *Runtime) capabilities() CapabilityResolver {
	return CapabilityResolver{Experts: r.expertResolver, Plans: r.plans}
}
