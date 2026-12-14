package store

import (
	"database/sql"
	"fmt"
)

// SetWorkspaceTitle sets the title the person gave a workspace. An empty
// title hands it back to the agent: the workspace shows the title of its
// newest session again.
func (s *Store) SetWorkspaceTitle(id, title string) error {
	var res sql.Result
	var err error
	if title != "" {
		res, err = s.db.Exec(`UPDATE workspace SET title=?, title_by_person=1 WHERE id=?`, title, id)
	} else {
		res, err = s.db.Exec(`UPDATE workspace SET title_by_person=0, title=(SELECT s.title FROM session s WHERE s.workspace_id=workspace.id
			AND s.title IS NOT NULL AND s.title != '' ORDER BY s.created_at DESC, s.rowid DESC LIMIT 1) WHERE id=?`, id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("workspace %q: %w", id, ErrNotFound)
	}
	return nil
}

// followTitle gives the session's workspace the agent's title, unless the
// person set one or a newer session of the workspace exists (an older
// session's log folded again must not take it back).
const followTitle = `UPDATE workspace SET title=?1 WHERE id=(SELECT workspace_id FROM session WHERE id=?2) AND title_by_person=0 AND title IS NOT ?1
	AND NOT EXISTS (SELECT 1 FROM session n WHERE n.workspace_id=workspace.id AND n.created_at > (SELECT created_at FROM session WHERE id=?2))`

// TerminalTitles returns every terminal title by terminal id.
func (s *Store) TerminalTitles() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT id, title FROM terminal_title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, t string
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// SetTerminalTitle stores a terminal's title; an empty one removes it.
func (s *Store) SetTerminalTitle(id, wsID, title string) error {
	if title == "" {
		_, err := s.db.Exec(`DELETE FROM terminal_title WHERE id=?`, id)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO terminal_title(id, workspace_id, title) VALUES(?,?,?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, workspace_id=excluded.workspace_id`, id, wsID, title)
	return err
}
