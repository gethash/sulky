package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// PRProposal is a pull request an agent proposed (sulky's MCP tool
// pull_request); the person opens or declines it.
type PRProposal struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id,omitempty"`
	Title       string `json:"title"`
	Body        string `json:"body,omitempty"`
	Draft       bool   `json:"draft,omitempty"`
	CreatedAt   int64  `json:"created_at"`
}

// SetPRProposal records the workspace's proposal, replacing an older one.
func (s *Store) SetPRProposal(p PRProposal) error {
	_, err := s.db.Exec(`INSERT INTO pr_proposal(workspace_id, session_id, title, body, draft, created_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(workspace_id) DO UPDATE SET session_id=excluded.session_id, title=excluded.title, body=excluded.body,
		draft=excluded.draft, created_at=excluded.created_at`,
		p.WorkspaceID, p.SessionID, p.Title, p.Body, boolInt(p.Draft), now())
	return err
}

// PRProposal returns the workspace's proposal, or ErrNotFound.
func (s *Store) PRProposal(wsID string) (PRProposal, error) {
	p := PRProposal{WorkspaceID: wsID}
	var draft int
	err := s.db.QueryRow(`SELECT session_id, title, body, draft, created_at FROM pr_proposal WHERE workspace_id=?`, wsID).
		Scan(&p.SessionID, &p.Title, &p.Body, &draft, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Draft = draft != 0
	return p, err
}

// PRProposals returns every proposal by workspace id.
func (s *Store) PRProposals() (map[string]PRProposal, error) {
	rows, err := s.db.Query(`SELECT workspace_id, session_id, title, body, draft, created_at FROM pr_proposal`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PRProposal{}
	for rows.Next() {
		var p PRProposal
		var draft int
		if err := rows.Scan(&p.WorkspaceID, &p.SessionID, &p.Title, &p.Body, &draft, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.Draft = draft != 0
		out[p.WorkspaceID] = p
	}
	return out, rows.Err()
}

// DeletePRProposal removes the workspace's proposal (opened or declined);
// it reports whether there was one.
func (s *Store) DeletePRProposal(wsID string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM pr_proposal WHERE workspace_id=?`, wsID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// WorkspaceProposal is a workspace an agent proposed (sulky's MCP tool
// start_workspace); the person starts or declines it. Params is what the
// agent asked for, as the daemon wrote it (JSON).
type WorkspaceProposal struct {
	ID            string          `json:"id"`
	ProjectID     string          `json:"project_id"`
	SourceSession string          `json:"source_session"`
	Params        json.RawMessage `json:"params"`
	CreatedAt     int64           `json:"created_at"`
}

// AddWorkspaceProposal records a proposal; the caller picks its ID
// (CreatedAt 0: now).
func (s *Store) AddWorkspaceProposal(p WorkspaceProposal) (WorkspaceProposal, error) {
	if p.CreatedAt == 0 {
		p.CreatedAt = now()
	}
	_, err := s.db.Exec(`INSERT INTO workspace_proposal(id, project_id, source_session, params, created_at) VALUES(?,?,?,?,?)`,
		p.ID, p.ProjectID, p.SourceSession, string(p.Params), p.CreatedAt)
	return p, err
}

// WorkspaceProposals returns the proposals, oldest first; with planner
// set only those of the sessions of that workspace.
func (s *Store) WorkspaceProposals(planner string) ([]WorkspaceProposal, error) {
	q := `SELECT id, project_id, source_session, params, created_at FROM workspace_proposal`
	var args []any
	if planner != "" {
		q += ` WHERE source_session IN (SELECT id FROM session WHERE workspace_id=?)`
		args = append(args, planner)
	}
	rows, err := s.db.Query(q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkspaceProposal
	for rows.Next() {
		var p WorkspaceProposal
		var params string
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.SourceSession, &params, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.Params = json.RawMessage(params)
		out = append(out, p)
	}
	return out, rows.Err()
}

// WorkspaceProposal returns one proposal, or ErrNotFound.
func (s *Store) WorkspaceProposal(id string) (WorkspaceProposal, error) {
	p := WorkspaceProposal{ID: id}
	var params string
	err := s.db.QueryRow(`SELECT project_id, source_session, params, created_at FROM workspace_proposal WHERE id=?`, id).
		Scan(&p.ProjectID, &p.SourceSession, &params, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Params = json.RawMessage(params)
	return p, err
}

// TakeWorkspaceProposal removes and returns a proposal: of two who take
// it at once only one gets it, the other ErrNotFound.
func (s *Store) TakeWorkspaceProposal(id string) (WorkspaceProposal, error) {
	p := WorkspaceProposal{ID: id}
	var params string
	err := s.db.QueryRow(`DELETE FROM workspace_proposal WHERE id=? RETURNING project_id, source_session, params, created_at`, id).
		Scan(&p.ProjectID, &p.SourceSession, &params, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Params = json.RawMessage(params)
	return p, err
}

// DeleteWorkspaceProposal removes a proposal (declined); it reports
// whether there was one.
func (s *Store) DeleteWorkspaceProposal(id string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM workspace_proposal WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SpawnedWorkspaces returns the active workspaces the agents of the
// sessions of workspace planner started, oldest first.
func (s *Store) SpawnedWorkspaces(planner string) ([]Workspace, error) {
	rows, err := s.db.Query(`SELECT `+wsCols+` FROM workspace WHERE spawned_by IN (SELECT id FROM session WHERE workspace_id=?)
		AND archived_at IS NULL ORDER BY created_at, id`, planner)
	if err != nil {
		return nil, err
	}
	var out []Workspace
	for rows.Next() {
		w, err := scanWS(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, w)
	}
	rows.Close()
	for i := range out {
		if out[i].Repos, err = s.workspaceRepos(out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}
