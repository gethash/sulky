-- A pull request an agent proposed through sulky's MCP tool pull_request:
-- it waits in the inbox until the person opens it (workspace.pr takes its
-- title and body) or declines it (inbox.acknowledge). One per workspace; a
-- newer one replaces it.

CREATE TABLE pr_proposal (
  workspace_id TEXT PRIMARY KEY REFERENCES workspace(id),
  session_id   TEXT NOT NULL DEFAULT '',
  title        TEXT NOT NULL,
  body         TEXT NOT NULL DEFAULT '',
  draft        INTEGER NOT NULL DEFAULT 0,
  created_at   INTEGER NOT NULL
);
