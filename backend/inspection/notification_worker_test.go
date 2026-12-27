package inspection

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opsseek/backend/secret"
)

type cancelledNotificationStore struct {
	Store
	cancel                        context.CancelFunc
	finished                      bool
	finishContextErr, deliveryErr error
}

func (*cancelledNotificationStore) ClaimNotification(context.Context, string, string, time.Duration) (NotificationJob, bool, error) {
	return NotificationJob{ID: "notification", Attempt: 1, MaxAttempts: 3}, true, nil
}

func (s *cancelledNotificationStore) GetAccessibleConfiguredChannel(ctx context.Context, _, _ string) (encryptedChannel, error) {
	s.cancel()
	return encryptedChannel{}, ctx.Err()
}

func (s *cancelledNotificationStore) FinishNotification(ctx context.Context, _ NotificationJob, _ string, err error) error {
	s.finished, s.finishContextErr, s.deliveryErr = true, ctx.Err(), err
	return ctx.Err()
}

func TestCancelledNotificationStillFinishesLease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &cancelledNotificationStore{cancel: cancel}
	cipher, err := secret.NewLocalEncryptor(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := NewNotificationWorker(store, cipher, NotifySender{}, "worker", time.Minute).Process(ctx, "job")
	if !claimed || err != nil || !store.finished || store.finishContextErr != nil || !errors.Is(store.deliveryErr, context.Canceled) {
		t.Fatalf("claim=%v err=%v store=%+v", claimed, err, store)
	}
}

func TestNotificationMessagePreservesReport(t *testing.T) {
	message := notificationMessage(Run{Status: RunFailed, NotificationReason: "任务说明要求通知", ReportMarkdown: "## 已获得证据\n查询超时"}, Task{Name: "数据库状态"})
	for _, expected := range []string{"# 数据库状态", "执行状态：failed", "任务说明要求通知", "## 已获得证据"} {
		if !strings.Contains(message, expected) {
			t.Errorf("notification message does not contain %q: %s", expected, message)
		}
	}
}
