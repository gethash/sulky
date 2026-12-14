-- The state entry (state_since) a notification was last sent for, so a
-- daemon restart does not notify every waiting session again.

ALTER TABLE session ADD COLUMN notified_since INTEGER;
