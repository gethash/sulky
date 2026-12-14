-- Workspace concept 2026-12-07: titles, who created a branch, terminal
-- titles and turns taken in a shared folder.

-- The title a workspace shows: set by the person (workspace.rename,
-- title_by_person = 1) or following the agent's title of its newest
-- session while the person set none.
ALTER TABLE workspace ADD COLUMN title TEXT;
ALTER TABLE workspace ADD COLUMN title_by_person INTEGER NOT NULL DEFAULT 0;
UPDATE workspace SET title = (SELECT s.title FROM session s WHERE s.workspace_id = workspace.id
  AND s.title IS NOT NULL AND s.title != '' ORDER BY s.created_at DESC LIMIT 1);

-- Whether sulky created the workspace's branch: only such a branch is ever
-- deleted (archive, prune). Until now every worktree branch was
-- sulky/<name> and made by sulky, also one reused from an archived
-- workspace of that name.
ALTER TABLE workspace_repo ADD COLUMN created_branch INTEGER NOT NULL DEFAULT 0;
UPDATE workspace_repo SET created_branch = 1 WHERE is_worktree = 1 AND branch LIKE 'sulky/%';

-- A terminal's title (terminal.rename), by terminal id
-- "<workspace-id>:<name>"; it outlives the daemon and the terminal's shim.
CREATE TABLE terminal_title (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  title        TEXT NOT NULL
);

-- A snapshot taken while another workspace with a live session worked in
-- the same folder: it holds that agent's edits too.
ALTER TABLE snapshot ADD COLUMN shared INTEGER NOT NULL DEFAULT 0;

-- The branch a pull request was opened from: a main or direct workspace
-- works on whatever branch its folder has checked out, so its pull request
-- shows only while that is the branch.
ALTER TABLE workspace_repo ADD COLUMN pr_branch TEXT;
UPDATE workspace_repo SET pr_branch = branch WHERE pr_number IS NOT NULL;
