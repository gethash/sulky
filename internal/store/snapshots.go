package store

import "time"

// Snapshot is the working tree of a workspace at a turn boundary: Kind
// "start" before a prompt went out, "end" when a turn ended (Seq: the
// envelope that ended it). Commits are per repo id, on the repos'
// refs/sulky/snapshots/<workspace>.
type Snapshot struct {
	ID          int64             `json:"id"`
	WorkspaceID string            `json:"workspace_id"`
	SessionID   string            `json:"session_id"`
	Kind        string            `json:"kind"`
	Seq         int64             `json:"seq,omitempty"`
	TS          int64             `json:"ts"`
	Commits     map[string]string `json:"commits"`
	// Shared: taken while another workspace with a live session worked in
	// the same folder, so it holds that agent's edits too.
	Shared bool `json:"shared,omitempty"`
}

// Snapshot kinds.
const (
	SnapshotStart = "start"
	SnapshotEnd   = "end"
)

// AddSnapshot records a snapshot and returns its id.
func (s *Store) AddSnapshot(sn Snapshot) (int64, error) {
	if sn.TS == 0 {
		sn.TS = time.Now().UnixMilli()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO snapshot(workspace_id, session_id, kind, seq, ts, shared) VALUES(?,?,?,?,?,?)`, sn.WorkspaceID, sn.SessionID, sn.Kind, sn.Seq, sn.TS, boolInt(sn.Shared))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for repo, c := range sn.Commits {
		if _, err := tx.Exec(`INSERT INTO snapshot_repo(snapshot_id, repo_id, commit_sha) VALUES(?,?,?)`, id, repo, c); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// Snapshots lists a workspace's snapshots, the oldest first.
func (s *Store) Snapshots(wsID string) ([]Snapshot, error) {
	rows, err := s.db.Query(`SELECT s.id, s.session_id, s.kind, s.seq, s.ts, s.shared, COALESCE(r.repo_id,''), COALESCE(r.commit_sha,'')
		FROM snapshot s LEFT JOIN snapshot_repo r ON r.snapshot_id = s.id WHERE s.workspace_id=? ORDER BY s.id`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		var sn Snapshot
		var repo, commit string
		if err := rows.Scan(&sn.ID, &sn.SessionID, &sn.Kind, &sn.Seq, &sn.TS, &sn.Shared, &repo, &commit); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].ID != sn.ID {
			sn.WorkspaceID, sn.Commits = wsID, map[string]string{}
			out = append(out, sn)
		}
		if repo != "" {
			out[len(out)-1].Commits[repo] = commit
		}
	}
	return out, rows.Err()
}
