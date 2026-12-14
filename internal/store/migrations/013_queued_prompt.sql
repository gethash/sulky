-- A prompt held back until a session's rate limit resets (session.prompt
-- with after_reset): one per session, sent by the daemon at not_before
-- (unix seconds), also after a restart.

CREATE TABLE queued_prompt (
  session_id TEXT PRIMARY KEY REFERENCES session(id),
  params     TEXT NOT NULL,      -- JSON: text and attachments
  not_before INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
