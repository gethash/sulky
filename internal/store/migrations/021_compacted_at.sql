-- When the agent last compacted the session's context, as its own report
-- says (unix ms; NULL: never seen).
ALTER TABLE session ADD COLUMN compacted_at INTEGER;
