package inspection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"opsseek/backend/authorization"
	"opsseek/backend/notification"
	"opsseek/backend/pagination"
	"opsseek/backend/secret"
)

type NotificationTester interface {
	Send(context.Context, string, map[string]string, string, string) error
}

type encryptedChannel struct {
	Channel    NotificationChannel
	Ciphertext []byte
	KeyVersion string
}

type notificationChannelStore interface {
	CreateConfiguredChannel(context.Context, NotificationChannel, []byte, string, string) (NotificationChannel, error)
	ListConfiguredChannelsPage(context.Context, string, string, int, int) (Page[encryptedChannel], error)
	GetConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
	UpdateChannelMetadata(context.Context, NotificationChannel) (NotificationChannel, error)
	UpdateConfiguredChannel(context.Context, NotificationChannel, []byte, string, string) (NotificationChannel, error)
	DeleteConfiguredChannel(context.Context, string, string) error
	ReserveChannelTest(context.Context, string) error
	RecordChannelTest(context.Context, NotificationChannel, ChannelConnectionTest) error
	ReserveChannelDraftTest(context.Context, string, string) error
	GetAccessibleConfiguredChannel(context.Context, string, string) (encryptedChannel, error)
}

type notificationRuleStore interface {
	RetryNotification(context.Context, string, string, int) error
	RedispatchNotification(context.Context, string, string) error
	DisableNotificationRule(context.Context, string, string, int64) error
	GetNotificationRule(context.Context, string, string) (NotificationRule, error)
	CreateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	UpdateNotificationRuleMetadata(context.Context, NotificationRule) (NotificationRule, error)
	UpdateNotificationRule(context.Context, NotificationRule) (NotificationRule, error)
	ListNotificationRulesPage(context.Context, string, string, int, int) (Page[NotificationRule], error)

	ListNotificationRecordsPage(context.Context, string, string, int, *pagination.Position) ([]NotificationRecord, bool, error)
	DeleteNotificationRule(context.Context, string, string) error
}

type notificationStore interface {
	NotificationSummary(context.Context, string) (NotificationSummary, error)
	notificationChannelStore
	notificationRuleStore
}

type notificationService struct {
	store     notificationStore
	cipher    secret.Cipher
	providers notification.ProviderRegistry
	tester    NotificationTester
}

func newNotificationService(store notificationStore) notificationService {
	return notificationService{store: store, providers: notification.DefaultProviderRegistry(), tester: NotifySender{}}
}

func (s *Service) WithNotificationSecurity(cipher secret.Cipher, providers notification.ProviderRegistry) *Service {
	s.cipher = cipher
	s.providers = providers
	return s
}

func (s *notificationService) ListChannelsPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[NotificationChannel], error) {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationRead); err != nil {
		return Page[NotificationChannel]{}, err
	}
	store, err := s.channelStore()
	if err != nil {
		return Page[NotificationChannel]{}, err
	}
	result, err := store.ListConfiguredChannelsPage(ctx, scopeID, query, page, pageSize)
	if err != nil {
		return Page[NotificationChannel]{}, err
	}
	items := make([]NotificationChannel, 0, len(result.Items))
	for _, item := range result.Items {
		if item.Channel.Inherited || !hasNotificationGrant(ctx, authorization.NotificationChannelManage, item.Channel.ScopeID) {
			item.Channel.Config = nil
			items = append(items, item.Channel)
			continue
		}
		config, decryptErr := decryptNotificationConfig(s.cipher, item)
		if decryptErr != nil {
			return Page[NotificationChannel]{}, fmt.Errorf("decrypt notification channel configuration")
		}
		item.Channel.Config = s.providers.PublicConfig(item.Channel.Kind, config)
		items = append(items, item.Channel)
	}
	return Page[NotificationChannel]{Items: items, Page: result.Page, PageSize: result.PageSize, Total: result.Total}, nil
}

func (s *notificationService) ListNotificationProviders(ctx context.Context, scopeID string) ([]NotificationProvider, error) {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationRead); err != nil {
		return nil, err
	}
	return s.providers.List(), nil
}

