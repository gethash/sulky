-- What the agent reports about a session on its own: context fill (tokens
-- used of the window), cost so far with its currency, and its title.

ALTER TABLE session ADD COLUMN context_used INTEGER;
ALTER TABLE session ADD COLUMN context_size INTEGER;
ALTER TABLE session ADD COLUMN cost REAL;
ALTER TABLE session ADD COLUMN cost_currency TEXT;
ALTER TABLE session ADD COLUMN title TEXT;
