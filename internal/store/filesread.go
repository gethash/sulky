package store

import (
	"database/sql"
	"math"
	"strings"
)

// FileSeen is a file an agent read or edited, as a completed tool call
// named it (store.Apply.FilesSeen).
type FileSeen struct {
	Seq  int64
	TS   int64
	Path string // as the agent named it
	Kind string // read | edit
	// Subagent is the subagent whose call it was (attention's Subagent.ID;
	// empty: the agent itself).
	Subagent string
	// Shell: a shell call wrote it (Kind edit), found by comparing the
	// folder before and after the call; else a tool call named it.
	Shell bool
}

// TurnEdit is an edit row of file_read as a turn's file count needs it:
// Path as the agent named it (or the repo path joined with the file, for
// a shell write), Repo and Rel once the daemon resolved it.
type TurnEdit struct {
	Seq   int64
	Path  string
	Repo  string
	Rel   string
	Shell bool
}

// TurnEdits lists a session's edit rows with a seq after after and, for
// a to above 0, at most to; oldest first.
func (s *Store) TurnEdits(sessionID string, after, to int64) ([]TurnEdit, error) {
	if to <= 0 {
		to = math.MaxInt64
	}
	rows, err := s.db.Query(`SELECT seq, path, repo_id, rel, shell FROM file_read WHERE session_id = ? AND kind = 'edit' AND seq > ? AND seq <= ? ORDER BY seq, path`,
		sessionID, after, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TurnEdit
	for rows.Next() {
		var e TurnEdit
		if err := rows.Scan(&e.Seq, &e.Path, &e.Repo, &e.Rel, &e.Shell); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SessionEdit is an edit row of file_read with its session and time, as
// a file's timeline needs it: Path as the agent named it (or the repo path
// joined with the file, for a shell write), Repo and Rel once the daemon
// resolved it.
type SessionEdit struct {
	Workspace string
	Session   string
	Seq       int64
	TS        int64
	Path      string
	Repo      string
	Rel       string
}

// WorkspaceEdits lists the edit rows of every session of the given
// workspaces, by session and seq.
func (s *Store) WorkspaceEdits(workspaceIDs ...string) ([]SessionEdit, error) {
	if len(workspaceIDs) == 0 {
		return nil, nil
	}
	args := make([]any, len(workspaceIDs))
	for i, id := range workspaceIDs {
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT s.workspace_id, f.session_id, f.seq, f.ts, f.path, f.repo_id, f.rel FROM file_read f
		JOIN session s ON s.id = f.session_id
		WHERE f.kind = 'edit' AND s.workspace_id IN (?`+strings.Repeat(",?", len(args)-1)+`)
		ORDER BY f.session_id, f.seq, f.path`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionEdit
	for rows.Next() {
		var e SessionEdit
		if err := rows.Scan(&e.Workspace, &e.Session, &e.Seq, &e.TS, &e.Path, &e.Repo, &e.Rel); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LastTurnSpan is the seqs that bound a session's last finished turn as
// far as the store knows it: its edit rows lie after After and at most at
// To. A prompt logged after the last recorded turn (the index pass has
// not recorded the turn it began yet) starts the span there, unbounded
// (To 0). ok false: no turn and no prompt yet.
func (s *Store) LastTurnSpan(sessionID string) (after, to int64, ok bool, err error) {
	var ends []int64
	rows, err := s.db.Query(`SELECT seq FROM session_turn WHERE session_id = ? ORDER BY seq DESC LIMIT 2`, sessionID)
	if err != nil {
		return 0, 0, false, err
	}
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			rows.Close()
			return 0, 0, false, err
		}
		ends = append(ends, seq)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, false, err
	}
	var last int64
	if len(ends) > 0 {
		last = ends[0]
	}
	var prompt sql.NullInt64
	if err := s.db.QueryRow(`SELECT MAX(seq) FROM event WHERE session_id = ? AND seq > ? AND method = 'session/prompt'`, sessionID, last).Scan(&prompt); err != nil {
		return 0, 0, false, err
	}
	switch {
	case prompt.Valid:
		return prompt.Int64, 0, true, nil
	case len(ends) == 2:
		return ends[1], ends[0], true, nil
	case len(ends) == 1:
		return 0, ends[0], true, nil
	}
	return 0, 0, false, nil
}

// FileRead is the latest read or edit of one file by a session's agent
// or one of its subagents (Subagent, its id; empty: the agent): Path as
// the agent named it, Repo (id) and Rel once the daemon resolved it; Turn
// the seq that ended its turn (0 while it runs); Hash the sha256 of what
// the file held right after the call ("" when unknown: too large, not a
// regular file, or not computed yet), with its Size and MTime (unix ms).
type FileRead struct {
	Path  string `json:"path"`
	Repo  string `json:"repo,omitempty"`
	Rel   string `json:"rel,omitempty"`
	Kind  string `json:"kind"`
	Seq   int64  `json:"seq"`
	TS    int64  `json:"ts"`
	Turn  int64  `json:"turn,omitempty"`
	Hash  string `json:"hash,omitempty"`
	Size  int64  `json:"size,omitempty"`
	MTime int64  `json:"mtime,omitempty"`
	// Subagent is the subagent that read or edited it (Subagent.ID of
	// session.subagents; empty: the agent itself).
	Subagent string `json:"subagent,omitempty"`
	// hashed: the cache columns are filled in (Hash may still be "").
	hashed bool
}

// Hashed reports whether the daemon filled in what the file held.
func (f FileRead) Hashed() bool { return f.hashed }

// filesReadQuery is the statement FilesRead runs, a constant so the
// query-plan test explains exactly what the method executes. Its MAX(seq)
// subquery is served by migration 042's file_read_path_subagent index.
const filesReadQuery = `SELECT f.path, f.repo_id, f.rel, f.kind, f.seq, f.ts, f.size, f.mtime, f.hash, f.subagent,
	COALESCE((SELECT MIN(t.seq) FROM session_turn t WHERE t.session_id = f.session_id AND t.seq >= f.seq), 0)
	FROM file_read f
	WHERE f.session_id = ? AND f.seq = (SELECT MAX(g.seq) FROM file_read g WHERE g.session_id = f.session_id AND g.path = f.path AND g.subagent = f.subagent)
	ORDER BY f.seq DESC, f.path`

// FilesRead returns the files a session read or edited, the latest call
// per path and subagent (the agent's own and each subagent's row for the
// same path), newest first.
func (s *Store) FilesRead(sessionID string) ([]FileRead, error) {
	rows, err := s.db.Query(filesReadQuery, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileRead
	for rows.Next() {
		var f FileRead
		var hash *string
		if err := rows.Scan(&f.Path, &f.Repo, &f.Rel, &f.Kind, &f.Seq, &f.TS, &f.Size, &f.MTime, &hash, &f.Subagent, &f.Turn); err != nil {
			return nil, err
		}
		if hash != nil {
			f.Hash, f.hashed = *hash, true
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetFileHash fills in what a file held after the call at seq (empty
// hash: unknown, but resolved, so not tried again).
func (s *Store) SetFileHash(sessionID string, seq int64, path, repoID, rel string, size, mtime int64, hash string) error {
	_, err := s.db.Exec(`UPDATE file_read SET repo_id=?, rel=?, size=?, mtime=?, hash=? WHERE session_id=? AND seq=? AND path=?`,
		repoID, rel, size, mtime, hash, sessionID, seq, path)
	return err
}

// FileWriter names the sulky session whose edit call wrote a file: the
// session, its workspace (ref, project/name) and harness, and the
// subagent whose call it was (empty: the agent itself).
type FileWriter struct {
	Session   string `json:"session"`
	Workspace string `json:"workspace"`
	Harness   string `json:"harness,omitempty"`
	Subagent  string `json:"subagent,omitempty"`
}

// FileEdit is an edit row of file_read with what the file held right
// after it (Hash "" when unknown: over the limit, not a regular file).
type FileEdit struct {
	FileWriter
	Seq   int64
	TS    int64
	Hash  string
	Size  int64
	MTime int64
}

// lastEditAfterQuery is the statement LastEditAfter runs, a constant so the
// query-plan test explains exactly what the method executes. Its rel/kind
// filter is served by migration 042's file_read_rel_kind_ts index.
const lastEditAfterQuery = `SELECT f.session_id, f.seq, f.ts, f.subagent, f.hash, f.size, f.mtime, s.harness, w.project_id || '/' || w.name
	FROM file_read f
	JOIN session s ON s.id = f.session_id
	JOIN workspace w ON w.id = s.workspace_id
	JOIN workspace_repo r ON r.workspace_id = s.workspace_id AND r.repo_id = f.repo_id
	WHERE f.kind = 'edit' AND f.rel = ? AND r.path = ? AND f.hash IS NOT NULL
	  AND (f.ts > ? OR (f.session_id = ? AND f.seq > ?))
	ORDER BY f.ts DESC, f.seq DESC LIMIT 1`

// LastEditAfter returns the newest edit (an edit tool call or a shell
// write, by any session and subagent) of the file rel in the folder root
// (a workspace repo's path: every workspace on that folder counts, its
// own and archived ones too) that came after the call at (sessionID,
// seq, ts): later by time, or later in that same session. Only rows the
// daemon resolved and stat'ed count: the cache columns say what the file
// held after them. ok false: there is none.
func (s *Store) LastEditAfter(root, rel, sessionID string, seq, ts int64) (FileEdit, bool, error) {
	var e FileEdit
	var hash string
	err := s.db.QueryRow(lastEditAfterQuery, rel, root, ts, sessionID, seq).
		Scan(&e.Session, &e.Seq, &e.TS, &e.Subagent, &hash, &e.Size, &e.MTime, &e.Harness, &e.Workspace)
	if err == sql.ErrNoRows {
		return FileEdit{}, false, nil
	}
	if err != nil {
		return FileEdit{}, false, err
	}
	e.Hash = hash
	return e, true, nil
}
