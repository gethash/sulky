-- Effort of a session as the agent reports it (model and mode have their
-- columns already), and the option chosen for an approval: a kind alone
-- is ambiguous when an agent offers two options of the same kind (Claude's
-- "Approve Plan" has two allow_always, auto mode and bypass).

ALTER TABLE session ADD COLUMN effort TEXT;
ALTER TABLE approval ADD COLUMN option_id TEXT;
