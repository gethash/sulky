-- Full-text search over transcripts (session.search). search_doc holds one
-- row per readable transcript entry (prompts, agent messages, tool calls,
-- permissions, errors); search_progress how far each session's
-- events.jsonl is indexed. Both are derived: deleting their rows makes
-- the daemon index every log again.

CREATE VIRTUAL TABLE search_doc USING fts5(
  text,
  session_id UNINDEXED,
  seq UNINDEXED,
  kind UNINDEXED,
  ts UNINDEXED,
  tokenize = 'unicode61 remove_diacritics 2',
  prefix = '2 3'                 -- every word is also a prefix query
);

CREATE TABLE search_progress (
  session_id TEXT PRIMARY KEY REFERENCES session(id),
  seq        INTEGER NOT NULL,  -- last envelope seq indexed
  byte_offset INTEGER NOT NULL  -- where events.jsonl continues after it
);
