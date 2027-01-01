-- The report is the immutable event payload. Only queue its reference.
CREATE TABLE inspection_notification_outbox (
    run_id text PRIMARY KEY REFERENCES inspection_runs(id) ON DELETE CASCADE,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX inspection_outbox_due ON inspection_notification_outbox(available_at,run_id);

ALTER TABLE notification_channels ADD COLUMN delivery_updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE inspection_run_notifications
    DROP CONSTRAINT inspection_run_notifications_status_check,
    ADD CONSTRAINT inspection_run_notifications_status_check
      CHECK(status IN ('queued','leased','succeeded','failed','skipped'));
ALTER TABLE inspection_runs ADD COLUMN notification_dispatch_failed boolean NOT NULL DEFAULT false;
CREATE INDEX inspection_dispatch_failed ON inspection_runs(id) WHERE notification_dispatch_failed;
CREATE OR REPLACE VIEW inspection_events AS
SELECT r.*,
       CASE WHEN r.trigger <> 'schedule' THEN 'skipped'
            WHEN EXISTS (SELECT 1 FROM inspection_notification_outbox o WHERE o.run_id=r.id) THEN 'pending'
            WHEN EXISTS (SELECT 1 FROM inspection_runs i WHERE i.id=r.id AND i.notification_dispatch_failed) THEN 'failed'
            ELSE (SELECT CASE
                    WHEN count(*) = 0 THEN 'unmatched'
                    WHEN bool_and(n.status='queued' AND n.attempt=0) THEN 'pending'
                    WHEN bool_or(n.status IN ('queued','leased')) THEN 'sending'
                    WHEN bool_and(n.status='succeeded') THEN 'sent'
                    WHEN bool_and(n.status IN ('failed','skipped')) THEN 'failed'
                    ELSE 'partial_failed'
                  END
                  FROM inspection_run_notifications n WHERE n.run_id=r.id)
       END AS notification_status
FROM inspection_results r WHERE r.trigger<>'debug';
