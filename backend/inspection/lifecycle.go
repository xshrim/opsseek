package inspection

import (
	"context"
	"opsseek/backend/authorization"
	"opsseek/backend/capability"
)

func (s *Service) DeleteTask(ctx context.Context, scopeID, id string) error {
	if scopeID == "" || !allowsScope(ctx, scopeID) {
		return authorization.ErrForbidden
	}
	return s.store.DeleteTask(ctx, scopeID, id)
}

func (s *store) DeleteTask(ctx context.Context, scopeID, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err = capability.Lock(ctx, tx); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE inspection_tasks SET deleted_at=now(),next_run_at=NULL,updated_at=now() WHERE id=$1::text AND scope_id=$2::text AND deleted_at IS NULL`, id, scopeID)
	if err != nil {
		return mapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	// ClaimJob takes the job row lock too. A leased execution finishes; only
	// jobs that have not been claimed are cancelled here.
	_, err = tx.Exec(ctx, `WITH cancelled AS (
 UPDATE inspection_jobs j SET status='failed',error_code='task_deleted',error_message='巡检任务已删除',completed_at=now(),updated_at=now()
 FROM inspection_runs r WHERE j.run_id=r.id AND r.task_id=$1::text AND j.status='queued' RETURNING j.run_id
), closed AS (UPDATE inspection_runs SET status='cancelled',error_code='task_deleted',error_message='巡检任务已删除',completed_at=now(),updated_at=now() WHERE id IN (SELECT run_id FROM cancelled) RETURNING id) UPDATE inspection_run_targets SET status='cancelled',error_code='task_deleted',updated_at=now() WHERE run_id IN (SELECT id FROM closed) AND status='pending'`, id)
	if err != nil {
		return mapError(err)
	}
	return tx.Commit(ctx)
}
