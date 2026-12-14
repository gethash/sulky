-- The agent's latest markdown plan (Claude's plan mode, Codex' plan
-- review), folded from the log beside the checklist in plan.
ALTER TABLE session ADD COLUMN plan_markdown TEXT;