func (s *notificationService) CreateNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	rule, err := s.prepareNotificationRule(ctx, input)
	if err != nil {
		return NotificationRule{}, err
	}
	return s.store.CreateNotificationRule(ctx, rule)
}

func (s *notificationService) UpdateNotificationRule(ctx context.Context, id string, patch NotificationRulePatch) (NotificationRule, error) {
	if err := validateNotificationScope(ctx, patch.ScopeID, authorization.NotificationRuleManage); err != nil {
		return NotificationRule{}, err
	}
	store := s.store
	current, err := store.GetNotificationRule(ctx, patch.ScopeID, id)
	if err != nil {
		return NotificationRule{}, err
	}
	if patch.Revision != nil && *patch.Revision != current.Revision {
		return NotificationRule{}, ErrConflict
	}
	// Revoking channel use must never prevent stopping an existing rule.
	if patch.Status != nil && *patch.Status == "disabled" && patch == (NotificationRulePatch{ScopeID: patch.ScopeID, Status: patch.Status, Revision: patch.Revision}) {
		if err := store.DisableNotificationRule(ctx, patch.ScopeID, id, current.Revision); err != nil {
			return NotificationRule{}, err
		}
		current.Status = "disabled"
		current.Revision++
		current.UpdatedBy = authorization.ActorID(ctx)
		current.TargetCount = len(current.Targets)
		return current, nil
	}
	rule, err := s.prepareNotificationRule(ctx, patch.apply(current))
	if err != nil {
		return NotificationRule{}, err
	}
	if sameDeliverySettings(current, rule) {
		return store.UpdateNotificationRuleMetadata(ctx, rule)
	}
	return store.UpdateNotificationRule(ctx, rule)
}

// Compare persisted settings even when a client resubmits the entire form.
// ChannelKind is populated on reads only and is determined by ChannelID.
func sameDeliverySettings(a, b NotificationRule) bool {
	sameSchedule := func(x, y NotificationSchedule) bool {
		return slices.Equal(x.Days, y.Days) && slices.Equal(x.Dates, y.Dates) &&
			slices.Equal(x.DayNumbers, y.DayNumbers) && slices.Equal(x.Ranges, y.Ranges)
	}
	return a.Status == b.Status && a.ValidFrom == b.ValidFrom && a.ValidUntil == b.ValidUntil &&
		sameSchedule(a.activeSchedule(), b.activeSchedule()) && sameSchedule(a.ExceptionSchedule, b.ExceptionSchedule) &&
		slices.EqualFunc(a.Conditions, b.Conditions, func(x, y RuleCondition) bool {
			return x.JoinWithPrevious == y.JoinWithPrevious && x.Field == y.Field && x.LabelKey == y.LabelKey &&
				x.Operator == y.Operator && x.ValueMatch == y.ValueMatch && slices.Equal(x.Values, y.Values)
		}) &&
		slices.EqualFunc(a.Targets, b.Targets, func(x, y NotificationTarget) bool {
			return x.ChannelID == y.ChannelID && x.Enabled == y.Enabled && x.SubjectTemplate == y.SubjectTemplate &&
				x.BodyTemplate == y.BodyTemplate && x.BodyFormat == y.BodyFormat && slices.Equal(x.Recipients, y.Recipients) && maps.Equal(x.Tags, y.Tags)
		})
}

func (s *notificationService) ListNotificationRulesPage(ctx context.Context, scopeID, query string, page, pageSize int) (Page[NotificationRule], error) {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationRead); err != nil {
		return Page[NotificationRule]{}, err
	}
	result, err := s.store.ListNotificationRulesPage(ctx, scopeID, query, page, pageSize)
	for i := range result.Items {
		item := &result.Items[i]
		item.TargetCount = len(item.Targets)
		if item.Inherited || !hasNotificationGrant(ctx, authorization.NotificationRuleManage, item.ScopeID) {
			item.Targets = []NotificationTarget{}
		}
	}
	return result, err
}

