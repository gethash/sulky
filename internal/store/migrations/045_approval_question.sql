-- A question the agent asks (elicitation/create, tool_kind 'question'):
-- its form as sulky shows it (acp.Question, JSON), the answer in words and
-- the answer as sent (JSON), which a daemon restart may have to send again.
ALTER TABLE approval ADD COLUMN question TEXT;
ALTER TABLE approval ADD COLUMN answer TEXT;
ALTER TABLE approval ADD COLUMN answer_content TEXT;
