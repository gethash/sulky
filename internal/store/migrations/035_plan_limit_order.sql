-- A harness reports its limits in an order (Codex' model limits, Antigravity's
-- model groups); limit_pos keeps each limit's place in it (0 first) so
-- clients list them as the harness does instead of by name. Rows from
-- before have 0 and fall back to the limit's id until the next report.
ALTER TABLE plan_window ADD COLUMN limit_pos INTEGER NOT NULL DEFAULT 0;
