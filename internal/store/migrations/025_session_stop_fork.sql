-- The stop a session is in (plan, ask, edits, auto; empty: a mode outside
-- the ring), folded from the log like its mode, and the session it was
-- forked from (session.fork).
ALTER TABLE session ADD COLUMN stop TEXT;
ALTER TABLE session ADD COLUMN forked_from TEXT;
