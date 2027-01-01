-- Do not discard pending reports on rollback.
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM inspection_notification_outbox) THEN
    RAISE EXCEPTION 'Drain notification outbox before rollback';
  END IF;
END $$;
CREATE OR REPLACE VIEW inspection_events AS
SELECT r.*,
       CASE WHEN r.trigger <> 'schedule' THEN 'skipped'
            ELSE (SELECT CASE
                    WHEN count(*) = 0 THEN 'unmatched'
                    WHEN bool_and(n.status='queued' AND n.attempt=0) THEN 'pending'
                    WHEN bool_or(n.status IN ('queued','leased')) THEN 'sending'
                    WHEN bool_and(n.status='succeeded') THEN 'sent'
                    WHEN bool_and(n.status='failed') THEN 'failed'
                    ELSE 'partial_failed'
                  END
                  FROM inspection_run_notifications n WHERE n.run_id=r.id)
       END AS notification_status
FROM inspection_results r WHERE r.trigger<>'debug';

DROP TABLE inspection_notification_outbox;
ALTER TABLE notification_channels DROP COLUMN delivery_updated_at;
UPDATE inspection_run_notifications SET status='failed' WHERE status='skipped';
ALTER TABLE inspection_run_notifications DROP CONSTRAINT inspection_run_notifications_status_check,
    ADD CONSTRAINT inspection_run_notifications_status_check
      CHECK(status IN ('queued','leased','succeeded','failed'));
ALTER TABLE inspection_runs DROP COLUMN notification_dispatch_failed;
