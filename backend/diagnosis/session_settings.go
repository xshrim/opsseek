package diagnosis

import (
	"context"
	"strings"
)

func (s *Service) SetModel(ctx context.Context, id, provider, name string) (Session, error) {
	session, err := s.store.Get(ctx, id)
	if err != nil {
		return Session{}, err
	}
	if err = ensureSessionOwner(ctx, session); err != nil {
		return Session{}, err
	}
	provider, name = strings.TrimSpace(provider), strings.TrimSpace(name)
	if provider == "" || name == "" {
		return Session{}, invalid("provider_id and model_name are required")
	}
	if s.modelAvailable != nil {
		if err := s.modelAvailable(ctx, session.ScopeID, provider, name); err != nil {
			return Session{}, err
		}
	}
	return s.store.SetModel(ctx, id, provider, name)
}

func (s *store) SetModel(ctx context.Context, id, provider, name string) (Session, error) {
	return scanSession(s.pool.QueryRow(ctx, `UPDATE diagnosis_sessions SET provider_id=$2, model_name=$3,updated_at=now() WHERE id=$1 RETURNING `+sessionFields, id, provider, name))
}
