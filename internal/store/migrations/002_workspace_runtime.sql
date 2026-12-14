-- M3: workspace runtime (setup state, base branch per repo, unique port
-- blocks) and names unique only among active workspaces, so a name can be
-- reused after archiving. SQLite cannot drop a table constraint, so the
-- workspace table is rebuilt (the runner disables foreign keys meanwhile
-- and runs foreign_key_check before committing).

CREATE TABLE workspace_new (
  id            TEXT PRIMARY KEY,
  project_id    TEXT NOT NULL REFERENCES project(id),
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL,              -- 'main' | 'worktree'
  path          TEXT NOT NULL,
  port_base     INTEGER,
  state         TEXT NOT NULL DEFAULT 'ready', -- ready | setting_up | error | archived
  state_detail  TEXT,
  created_at    INTEGER NOT NULL,
  archived_at   INTEGER
);
INSERT INTO workspace_new(id,project_id,name,kind,path,port_base,state,created_at,archived_at)
  SELECT id,project_id,name,kind,path,port_base,
         CASE WHEN archived_at IS NULL THEN 'ready' ELSE 'archived' END,
         created_at,archived_at
  FROM workspace;
DROP TABLE workspace;
ALTER TABLE workspace_new RENAME TO workspace;

CREATE UNIQUE INDEX workspace_name ON workspace(project_id, name) WHERE archived_at IS NULL;
CREATE UNIQUE INDEX workspace_port ON workspace(port_base) WHERE archived_at IS NULL AND port_base IS NOT NULL;

ALTER TABLE workspace_repo ADD COLUMN base TEXT; -- branch/commit the worktree was created from
