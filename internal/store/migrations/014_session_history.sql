-- The status changes of every session (project.activity), derived from
-- events.jsonl by the same pass that indexes transcripts for search; so
-- the search index is built again too, for both to start together.

CREATE TABLE session_history (
  session_id TEXT NOT NULL REFERENCES session(id),
  seq        INTEGER NOT NULL,
  ts         INTEGER NOT NULL,   -- unix ms of the envelope
  state      TEXT NOT NULL,      -- a status, or "ended": the process ended there
  PRIMARY KEY (session_id, seq, state)
);

DELETE FROM search_doc;
DELETE FROM search_progress;
