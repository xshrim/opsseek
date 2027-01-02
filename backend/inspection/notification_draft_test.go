package inspection

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opsseek/backend/authorization"
)

type draftTestStore struct {
	notificationStore
	reserved int
	limitErr error
}

func (s *draftTestStore) ReserveChannelDraftTest(_ context.Context, scope, kind string) error {
	if scope != "team" || kind != "webhook" {
		return errors.New("unexpected quota key")
	}
	s.reserved++
	return s.limitErr
}

type draftTestSender struct {
	calls int
	err   error
}

func (s *draftTestSender) Send(ctx context.Context, kind string, config map[string]string, subject, message string) error {
	if _, ok := ctx.Deadline(); !ok || kind != "webhook" || config["url"] != "http://example.invalid/test" || subject == "" || message == "" {
		return errors.New("unexpected draft test")
	}
	s.calls++
	return s.err
}

func TestChannelDraftRequiresBothPermissionsAtOwnerAndDoesNotSave(t *testing.T) {
	store := &draftTestStore{}
	sender := &draftTestSender{}
	service := newNotificationService(store)
	service.tester = sender
	ctx := authorization.WithScopeFilter(t.Context(), authorization.ScopeFilter{Permission: authorization.NotificationTest, ScopeIDs: []string{"team"}})
	grant := func(scope string) context.Context {
		return authorization.WithCapabilityFilter(ctx, authorization.ScopeFilter{Permission: authorization.NotificationChannelManage, ScopeIDs: []string{scope}})
	}
	draft := NotificationChannelDraft{ScopeID: "team", Kind: "webhook", Config: map[string]string{"url": "http://example.invalid/test"}}
	for _, denied := range []context.Context{t.Context(), ctx, grant("other")} {
		if err := service.TestChannelDraft(denied, draft); !errors.Is(err, authorization.ErrForbidden) {
			t.Fatalf("expected forbidden, got %v", err)
		}
	}
	allowed := grant("team")
	if err := service.TestChannelDraft(allowed, NotificationChannelDraft{ScopeID: "team", Kind: "webhook"}); !IsInvalid(err) || store.reserved != 0 || sender.calls != 0 {
		t.Fatalf("invalid drafts must not reserve quota or send: %v", err)
	}
	store.limitErr = ErrChannelLimit
	if err := service.TestChannelDraft(allowed, draft); !errors.Is(err, ErrChannelLimit) || sender.calls != 0 {
		t.Fatalf("rate limit: %v", err)
	}
	store.limitErr = nil
	if err := service.TestChannelDraft(allowed, draft); err != nil || sender.calls != 1 {
		t.Fatalf("draft test: %v", err)
	}
	sender.err = errors.New("sensitive-provider-secret")
	if err := service.TestChannelDraft(allowed, draft); err == nil || strings.Contains(err.Error(), sender.err.Error()) {
		t.Fatal("provider error was not sanitized")
	}
}
