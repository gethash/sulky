-- The thinking tokens of a turn (prompt result usage.thoughtTokens; 0: not
-- reported, Claude reports none). output_tokens includes them for every
-- harness: one an agent counts apart from its output is added to it when
-- the turn is recorded. Turns recorded before carry 0 and their output as
-- reported; their rows stay, since a log that is gone could not rebuild them.
ALTER TABLE session_turn ADD COLUMN thought_tokens INTEGER NOT NULL DEFAULT 0;
