-- A session.start with after_setup while the workspace's setup runs: held
-- until the setup ends well, also across a restart (a failed setup keeps
-- it, a rerun that succeeds starts it). One per workspace; a newer one
-- replaces it.

CREATE TABLE pending_start (
  workspace_id TEXT PRIMARY KEY REFERENCES workspace(id),
  params       TEXT NOT NULL,      -- JSON: api.SessionStartParams
  created_at   INTEGER NOT NULL
);
