package inspection

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *store) createRunNotifications(ctx context.Context, tx pgx.Tx, runID string) error {
	event, err := scanEvent(tx.QueryRow(ctx, eventSelect+" WHERE id=$1", runID))
	if err != nil {
		return mapError(err)
	}
	rules, err := s.matchNotificationRules(ctx, tx, event)
	if err != nil {
		return err
	}
	for _, matched := range rules {
		for _, channel := range matched.ChannelTemplates {
			subject, message := renderNotificationTemplate(channel, event)
			if _, err := tx.Exec(ctx, `INSERT INTO inspection_run_notifications(run_id,scope_id,rule_id,channel_id,subject,message,body_format,max_attempts) VALUES($1::text,$2::text,$3::text,$4::text,$5,$6,$7,3) ON CONFLICT(run_id,rule_id,channel_id) DO NOTHING`, runID, event.ScopeID, matched.ID, channel.ChannelID, subject, message, channel.BodyFormat); err != nil {
				return mapError(err)
			}
		}
	}
	return nil
}

func (s *store) ClaimNotification(ctx context.Context, id, owner string, lease time.Duration) (NotificationJob, bool, error) {
	var item NotificationJob
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return item, false, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	err = tx.QueryRow(ctx, `WITH next AS (
		SELECT id,attempt>=max_attempts AS exhausted FROM inspection_run_notifications
		WHERE id=$3 AND ((status='queued' AND available_at<=now()) OR (status='leased' AND lease_expires_at<=now()))
		FOR UPDATE SKIP LOCKED
	), claimed AS (
		UPDATE inspection_run_notifications job SET
			status=CASE WHEN exhausted THEN 'failed' ELSE 'leased' END,
			attempt=job.attempt+CASE WHEN exhausted THEN 0 ELSE 1 END,
			lease_owner=CASE WHEN exhausted THEN '' ELSE $1 END,
			lease_expires_at=CASE WHEN NOT exhausted THEN now()+$2::interval END,
			completed_at=CASE WHEN exhausted THEN now() END,
			error_message=CASE WHEN exhausted THEN 'notification lease expired at retry limit' ELSE '' END,updated_at=now()
		FROM next WHERE job.id=next.id RETURNING job.*
	) SELECT id,scope_id,channel_id,subject,message,body_format,attempt,max_attempts FROM claimed WHERE status='leased'`,
		owner, lease.String(), id).Scan(&item.ID, &item.ScopeID, &item.ChannelID, &item.Subject, &item.Message, &item.BodyFormat, &item.Attempt, &item.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationJob{}, false, tx.Commit(ctx)
	}
	if err != nil {
		return NotificationJob{}, false, mapError(err)
	}
	ok, err := reserveChannel(ctx, tx, item.ChannelID)
	if err != nil {
		return NotificationJob{}, false, err
	}
	if !ok {
		_, err = tx.Exec(ctx, `UPDATE inspection_run_notifications SET status='queued',attempt=attempt-1,lease_owner='',lease_expires_at=NULL,available_at=date_trunc('minute',now())+interval '1 minute' WHERE id=$1`, id)
		if err != nil {
			return NotificationJob{}, false, err
		}
		return NotificationJob{}, false, tx.Commit(ctx)
	}
	return item, true, tx.Commit(ctx)
}

func notificationRetryDelay(attempt int, err error) time.Duration {
	delay := time.Second << (attempt - 1)
	var response *WebhookError
	if !errors.As(err, &response) {
		return delay
	}
	switch response.Status {
	case 408, 425, 429:
	default:
		if response.Status < 500 || response.Status >= 600 {
			return 0
		}
	}
	return max(delay, response.RetryAfter)
}

func (s *store) FinishNotification(ctx context.Context, job NotificationJob, owner string, sendErr error) error {
	status, delay := "succeeded", time.Duration(0)
	if sendErr != nil {
		status = "failed"
		if job.Attempt < job.MaxAttempts {
			delay = notificationRetryDelay(job.Attempt, sendErr)
			if delay > 0 {
				status = "queued"
			}
		}
	}
	tag, err := s.pool.Exec(ctx, `UPDATE inspection_run_notifications SET
		status=$4,lease_owner='',lease_expires_at=NULL,error_message=$5,updated_at=now(),
		available_at=CASE WHEN $4='queued' THEN now()+$6::interval ELSE available_at END,
		completed_at=CASE WHEN $4<>'queued' THEN now() END
		WHERE id=$1 AND lease_owner=$2 AND attempt=$3 AND status='leased' AND lease_expires_at>clock_timestamp()`,
		job.ID, owner, job.Attempt, status, errorText(sendErr), delay.String())
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
