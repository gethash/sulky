-- Since when a workspace is in its state (a failed setup's time survives a
-- daemon restart, unlike its terminal), and the state entry a notification
-- was last sent for, as notified_since does for sessions.

ALTER TABLE workspace ADD COLUMN state_since INTEGER;
ALTER TABLE workspace ADD COLUMN notified_since INTEGER;