func (s *notificationService) ListNotificationRecordsPage(ctx context.Context, scopeID, ruleID string, limit int, cursor *pagination.Position) ([]NotificationRecord, bool, error) {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationDeliveryRead); err != nil {
		return nil, false, err
	}
	store := s.store
	if cursor != nil && (cursor.CreatedAt.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, false, invalid("notification record cursor is invalid")
	}
	return store.ListNotificationRecordsPage(ctx, scopeID, ruleID, limit, cursor)
}

func (s *notificationService) DeleteNotificationRule(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationRuleManage); err != nil {
		return err
	}
	return s.store.DeleteNotificationRule(ctx, id, scopeID)
}

func (s *notificationService) prepareNotificationRule(ctx context.Context, input NotificationRule) (NotificationRule, error) {
	rule, err := normalizeNotificationRule(input)
	if err != nil {
		return NotificationRule{}, err
	}
	if err = validateNotificationScope(ctx, rule.ScopeID, authorization.NotificationRuleManage); err != nil {
		return NotificationRule{}, err
	}
	if !hasNotificationGrant(ctx, authorization.NotificationChannelUse, rule.ScopeID) {
		return NotificationRule{}, authorization.ErrForbidden
	}
	channels, err := s.channelStore()
	if err != nil {
		return NotificationRule{}, err
	}
	kinds := map[string]string{}
	for _, route := range rule.Targets {
		if _, ok := kinds[route.ChannelID]; !ok {
			channel, readErr := channels.GetAccessibleConfiguredChannel(ctx, route.ChannelID, rule.ScopeID)
			if readErr != nil {
				return NotificationRule{}, readErr
			}
			if channel.Channel.Status != "active" {
				return NotificationRule{}, ErrConflict
			}
			kinds[route.ChannelID] = channel.Channel.Kind
		}
		if err := validateRecipients(kinds[route.ChannelID], route.Recipients); err != nil {
			return NotificationRule{}, err
		}
	}
	return rule, nil
}

func validateChannelRate(limit int) error {
	if limit < 1 || limit > 1<<31-1 {
		return invalid("每分钟上限必须为 1 到 2147483647 之间的整数")
	}
	return nil
}

func (s *notificationService) CreateConfiguredChannel(ctx context.Context, item NotificationChannel, config map[string]string) (NotificationChannel, error) {
	item.ScopeID, item.Name = strings.TrimSpace(item.ScopeID), strings.TrimSpace(item.Name)
	item.Kind = strings.TrimSpace(item.Kind)
	if err := validateNotificationScope(ctx, item.ScopeID, authorization.NotificationChannelManage); err != nil {
		return NotificationChannel{}, err
	}
	if item.Name == "" || len(item.Name) > 120 {
		return NotificationChannel{}, invalid("channel name must contain 1 to 120 characters")
	}
	if err := s.providers.Validate(item.Kind, config); err != nil {
		return NotificationChannel{}, invalid(err.Error())
	}
	if item.Status == "" {
		item.Status = "active"
	}
	if item.Status != "active" && item.Status != "disabled" {
		return NotificationChannel{}, invalid("invalid channel status")
	}
	if item.RateLimitPerMinute == 0 {
		item.RateLimitPerMinute = DefaultChannelRateLimit
	}
	if err := validateChannelRate(item.RateLimitPerMinute); err != nil {
		return NotificationChannel{}, err
	}
	labels, err := normalizeLabels(item.Labels, true)
	if err != nil {
		return NotificationChannel{}, err
	}
	item.Labels = labels
	store, err := s.channelStore()
	if err != nil {
		return NotificationChannel{}, err
	}
	ciphertext, keyVersion, hash, err := s.encryptConfig(config)
	if err != nil {
		return NotificationChannel{}, err
	}
	created, err := store.CreateConfiguredChannel(ctx, item, ciphertext, keyVersion, hash)
	if err == nil {
		created.Config = s.providers.PublicConfig(created.Kind, config)
	}
	return created, err
}

