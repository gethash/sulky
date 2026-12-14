-- The agent's own ACP session where the index pass last stopped, so the
-- next pass tells a subagent's child session from it in the same process
-- epoch (the session's current id may belong to a later one).
ALTER TABLE session_turn_state ADD COLUMN root TEXT NOT NULL DEFAULT '';
