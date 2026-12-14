-- Agents that start workspaces (sulky's MCP tool start_workspace).

-- A workspace an agent proposed: it waits in the inbox until the person
-- starts it (workspace.accept_proposal) or declines it (inbox.acknowledge).
-- params holds what the agent asked for (name, base, harness, model,
-- effort, prompt) as JSON. A planner may have several at once.
CREATE TABLE workspace_proposal (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  source_session TEXT NOT NULL,
  params         TEXT NOT NULL,
  created_at     INTEGER NOT NULL
);

-- The session whose agent started the workspace (NULL: a person did). A
-- workspace an agent started gets no orchestration tools itself.
ALTER TABLE workspace ADD COLUMN spawned_by TEXT;
