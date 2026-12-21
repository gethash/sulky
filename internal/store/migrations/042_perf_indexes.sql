-- Indexes for three hot reads that scanned far more than they needed
-- (verified with EXPLAIN QUERY PLAN):
--
-- file_read(session_id, path, subagent, seq): FilesRead takes the latest
-- call per path and subagent with a correlated MAX(seq) subquery. The
-- primary key (session_id, seq, path) only serves its session_id prefix,
-- so that subquery walked every row of the session for each row (O(n²),
-- ~13 ms at 500 rows, ~50 ms at 1000). The index lets the subquery seek
-- on (session_id, path, subagent) and read seq in order.
--
-- file_read(rel, kind, ts): LastEditAfter looks for the newest edit of one
-- file (rel) in a folder; file_read had no index on rel, so it full-scanned
-- the table for every stale file of a workspace listing. The index seeks on
-- (rel, kind) and orders by ts.
--
-- snapshot(session_id, kind, seq): Turns flags each turn whose end snapshot
-- was shared with an EXISTS over snapshot; snapshot only had
-- snapshot_ws(workspace_id, id), so the EXISTS full-scanned snapshot per
-- turn. The index seeks on (session_id, kind, seq).
--
-- Indexes change no query's results, only its plan and speed.

CREATE INDEX file_read_path_subagent ON file_read(session_id, path, subagent, seq);
CREATE INDEX file_read_rel_kind_ts ON file_read(rel, kind, ts);
CREATE INDEX snapshot_session_kind_seq ON snapshot(session_id, kind, seq);