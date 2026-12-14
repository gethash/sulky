-- The newest markdown plan the agent showed (JSON: text, file, time, turn,
-- the answer to its approval request), folded from the log; unlike
-- plan_markdown no checklist or turn end clears it.
ALTER TABLE session ADD COLUMN last_plan TEXT;
