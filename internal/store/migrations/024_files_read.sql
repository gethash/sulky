-- The files an agent read or edited (a read or edit tool call that
-- completed), one row per tool call and path as the agent named it, taken
-- from events.jsonl as the log is folded, so the rows come back when a
-- log is folded again. What the file held then is a cache: repo, rel,
-- size, mtime and hash are filled in by the daemon right after the call,
-- or later (hash NULL: not yet; '': too large or not a regular file).
-- The turn a row belongs to is the first session_turn at or after its seq.

CREATE TABLE file_read (
  session_id TEXT NOT NULL REFERENCES session(id),
  seq        INTEGER NOT NULL,           -- the envelope that completed the call
  path       TEXT NOT NULL,              -- as the agent named it
  kind       TEXT NOT NULL,              -- read | edit
  ts         INTEGER NOT NULL,
  repo_id    TEXT NOT NULL DEFAULT '',
  rel        TEXT NOT NULL DEFAULT '',   -- relative to the repo
  size       INTEGER NOT NULL DEFAULT 0,
  mtime      INTEGER NOT NULL DEFAULT 0, -- unix ms
  hash       TEXT,
  PRIMARY KEY (session_id, seq, path)
);
