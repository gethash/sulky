-- Held prompts become a list per session (the composer's queue): each has
-- its own id and a position; the daemon sends the first when its turn
-- ends or its limit resets, the rest wait for the next end. The one
-- prompt a session held before keeps its place as the first.

CREATE TABLE queued_prompt_new (
  id         TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES session(id),
  position   INTEGER NOT NULL,   -- order within the session, smallest first
  params     TEXT NOT NULL,      -- JSON: text and attachments
  not_before INTEGER NOT NULL,   -- unix seconds
  created_at INTEGER NOT NULL,   -- unix ms
  after_turn INTEGER NOT NULL DEFAULT 0
);
INSERT INTO queued_prompt_new(id, session_id, position, params, not_before, created_at, after_turn)
  SELECT lower(hex(randomblob(6))), session_id, 0, params, not_before, created_at, after_turn FROM queued_prompt;
DROP TABLE queued_prompt;
ALTER TABLE queued_prompt_new RENAME TO queued_prompt;
CREATE INDEX queued_prompt_session ON queued_prompt(session_id, position);

-- The agent's latest plan (ACP plan entries) as JSON, folded from the log
-- like the rest of the session's progress.
ALTER TABLE session ADD COLUMN plan TEXT;
