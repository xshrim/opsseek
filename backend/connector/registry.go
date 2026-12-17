package connector

import (
	"fmt"
	"strings"
	"sync"
)

type Factory func(Target) (Adapter, error)

type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry { return &Registry{factories: make(map[string]Factory)} }

func (r *Registry) Register(kind string, factory Factory) error {
	kind = strings.TrimSpace(kind)
	if kind == "" || factory == nil {
		return invalid("kind and factory are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[kind]; exists {
		return fmt.Errorf("%w: connector %s is already registered", ErrInvalid, kind)
	}
	r.factories[kind] = factory
	return nil
}

func (r *Registry) Resolve(target Target) (Adapter, error) {
	r.mu.RLock()
	factory, found := r.factories[target.Resource.Kind]
	r.mu.RUnlock()
	if !found {
		return nil, connectorError(CategoryUnsupported, "resolve connector", false, fmt.Errorf("%w: %s", ErrUnsupported, target.Resource.Kind))
	}
	return factory(target)
}
