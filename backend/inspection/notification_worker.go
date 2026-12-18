package inspection

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"opsseek/backend/secret"
)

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
	job, claimed, err := w.store.ClaimNotification(ctx, id, w.owner, w.lease)
	if err != nil || !claimed {
		return claimed, err
	}
	run, task, _, err := w.store.GetRun(ctx, job.RunID)
	if err == nil {
		var channel encryptedChannel
		channel, err = w.store.GetAccessibleConfiguredChannel(ctx, job.ChannelID, job.ScopeID)
		if err == nil && channel.Channel.Status != "active" {
			err = fmt.Errorf("notification channel is disabled")
		}
		if err == nil {
			config, decodeErr := decryptNotificationConfig(w.cipher, channel)
			if decodeErr != nil {
				err = fmt.Errorf("decrypt notification channel configuration: %w", decodeErr)
			} else {
				config["__body_format"] = job.BodyFormat
				subject, message := job.Subject, job.Message
				if strings.TrimSpace(subject) == "" {
					subject = "OpsSeek 巡检报告 · " + task.Name
				}
				if strings.TrimSpace(message) == "" {
					message = notificationMessage(run, task)
				}
				_, _, _, err = w.sender.Send(ctx, channel.Channel.Kind, config, subject, message)
			}
		}
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return true, w.store.FinishNotification(finishCtx, job.ID, w.owner, err)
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

func notificationMessage(run Run, task Task) string {
	parts := []string{"# " + task.Name, "", "执行状态：" + run.Status}
	if strings.TrimSpace(run.NotificationReason) != "" {
		parts = append(parts, "通知原因："+run.NotificationReason)
	}
	if strings.TrimSpace(run.ReportMarkdown) != "" {
		parts = append(parts, "", run.ReportMarkdown)
	} else if strings.TrimSpace(run.ErrorMessage) != "" {
		parts = append(parts, "", "执行错误："+run.ErrorMessage)
	}
	return strings.Join(parts, "\n")
}
