-- An account has several limits, each with its windows: Codex' main limit
-- and its model-specific ones (rateLimitsByLimitId), Antigravity's model
-- groups, Claude's weeks for Opus and Sonnet. limit_id names the limit
-- ('' = the account's main one), limit_name says it for people, and
-- window_secs is the window's length (0: unknown). Rows from before were
-- of the main limit, but for Claude's weeks of one model, which become
-- their own limits as the supervisor writes them now; known windows get
-- their length.
CREATE TABLE plan_window_new (
  harness        TEXT NOT NULL,
  limit_id       TEXT NOT NULL DEFAULT '',
  window         TEXT NOT NULL,           -- five_hour, seven_day, …
  limit_name     TEXT NOT NULL DEFAULT '',
  window_secs    INTEGER NOT NULL DEFAULT 0,
  status         TEXT NOT NULL,           -- allowed | allowed_warning | rejected
  utilization    REAL NOT NULL DEFAULT 0,
  resets_at      INTEGER NOT NULL DEFAULT 0, -- unix seconds
  overage_status TEXT NOT NULL DEFAULT '',
  using_overage  INTEGER NOT NULL DEFAULT 0,
  surpassed      REAL NOT NULL DEFAULT 0,
  ts             INTEGER NOT NULL,        -- when it was reported (unix ms)
  session_id     TEXT NOT NULL,
  PRIMARY KEY (harness, limit_id, window)
);
INSERT INTO plan_window_new(harness, limit_id, window, limit_name, window_secs, status, utilization, resets_at,
    overage_status, using_overage, surpassed, ts, session_id)
  SELECT harness,
    CASE window WHEN 'seven_day_opus' THEN 'opus' WHEN 'seven_day_sonnet' THEN 'sonnet' ELSE '' END, window,
    CASE window WHEN 'seven_day_opus' THEN 'Opus' WHEN 'seven_day_sonnet' THEN 'Sonnet' ELSE '' END,
    CASE WHEN window = 'five_hour' THEN 18000 WHEN window LIKE 'seven\_day%' ESCAPE '\' THEN 604800 ELSE 0 END,
    status, utilization, resets_at, overage_status, using_overage, surpassed, ts, session_id
  FROM plan_window;
DROP TABLE plan_window;
ALTER TABLE plan_window_new RENAME TO plan_window;

CREATE TABLE plan_reading_new (
  harness     TEXT NOT NULL,
  limit_id    TEXT NOT NULL DEFAULT '',
  window      TEXT NOT NULL,
  ts          INTEGER NOT NULL,         -- when it was reported (unix ms)
  utilization REAL NOT NULL,
  resets_at   INTEGER NOT NULL DEFAULT 0, -- unix seconds
  session_id  TEXT NOT NULL,
  PRIMARY KEY (harness, limit_id, window, ts)
);
INSERT INTO plan_reading_new(harness, limit_id, window, ts, utilization, resets_at, session_id)
  SELECT harness, CASE window WHEN 'seven_day_opus' THEN 'opus' WHEN 'seven_day_sonnet' THEN 'sonnet' ELSE '' END,
    window, ts, utilization, resets_at, session_id FROM plan_reading;
DROP TABLE plan_reading;
ALTER TABLE plan_reading_new RENAME TO plan_reading;
