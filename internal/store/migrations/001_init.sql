-- Schema per docs/PROJECT.md §6.2, with additions marked (+).

CREATE TABLE project (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL,
  harness       TEXT NOT NULL,
  model         TEXT,
  mode          TEXT,                       -- (+) ACP session mode
  created_at    INTEGER NOT NULL,
  archived      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE repo (
  id            TEXT PRIMARY KEY,           -- "<project>/<name>"
  project_id    TEXT NOT NULL REFERENCES project(id),
  name          TEXT NOT NULL,
  path          TEXT NOT NULL,
  is_git        INTEGER NOT NULL,
  default_branch TEXT
);

CREATE TABLE workspace (
  id            TEXT PRIMARY KEY,
  project_id    TEXT NOT NULL REFERENCES project(id),
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL,              -- 'main' | 'worktree'
  path          TEXT NOT NULL,              -- (+) cwd for the agent
  port_base     INTEGER,
  created_at    INTEGER NOT NULL,
  archived_at   INTEGER,
  UNIQUE (project_id, name)                 -- (+)
);

CREATE TABLE workspace_repo (
  workspace_id  TEXT NOT NULL REFERENCES workspace(id),
  repo_id       TEXT NOT NULL REFERENCES repo(id),
  path          TEXT NOT NULL,
  branch        TEXT,
  is_worktree   INTEGER NOT NULL DEFAULT 0, -- (+)
  PRIMARY KEY (workspace_id, repo_id)
);

CREATE TABLE session (
  id             TEXT PRIMARY KEY,
  workspace_id   TEXT NOT NULL REFERENCES workspace(id),
  harness        TEXT NOT NULL,
  harness_version TEXT,
  adapter_version TEXT,
  model          TEXT,
  mode           TEXT,                      -- (+)
  auth_mode      TEXT NOT NULL,
  acp_session_id TEXT,
  resume_hint    TEXT,
  driver         TEXT NOT NULL,
  state          TEXT NOT NULL,
  state_since    INTEGER NOT NULL,
  last_event_seq INTEGER NOT NULL DEFAULT 0,
  last_summary   TEXT,
  last_error     TEXT,                      -- (+)
  pid            INTEGER,
  exit_code      INTEGER,
  created_at     INTEGER NOT NULL,
  ended_at       INTEGER
);

CREATE TABLE event (
  session_id    TEXT NOT NULL REFERENCES session(id),
  seq           INTEGER NOT NULL,
  ts            INTEGER NOT NULL,
  direction     TEXT NOT NULL,
  method        TEXT,
  kind          TEXT,                       -- (+) normalized kind for UIs
  summary       TEXT,
  PRIMARY KEY (session_id, seq)
);

CREATE TABLE approval (
  id            TEXT PRIMARY KEY,           -- "<session>:<seq>"
  session_id    TEXT NOT NULL REFERENCES session(id),
  request_seq   INTEGER NOT NULL,           -- (+)
  rpc_id        TEXT NOT NULL,              -- (+) raw JSON-RPC id of the request
  requested_at  INTEGER NOT NULL,
  tool_kind     TEXT,
  title         TEXT,
  detail        TEXT,
  options       TEXT,                       -- (+) JSON array of offered options
  decision      TEXT,
  decided_by    TEXT,
  decided_at    INTEGER
);

CREATE INDEX session_state ON session(state, state_since);
CREATE INDEX session_ws ON session(workspace_id, created_at);
CREATE INDEX approval_open ON approval(decision) WHERE decision IS NULL;
