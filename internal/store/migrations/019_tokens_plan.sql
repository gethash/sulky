-- Tokens a turn spent, as the prompt's answer reports them (0: none).
ALTER TABLE session_turn ADD COLUMN input_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_turn ADD COLUMN output_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_turn ADD COLUMN cache_read_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_turn ADD COLUMN cache_write_tokens INTEGER NOT NULL DEFAULT 0;

-- A subscription's plan windows as the harness last reported them
-- (Claude: usage_update _meta["_claude/rateLimit"]), per harness and window;
-- the newest report wins, also when a log is folded again.
CREATE TABLE plan_window (
  harness        TEXT NOT NULL,
  window         TEXT NOT NULL,           -- five_hour, seven_day, …
  status         TEXT NOT NULL,           -- allowed | allowed_warning | rejected
  utilization    REAL NOT NULL DEFAULT 0,
  resets_at      INTEGER NOT NULL DEFAULT 0, -- unix seconds
  overage_status TEXT NOT NULL DEFAULT '',
  using_overage  INTEGER NOT NULL DEFAULT 0,
  surpassed      REAL NOT NULL DEFAULT 0,
  ts             INTEGER NOT NULL,        -- when it was reported (unix ms)
  session_id     TEXT NOT NULL,
  PRIMARY KEY (harness, window)
);
