-- When a rate limit ends (unix seconds, as the agent reports it; NULL when
-- the session is not rate limited or the agent gives no time), and the
-- task of the subagent that asked for an approval (NULL: the agent itself).

ALTER TABLE session ADD COLUMN rate_limit_resets_at INTEGER;
ALTER TABLE approval ADD COLUMN subagent TEXT;
