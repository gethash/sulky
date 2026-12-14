-- What a client needs to say an error in its own language (internal/msg):
-- the id and values of a session's last error and of a workspace's state
-- detail, as JSON beside the English text. NULL: none (an agent's own
-- error text, or a state from before).
ALTER TABLE session ADD COLUMN last_error_message TEXT;
ALTER TABLE workspace ADD COLUMN state_message TEXT;
