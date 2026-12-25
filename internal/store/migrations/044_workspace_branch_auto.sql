-- branch_auto: the workspace was created with nothing typed, so its folder
-- and its branch sulky/<word> carry a word from sulky's list; the first
-- prompt renames the branch once. Cleared when an agent first starts.
ALTER TABLE workspace ADD COLUMN branch_auto INTEGER NOT NULL DEFAULT 0;
