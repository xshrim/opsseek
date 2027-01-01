package inspection

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const dispatchLimit = 6

// Charge the attempt before rendering. A cancelled transaction or a worker
// crash leaves a bounded retry, including a final cleanup after attempt six.
func (s *store) DispatchNotification(ctx context.Context) (bool, error) {
	var id string
	var attempt int
	var until time.Time
	err := s.pool.QueryRow(ctx, `WITH due AS (
 SELECT run_id FROM inspection_notification_outbox WHERE available_at<=now()
 ORDER BY available_at,run_id LIMIT 1 FOR UPDATE SKIP LOCKED
 ) UPDATE inspection_notification_outbox o SET attempts=o.attempts+1,
 available_at=clock_timestamp()+interval '40 seconds' FROM due
 WHERE o.run_id=due.run_id RETURNING o.run_id,o.attempts,o.available_at`).Scan(&id, &attempt, &until)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	dispatchErr := context.DeadlineExceeded
	if attempt <= dispatchLimit {
		work, cancel := context.WithTimeout(ctx, 24*time.Second)
		defer cancel()
		dispatchErr = pgx.BeginTxFunc(work, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(work, `SET LOCAL statement_timeout='10s'`); err != nil {
				return err
			}
			// Dequeue and insert all deliveries atomically. Keep the row locked
			// so a competing dispatcher cannot claim it during this transaction.
			tag, err := tx.Exec(work, `DELETE FROM inspection_notification_outbox
       WHERE run_id=$1 AND attempts=$2 AND available_at=$3`, id, attempt, until)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return s.createRunNotifications(work, tx, id)
		})
		if dispatchErr == nil {
			return true, nil
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	if attempt < dispatchLimit {
		delay := time.Second << (attempt - 1)
		_, err = s.pool.Exec(finish, `UPDATE inspection_notification_outbox SET available_at=clock_timestamp()+$4::interval
    WHERE run_id=$1 AND attempts=$2 AND available_at=$3`, id, attempt, until, delay.String())
	} else {
		_, err = s.pool.Exec(finish, `WITH expired AS (
    DELETE FROM inspection_notification_outbox WHERE run_id=$1 AND attempts=$2 AND available_at=$3 RETURNING run_id
   ) UPDATE inspection_runs SET notification_dispatch_failed=true,notification_skip_reason='通知任务创建失败，已达到重试上限。'
   WHERE id IN (SELECT run_id FROM expired)`, id, attempt, until)
	}
	return true, errors.Join(dispatchErr, err)
}

func (s *store) RedispatchNotification(ctx context.Context, scope, id string) error {
	tag, err := s.pool.Exec(ctx, `WITH eligible AS (
 UPDATE inspection_runs r SET notification_dispatch_failed=false,notification_skip_reason=''
 WHERE id=$1 AND scope_id=$2 AND status='succeeded' AND trigger='schedule' AND notification_dispatch_failed
 AND NOT EXISTS (SELECT 1 FROM inspection_run_notifications WHERE run_id=r.id)
 RETURNING id
 ) INSERT INTO inspection_notification_outbox(run_id) SELECT id FROM eligible`, id, scope)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
