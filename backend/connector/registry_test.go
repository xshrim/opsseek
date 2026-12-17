package connector

import (
	"context"
	"errors"
	"testing"

	"opsseek/backend/resource"
)

type stubAdapter struct {
	kind         string
	capabilities []Capability
	test         func(context.Context) error
}

func (a *stubAdapter) Kind() string { return a.kind }

func (a *stubAdapter) Capabilities() []Capability {
	return append([]Capability(nil), a.capabilities...)
}

func (a *stubAdapter) Test(ctx context.Context) error {
	if a.test == nil {
		return nil
	}
	return a.test(ctx)
}

func TestRegistryResolvesResourceKind(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("Example", func(Target) (Adapter, error) { return &stubAdapter{kind: "Example"}, nil }); err != nil {
		t.Fatal(err)
	}
	adapter, err := registry.Resolve(Target{Resource: resource.Resource{Kind: "Example", SchemaVersion: 1}})
	if err != nil || adapter.Kind() != "Example" {
		t.Fatalf("Resolve() = %v, %v", adapter, err)
	}
	if _, err := registry.Resolve(Target{Resource: resource.Resource{Kind: "Missing"}}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing kind: %v", err)
	}
	if err := registry.Register("Example", func(Target) (Adapter, error) { return &stubAdapter{}, nil }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate kind: %v", err)
	}
}
