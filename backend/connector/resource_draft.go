package connector

import (
	"context"
	"encoding/json"
	"errors"
	"opsseek/backend/authorization"
	"opsseek/backend/resource"
	"strings"
)

type ResourceDraft struct {
	Form       string         `json:"form"`
	ScopeID    string         `json:"scope_id"`
	AgentRef   *string        `json:"agent_ref"`
	DraftID    string         `json:"draft_id"`
	ID         string         `json:"resource_id"`
	Kind       string         `json:"kind"`
	Config     map[string]any `json:"config"`
	Credential *struct {
		Secret  string `json:"secret"`
		Purpose string `json:"purpose"`
	} `json:"credential"`
	Clear bool `json:"clear_credential"`
}

func (s *Service) TestResourceDraft(ctx context.Context, draft ResourceDraft) error {
	source := draft.Kind == "Repository" || draft.Kind == "KnowledgeBase"
	item := resource.Resource{Kind: draft.Kind, Form: "Direct", ScopeID: draft.ScopeID}
	if source {
		item.Form = draft.Form
		if draft.ID == "" {
			if filter, ok := authorization.ScopeFilterFromContext(ctx); ok && !filter.Allows(draft.ScopeID) {
				return authorization.ErrForbidden
			}
			if draft.ScopeID == "" {
				return invalid("scope_id is required")
			}
		}
	}
	if draft.ID != "" {
		readCtx := ctx
		if filter, ok := authorization.ResourceFilterFromContext(ctx); ok {
			readCtx = authorization.WithResourceUseFilter(ctx, filter)
		}
		saved, err := s.resources.Get(readCtx, draft.ID)
		if err != nil {
			return err
		}
		if saved.Kind != draft.Kind || (source && saved.Form != draft.Form) || (!source && strings.EqualFold(saved.Form, "agent")) {
			return errors.New("draft kind or form mismatch")
		}
		item = saved
	}
	if draft.Kind == "Repository" && item.Form == "Bundle" {
		// Storage keys are server-owned. A browser may only choose a branch or its own upload.
		item.Config = map[string]any{"storage_key": item.Config["storage_key"], "default_branch": draft.Config["default_branch"]}
		return s.checkSource(ctx, item, nil, draft.DraftID)
	}
	var changes map[string]any
	if draft.Credential != nil && json.Unmarshal([]byte(draft.Credential.Secret), &changes) != nil {
		return errors.New("invalid draft credentials")
	}
	reader, _ := s.resources.(resource.SecretReader)
	if draft.Clear {
		item.CredentialConfigured = false
	}
	fields, err := resource.ConnectionSecret(ctx, reader, item, draft.Config, draft.AgentRef, changes)
	if err != nil {
		return err
	}
	item.Config = draft.Config
	if source {
		item.AgentRef = draft.AgentRef
		return s.checkSource(ctx, item, fields, draft.DraftID)
	}
	target := Target{Resource: item}
	if len(fields) > 0 {
		target.Secret, err = json.Marshal(fields)
		if err != nil {
			return err
		}
	}
	adapter, err := s.registry.Resolve(target)
	if err != nil {
		return err
	}
	return s.executeForResource(ctx, item, adapter.Test)
}

func (s *Service) checkSource(ctx context.Context, item resource.Resource, fields map[string]any, draftID string) error {
	if item.Kind == "Repository" {
		return s.checkRepository(ctx, item, fields, draftID)
	}
	if s.CheckKnowledge == nil {
		return errors.New("knowledge service unavailable")
	}
	return s.executeForResource(ctx, item, func(ctx context.Context) error { return s.CheckKnowledge(ctx, item, fields) })
}
