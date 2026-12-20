-- Who archived a workspace: NULL the person, 'auto' the daemon's sweep
-- under the project's archive_landed.
ALTER TABLE workspace ADD COLUMN archived_by TEXT;
