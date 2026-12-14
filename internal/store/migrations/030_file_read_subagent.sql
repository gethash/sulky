-- The subagent whose tool call read or edited the file (attention's
-- Subagent.ID; '' the agent itself). One envelope is one tool call of one
-- agent, so the key (session_id, seq, path) stays. Rows written before
-- this column keep '' until their session's log is folded again.
ALTER TABLE file_read ADD COLUMN subagent TEXT NOT NULL DEFAULT '';
