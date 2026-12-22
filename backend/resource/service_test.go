package resource

import (
	"context"
	"errors"
	"testing"

	"opsseek/backend/authorization"
)

type resourceUpdateStore struct {
	Store
	referenced bool
}

func (s resourceUpdateStore) Get(_ context.Context, id string) (Resource, error) {
	return Resource{ID: id, ScopeID: "team", Kind: "Redis", Form: "Direct", Status: "active"}, nil
}

func (s resourceUpdateStore) IsReferenced(context.Context, string) (bool, error) {
	return s.referenced, nil
}

func TestResourceUpdateWithExplicitGrant(t *testing.T) {
	ctx := authorization.WithResourceFilter(t.Context(), authorization.ResourceFilter{
		Permission:  authorization.ResourceUpdate,
		ResourceIDs: []string{"shared"},
		ScopeIDs:    []string{"project"},
	})
	service := NewService(resourceUpdateStore{}, nil)
	name, owner := "renamed", "team"
	_, patch, err := service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &owner, Name: &name})
	if err != nil || patch.ScopeID != nil || patch.Name == nil || *patch.Name != name {
		t.Fatalf("edit in place: patch=%+v error=%v", patch, err)
	}
	other := "other"
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &other}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("move outside allowed scopes: %v", err)
	}
	project := "project"
	_, patch, err = service.prepareUpdate(ctx, "shared", UpdateInput{ScopeID: &project})
	if err != nil || patch.ScopeID == nil || *patch.ScopeID != project {
		t.Fatalf("authorized move: patch=%+v error=%v", patch, err)
	}
}

func TestResourceStatusOnlyUpdate(t *testing.T) {
	store := &resourceUpdateStore{}
	service := NewService(store, nil)
	ctx := t.Context()
	for _, status := range []string{"disabled", "active"} {
		_, patch, err := service.prepareUpdate(ctx, "shared", UpdateInput{Status: &status})
		if err != nil || patch.Status == nil || *patch.Status != status {
			t.Fatalf("status %s: patch=%+v error=%v", status, patch, err)
		}
	}
	store.referenced = true
	disabled := "disabled"
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{Status: &disabled}); err == nil {
		t.Fatal("cannot disable a referenced resource")
	}
	if _, _, err := service.prepareUpdate(ctx, "shared", UpdateInput{}); err == nil {
		t.Fatal("expected empty update to fail")
	}
}
