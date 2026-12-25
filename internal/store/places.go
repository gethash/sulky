package store

import (
	"encoding/json"
)

// sharedWithHead and -Tail list, as a JSON array of refs, the other active workspaces
// that work in a folder of workspace ?1 and have a live session: the main
// and direct workspaces of a project share its repos' folders. A worktree
// workspace shares only through its plain folders, which are not counted
// (they are the project's own, and snapshots skip them).
const (
	sharedWithHead = `COALESCE((SELECT json_group_array(DISTINCT o.project_id || '/' || o.name)
	FROM workspace_repo a
	JOIN workspace sw ON sw.id = a.workspace_id
	JOIN workspace_repo b ON b.path = a.path AND b.workspace_id != a.workspace_id
	JOIN workspace o ON o.id = b.workspace_id AND o.archived_at IS NULL
	WHERE a.workspace_id = `
	sharedWithTail = `
	  AND (sw.kind != 'worktree' OR a.is_worktree = 1)
	  AND (o.kind != 'worktree' OR b.is_worktree = 1)
	  AND EXISTS (SELECT 1 FROM session x WHERE x.workspace_id = o.id AND x.ended_at IS NULL)), '[]')`
	sharedWithSession = sharedWithHead + `session.workspace_id` + sharedWithTail
)

// SharedWith lists the refs of the other active workspaces with a live
// session that work in a folder of workspace wsID (see Session.SharedWith).
func (s *Store) SharedWith(wsID string) ([]string, error) {
	var raw string
	if err := s.db.QueryRow(`SELECT `+sharedWithHead+`?`+sharedWithTail, wsID).Scan(&raw); err != nil {
		return nil, err
	}
	return decodeRefs(raw), nil
}

// FolderSessions lists the sessions of every workspace, archived ones too,
// that works directly in a folder of workspace wsID (the main and direct
// workspaces on the same git repo's path), its own included, oldest first: who
// may have left changes in a folder they share.
func (s *Store) FolderSessions(wsID string) ([]Session, error) {
	return s.querySessions(`SELECT `+sessCols+` FROM session WHERE workspace_id=?1 OR workspace_id IN (
		SELECT b.workspace_id FROM workspace_repo a
		JOIN repo g ON g.id = a.repo_id AND g.is_git = 1
		JOIN workspace_repo b ON b.path = a.path
		JOIN workspace o ON o.id = b.workspace_id
		WHERE a.workspace_id=?1 AND a.is_worktree=0 AND b.is_worktree=0 AND o.kind != 'worktree')
		ORDER BY created_at`, wsID)
}

func decodeRefs(raw string) []string {
	var out []string
	if raw != "" && raw != "[]" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// BranchCreatedBefore reports whether an earlier workspace (archived now)
// had sulky create branch in repo: a new workspace of the same name that
// continues it continues sulky's own branch.
func (s *Store) BranchCreatedBefore(repoID, branch string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM workspace_repo WHERE repo_id=? AND branch=? AND created_branch=1`, repoID, branch).Scan(&n)
	return n > 0, err
}

// TakeBranchAuto clears a workspace's BranchAuto and reports whether it
// was set: of several concurrent starts exactly one gets to rename the
// branch.
func (s *Store) TakeBranchAuto(id string) (bool, error) {
	res, err := s.db.Exec(`UPDATE workspace SET branch_auto=0 WHERE id=? AND branch_auto=1`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetRepoBranch records the branch a workspace's repo works on after sulky
// renamed it.
func (s *Store) SetRepoBranch(wsID, repoID, branch string) error {
	_, err := s.db.Exec(`UPDATE workspace_repo SET branch=? WHERE workspace_id=? AND repo_id=?`, branch, wsID, repoID)
	return err
}
