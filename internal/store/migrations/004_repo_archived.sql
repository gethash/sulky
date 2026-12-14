-- Repos removed from config.toml are archived, not deleted: workspaces that
-- still have a worktree of them reference the row.

ALTER TABLE repo ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
