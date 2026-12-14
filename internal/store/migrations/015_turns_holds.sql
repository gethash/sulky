-- What the macOS app's boards need from the fold and the store (phase 7,
-- round R1):
--
-- The running turn's start and the files the last turn changed, folded
-- from the log like the rest of the session's progress.
ALTER TABLE session ADD COLUMN turn_started_at INTEGER;  -- unix ms; NULL: no turn runs
ALTER TABLE session ADD COLUMN turn_files INTEGER;       -- files the current or last turn edited
ALTER TABLE session ADD COLUMN turn_tools INTEGER;       -- tool calls of the current or last turn

-- A prompt held back until the running turn ends (session.prompt with
-- after_turn) shares the queue with one held until a rate limit resets.
ALTER TABLE queued_prompt ADD COLUMN after_turn INTEGER NOT NULL DEFAULT 0;

-- One row per finished turn (or run the agent started itself): the
-- context and cost the agent reported after it and the files it edited.
-- Derived from events.jsonl by the pass that indexes transcripts, so the
-- index is built again to fill it for older sessions.
CREATE TABLE session_turn (
  session_id    TEXT NOT NULL REFERENCES session(id),
  seq           INTEGER NOT NULL,  -- the envelope that ended the turn
  ts            INTEGER NOT NULL,  -- unix ms
  started_at    INTEGER NOT NULL,  -- unix ms; 0: unknown
  context_used  INTEGER NOT NULL DEFAULT 0,
  context_size  INTEGER NOT NULL DEFAULT 0,
  cost          REAL NOT NULL DEFAULT 0,
  cost_currency TEXT NOT NULL DEFAULT '',
  files         INTEGER NOT NULL DEFAULT 0,
  tools         INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (session_id, seq)
);
CREATE INDEX session_turn_ts ON session_turn(ts);
-- Where the index pass last stopped: whether the agent marks the end of
-- its runs, and the session's status. A pass that starts there needs both
-- to see a run the agent starts itself as a turn.
CREATE TABLE session_turn_state (
  session_id  TEXT PRIMARY KEY REFERENCES session(id),
  closes_runs INTEGER NOT NULL DEFAULT 0,
  status      TEXT NOT NULL DEFAULT ''
);

-- Inbox entries put aside by a person: snoozed until an event or a time,
-- or acknowledged until new activity. entry is api.InboxEntry.ID; since
-- is the entry's since when it was put aside: a new one means new
-- activity, which ends the hold.
CREATE TABLE inbox_hold (
  entry      TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,      -- snooze | acknowledge
  since      INTEGER NOT NULL,
  until_kind TEXT NOT NULL DEFAULT '',  -- reset | checks | session | time
  until_ref  TEXT NOT NULL DEFAULT '',  -- the session waited for (session)
  until_at   INTEGER NOT NULL DEFAULT 0,  -- unix seconds (time, reset)
  created_at INTEGER NOT NULL
);

-- A pull request's checks and whether it can be merged, from the forge;
-- pr_since is when its state or checks last changed, pr_opened_at when
-- sulky opened or found it (unix ms).
ALTER TABLE workspace_repo ADD COLUMN pr_checks TEXT;
ALTER TABLE workspace_repo ADD COLUMN pr_mergeable INTEGER;
ALTER TABLE workspace_repo ADD COLUMN pr_since INTEGER;
ALTER TABLE workspace_repo ADD COLUMN pr_opened_at INTEGER;

DELETE FROM search_doc;
DELETE FROM search_progress;