func (s *notificationService) UpdateConfiguredChannel(ctx context.Context, id string, patch NotificationChannelPatch) (NotificationChannel, error) {
	scopeID := patch.ScopeID
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationChannelManage); err != nil {
		return NotificationChannel{}, err
	}
	store, err := s.channelStore()
	if err != nil {
		return NotificationChannel{}, err
	}
	current, err := store.GetConfiguredChannel(ctx, id, scopeID)
	if err != nil {
		return NotificationChannel{}, err
	}
	if current.Channel.ScopeID != scopeID {
		return NotificationChannel{}, authorization.ErrForbidden
	}
	if patch.Revision != current.Channel.Revision {
		return NotificationChannel{}, ErrConflict
	}
	currentConfig, err := decryptNotificationConfig(s.cipher, current)
	if err != nil {
		return NotificationChannel{}, fmt.Errorf("decrypt notification channel configuration")
	}
	if patch.RateLimitPerMinute != nil {
		if err := validateChannelRate(*patch.RateLimitPerMinute); err != nil {
			return NotificationChannel{}, err
		}
		current.Channel.RateLimitPerMinute = *patch.RateLimitPerMinute
	}
	merged := s.mergeChannelConfig(current.Channel.Kind, currentConfig, patch.Config, patch.ClearTLS)
	previousStatus := current.Channel.Status
	if err := s.providers.Validate(current.Channel.Kind, merged); err != nil {
		return NotificationChannel{}, invalid(err.Error())
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" || len(name) > 120 {
			return NotificationChannel{}, invalid("channel name must contain 1 to 120 characters")
		}
		current.Channel.Name = name
	}
	if patch.Status != nil {
		if *patch.Status != "active" && *patch.Status != "disabled" {
			return NotificationChannel{}, invalid("invalid channel status")
		}
		current.Channel.Status = *patch.Status
	}
	if patch.Labels != nil {
		current.Channel.Labels, err = normalizeLabels(*patch.Labels, true)
		if err != nil {
			return NotificationChannel{}, err
		}
	}
	if maps.Equal(currentConfig, merged) {
		if current.Channel.Status != previousStatus {
			updated, err := store.UpdateConfiguredChannel(ctx, current.Channel, nil, "", "")
			if err != nil {
				return NotificationChannel{}, err
			}
			updated.Config = s.providers.PublicConfig(updated.Kind, merged)
			return updated, nil
		}
		current.Channel.Config = s.providers.PublicConfig(current.Channel.Kind, merged)
		return store.UpdateChannelMetadata(ctx, current.Channel)
	}
	ciphertext, keyVersion, hash, err := s.encryptConfig(merged)
	if err != nil {
		return NotificationChannel{}, err
	}
	updated, err := store.UpdateConfiguredChannel(ctx, current.Channel, ciphertext, keyVersion, hash)
	if err != nil {
		return NotificationChannel{}, err
	}
	updated.Config = s.providers.PublicConfig(updated.Kind, merged)
	return updated, nil
}

func (s *notificationService) DeleteConfiguredChannel(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationChannelManage); err != nil {
		return err
	}
	store, err := s.channelStore()
	if err != nil {
		return err
	}
	return store.DeleteConfiguredChannel(ctx, id, scopeID)
}

func (s *notificationService) mergeChannelConfig(kind string, base, patch map[string]string, clearTLS bool) map[string]string {
	if clearTLS {
		base = maps.Clone(base)
		notification.ClearTLS(base)
	}
	return s.providers.MergeConfig(kind, base, patch)
}

func (s *notificationService) TestChannelDraft(ctx context.Context, draft NotificationChannelDraft) error {
	scopeID, kind, config := draft.ScopeID, strings.TrimSpace(draft.Kind), draft.Config
	if validateNotificationScope(ctx, scopeID, authorization.NotificationTest) != nil ||
		!hasNotificationGrant(ctx, authorization.NotificationChannelManage, scopeID) {
		return authorization.ErrForbidden
	}
	if draft.ChannelID != "" {
		store, err := s.channelStore()
		if err != nil {
			return err
		}
		current, err := store.GetConfiguredChannel(ctx, draft.ChannelID, scopeID)
		if err != nil {
			return err
		}
		if current.Channel.Revision != draft.Revision || current.Channel.Kind != kind {
			return ErrConflict
		}
		base, err := decryptNotificationConfig(s.cipher, current)
		if err != nil {
			return fmt.Errorf("decrypt notification channel configuration")
		}
		config = s.mergeChannelConfig(kind, base, config, draft.ClearTLS)
	}
	if err := s.providers.Validate(kind, config); err != nil {
		return invalid(err.Error())
	}
	if draft.ChannelID == "" {
		if err := s.store.ReserveChannelDraftTest(ctx, scopeID, kind); err != nil {
			return err
		}
	} else if err := s.store.ReserveChannelTest(ctx, draft.ChannelID); err != nil {
		return err
	}
	return s.sendChannelTest(ctx, kind, config)
}

