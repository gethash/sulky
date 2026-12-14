-- The commit an archived workspace's worktree had checked out when it was
-- archived (NULL: archived before sulky recorded it, or no worktree).
-- workspace.restore continues the old branch only while it still holds
-- that work: a branch of the same name made since is another's.
ALTER TABLE workspace_repo ADD COLUMN head TEXT;
