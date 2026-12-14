-- A cost of 0 that the agent reported (OpenCode with an own provider:
-- amount 0, currency USD) was lost: the session's cost stayed NULL, so it
-- counted as not reported. From here a reported cost is stored whatever
-- its amount.
--
-- session_turn.cost is the cost the agent had reported after the turn,
-- cumulative per session as usage_update gives it, so the session's cost
-- is that of its latest turn that has a currency (the fold's last report).
-- Only sessions with a NULL cost qualify: a NULL cost came from reports of
-- 0 alone. A turn without a currency reported none.
UPDATE session SET
  cost = (SELECT t.cost FROM session_turn t WHERE t.session_id = session.id AND t.cost_currency <> '' ORDER BY t.seq DESC LIMIT 1),
  cost_currency = (SELECT t.cost_currency FROM session_turn t WHERE t.session_id = session.id AND t.cost_currency <> '' ORDER BY t.seq DESC LIMIT 1)
WHERE cost IS NULL
  AND EXISTS (SELECT 1 FROM session_turn t WHERE t.session_id = session.id AND t.cost_currency <> '');
