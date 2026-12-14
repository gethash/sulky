-- Every plan window report with a utilization, for the pace of the current
-- window (account.usage readings). Rebuilt from the logs like plan_window;
-- a report folded again is the same row.
CREATE TABLE plan_reading (
  harness     TEXT NOT NULL,
  window      TEXT NOT NULL,
  ts          INTEGER NOT NULL,         -- when it was reported (unix ms)
  utilization REAL NOT NULL,
  resets_at   INTEGER NOT NULL DEFAULT 0, -- unix seconds
  session_id  TEXT NOT NULL,
  PRIMARY KEY (harness, window, ts)
);
