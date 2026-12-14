-- Snapshots of a workspace's working tree at turn boundaries: one before a
-- prompt goes out (kind start) and one when a turn ends (kind end, seq =
-- the envelope that ended it, as in session_turn). The commits live in the
-- repos on refs/sulky/snapshots/<workspace>; these rows say what each is.
-- A turn's own changes are the diff from the snapshot before its end
-- snapshot to that one; blame over the chain says which turn wrote a line.

CREATE TABLE snapshot (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  workspace_id TEXT NOT NULL REFERENCES workspace(id),
  session_id   TEXT NOT NULL REFERENCES session(id),
  kind         TEXT NOT NULL,              -- start | end
  seq          INTEGER NOT NULL DEFAULT 0, -- end: the envelope that ended the turn
  ts           INTEGER NOT NULL
);
CREATE INDEX snapshot_ws ON snapshot(workspace_id, id);

CREATE TABLE snapshot_repo (
  snapshot_id INTEGER NOT NULL REFERENCES snapshot(id),
  repo_id     TEXT NOT NULL,
  commit_sha  TEXT NOT NULL,
  PRIMARY KEY (snapshot_id, repo_id)
);

-- The envelope that began a turn (0 for turns recorded before).
ALTER TABLE session_turn ADD COLUMN start_seq INTEGER NOT NULL DEFAULT 0;
