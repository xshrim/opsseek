package inspection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"
	"time"

	"opsseek/backend/secret"
)

var errChannelChanged = errors.New("通道已停用或配置版本已变更，已停止投递")

// NotificationWorker delivers reports after the inspection result is durable.
// A notification failure therefore never discards the report or re-runs AI work.
type NotificationWorker struct {
	store  Store
	cipher secret.Cipher
	sender NotificationTester
	owner  string
	lease  time.Duration
}

func NewNotificationWorker(store Store, cipher secret.Cipher, sender NotificationTester, owner string, lease time.Duration) *NotificationWorker {
	if lease <= 0 {
		lease = 45 * time.Second
	}
	return &NotificationWorker{store: store, cipher: cipher, sender: sender, owner: owner, lease: lease}
}

func (w *NotificationWorker) Process(ctx context.Context, id string) (bool, error) {
	if w == nil || w.store == nil || w.cipher == nil || w.sender == nil {
		return false, fmt.Errorf("inspection notification worker dependencies are unavailable")
	}
	// Reserve time for recording the result before the lease can be reclaimed.
	sendCtx, stop := context.WithTimeout(ctx, w.lease-w.lease/5)
	defer stop()
	job, claimed, err := w.store.ClaimNotification(sendCtx, id, w.owner, w.lease)
	if err != nil || !claimed {
		return claimed, err
	}
	err = w.deliver(sendCtx, job)
	if errors.Is(err, ErrChannelLimit) {
		return true, nil
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), min(10*time.Second, w.lease/5))
	defer cancel()
	return true, w.store.FinishNotification(finishCtx, job, w.owner, err)
}

func (w *NotificationWorker) deliver(ctx context.Context, job NotificationJob) error {
	channel, err := w.store.GetAccessibleConfiguredChannel(ctx, job.ChannelID, job.ScopeID)
	if err != nil {
		return err
	}
	if channel.Channel.Status != "active" || channel.Channel.ConfigVersion != job.ConfigVersion {
		return errChannelChanged
	}
	config, err := decryptNotificationConfig(w.cipher, channel)
	if err != nil {
		return fmt.Errorf("decrypt notification channel configuration: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(job.Recipients) > 0 {
		key := recipientKey(channel.Channel.Kind)
		if key == "" {
			return errChannelChanged
		}
		config[key] = job.Recipients[0]
	}
	if err := w.store.StartNotificationAttempt(ctx, job, w.owner, channel.Channel.Name, channel.Channel.Kind, maskedTargets(channel.Channel.Kind, config)); err != nil {
		return err
	}
	config["__body_format"] = job.BodyFormat
	config["__delivery_id"] = job.ID
	if len(job.Tags) > 0 && channel.Channel.Kind == "webhook" {
		encoded, marshalErr := json.Marshal(job.Tags)
		if marshalErr != nil {
			return fmt.Errorf("encode notification tags: %w", marshalErr)
		}
		config["__tags"] = string(encoded)
	} else if len(job.Tags) > 0 {
		job.Message = taggedMessage(job)
	}
	return w.sender.Send(ctx, channel.Channel.Kind, config, job.Subject, job.Message)
}

// Text-only providers have no separate metadata field.
func taggedMessage(job NotificationJob) string {
	lines := make([]string, 0, len(job.Tags))
	for _, key := range slices.Sorted(maps.Keys(job.Tags)) {
		lines = append(lines, key+": "+job.Tags[key])
	}
	prefix := strings.Join(lines, "\n")
	if job.BodyFormat == "html" {
		return "<pre>" + html.EscapeString(prefix) + "</pre>" + job.Message
	}
	return prefix + "\n\n" + job.Message
}

func decryptNotificationConfig(cipher secret.Cipher, item encryptedChannel) (map[string]string, error) {
	encoded, err := cipher.Decrypt(item.Ciphertext, item.KeyVersion)
	if err != nil {
		return nil, err
	}
	config := map[string]string{}
	if err := json.Unmarshal(encoded, &config); err != nil {
		return nil, err
	}
	return config, nil
}
