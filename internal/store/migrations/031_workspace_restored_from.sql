-- Archived workspaces keep a read-only history and can be restored
-- (workspace.restore): the restored one is a new workspace whose earlier
-- runs are those of the archived one it came from (NULL: none).
ALTER TABLE workspace ADD COLUMN restored_from TEXT;
