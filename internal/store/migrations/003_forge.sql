-- M6: pull requests per workspace repo, and the model's display name per
-- session (for the Assisted-by commit trailer).

ALTER TABLE workspace_repo ADD COLUMN pr_number INTEGER;
ALTER TABLE workspace_repo ADD COLUMN pr_url    TEXT;
ALTER TABLE workspace_repo ADD COLUMN pr_state  TEXT; -- open | closed | merged (last seen)

ALTER TABLE session ADD COLUMN model_name TEXT;        -- e.g. "Opus 5.5", as the agent names it