func (s *notificationService) TestConfiguredChannel(ctx context.Context, scopeID, id string) error {
	if err := validateNotificationScope(ctx, scopeID, authorization.NotificationTest); err != nil {
		return err
	}
	store, err := s.channelStore()
	if err != nil {
		return err
	}
	item, err := store.GetConfiguredChannel(ctx, id, scopeID)
	if err != nil {
		return err
	}
	if item.Channel.Status != "active" {
		return ErrConflict
	}
	config, err := decryptNotificationConfig(s.cipher, item)
	if err != nil {
		return fmt.Errorf("decrypt notification channel configuration")
	}
	if err := store.ReserveChannelTest(ctx, id); err != nil {
		return err
	}
	start := time.Now()
	sendErr := s.sendChannelTest(ctx, item.Channel.Kind, config)
	result := ChannelConnectionTest{Status: "succeeded", Message: "测试通知已发送", CheckedAt: start.UTC(), LatencyMS: time.Since(start).Milliseconds()}
	if sendErr != nil {
		// sendChannelTest only exposes sanitized messages.
		result.Status, result.Message = "failed", sendErr.Error()
	}
	if err := store.RecordChannelTest(ctx, item.Channel, result); err != nil {
		return err
	}
	return sendErr
}

func (s *notificationService) sendChannelTest(ctx context.Context, kind string, config map[string]string) error {
	if s.tester == nil {
		return invalid("notification test sender is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := s.tester.Send(ctx, kind, config, "OpsSeek notification test", "This is a test notification from OpsSeek.")
	if err != nil {
		// Provider errors may include credentials or the target URL.
		if ctx.Err() == context.DeadlineExceeded {
			return invalid("连接测试超时，请检查网络和服务地址")
		}
		return invalid("测试通知发送失败，请检查服务地址、凭据和接收目标")
	}
	return nil
}

func (s *notificationService) channelStore() (notificationChannelStore, error) {
	if s.cipher == nil {
		return nil, invalid("notification configuration encryption is unavailable")
	}
	return s.store, nil
}

func (s *notificationService) encryptConfig(config map[string]string) ([]byte, string, string, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, "", "", err
	}
	ciphertext, keyVersion, err := s.cipher.Encrypt(encoded)
	if err != nil {
		return nil, "", "", fmt.Errorf("encrypt notification channel configuration")
	}
	hash := sha256.Sum256(encoded)
	return ciphertext, keyVersion, hex.EncodeToString(hash[:]), nil
}

func validateNotificationScope(ctx context.Context, scopeID string, permission authorization.Permission) error {
	filter, restricted := authorization.ScopeFilterFromContext(ctx)
	if strings.TrimSpace(scopeID) == "" || !restricted || filter.Permission != permission || !filter.Allows(scopeID) {
		return authorization.ErrForbidden
	}
	return nil
}

func hasNotificationGrant(ctx context.Context, permission authorization.Permission, scopeID string) bool {
	filter, ok := authorization.CapabilityFilterFromContext(ctx, permission)
	return ok && filter.Allows(scopeID)
}

func (s *notificationService) RetryNotification(ctx context.Context, scopeID, id string, attempt int) error {
	if validateNotificationScope(ctx, scopeID, authorization.NotificationRetry) != nil || !hasNotificationGrant(ctx, authorization.NotificationDeliveryRead, scopeID) {
		return authorization.ErrForbidden
	}
	if id == "" || attempt < 1 || attempt >= 10 {
		return invalid("无效的通知重试请求")
	}
	return s.store.RetryNotification(ctx, scopeID, id, attempt)
}
