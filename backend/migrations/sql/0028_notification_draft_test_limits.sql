-- Unsaved channels have no channel ID. Never persist draft configuration.
CREATE TABLE notification_draft_test_limits (
    scope_id text NOT NULL REFERENCES scopes(id) ON DELETE CASCADE,
    kind text NOT NULL,
    window_started_at timestamptz NOT NULL,
    attempts integer NOT NULL CHECK (attempts > 0),
    PRIMARY KEY (scope_id, kind)
);
