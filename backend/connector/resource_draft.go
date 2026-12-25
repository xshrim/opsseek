package connector

import (
	"context"
	"encoding/json"
	"errors"
	"opsseek/backend/resource"
	"strings"
)

type ResourceDraft struct {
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
	item := resource.Resource{Kind: draft.Kind, Form: "Direct"}
	if draft.ID != "" {
		saved, err := s.resources.Get(ctx, draft.ID)
		if err != nil {
			return err
		}
		if saved.Kind != draft.Kind || strings.EqualFold(saved.Form, "agent") {
			return errors.New("draft kind or form mismatch")
		}
		item = saved
	}
	var changes map[string]any
	if draft.Credential != nil && json.Unmarshal([]byte(draft.Credential.Secret), &changes) != nil {
		return errors.New("invalid draft credentials")
	}
	reader, _ := s.resources.(resource.SecretReader)
	if draft.Clear {
		item.CredentialConfigured = false
	}
	fields, err := resource.ConnectionSecret(ctx, reader, item, draft.Config, nil, changes)
	if err != nil {
		return err
	}
	item.Config = draft.Config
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
