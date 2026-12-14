-- An edit row a shell call wrote (the daemon's before and after pictures
-- of the folder), not one an edit tool call named: a turn's file count
-- adds the files only shell calls wrote. Rows from before are 0: shell
-- writes recorded until then do not count.
ALTER TABLE file_read ADD COLUMN shell INTEGER NOT NULL DEFAULT 0;
