package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// fileIndexTTL bounds how long a workspace's file index is used. A git
// check and a turn's end drop it at once; the TTL catches files the
// person adds between the two.
var fileIndexTTL = time.Minute

// maxLazyHashes caps the hashes one request computes for rows the daemon
// did not hash when the call came (a restart, many reads at once).
const maxLazyHashes = 200

// fileState holds the file index per workspace (workspace.files with a
// query) and the queue of sessions whose reads wait to be hashed.
type fileState struct {
	mu   sync.Mutex
	idx  map[string]*indexSlot // by workspace id
	kick chan string           // session ids with new rows in file_read
}

// indexSlot is one workspace's index; ready is closed once it is built,
// so concurrent searches wait for one build.
type indexSlot struct {
	ix    *workspace.FileIndex
	at    time.Time
	ready chan struct{}
}

func (d *Daemon) registerFiles() {
	h := d.api.Handle
	d.files.kick = make(chan string, 64)
	go d.hashLoop(d.ctx)
	h(api.MWorkspaceGrep, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceGrepParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		repos := w.Repos
		if q.Repo != "" {
			r, err := workspace.ResolveRepo(w, q.Repo)
			if err != nil {
				return nil, err
			}
			repos = []store.WorkspaceRepo{r}
		}
		o := workspace.GrepOptions{Query: q.Query, Regex: q.Regex, MatchCase: q.MatchCase, Limit: q.Limit}
		if q.ChangedOnly {
			o.Paths = map[string][]string{}
			for _, rd := range workspace.Diff(w, workspace.DiffOptions{CopyFiles: d.config().Project[w.ProjectID].CopyFiles, NoStat: true}) {
				for _, f := range rd.Files {
					if _, err := os.Lstat(filepath.Join(rd.Path, filepath.FromSlash(f))); err == nil { // a deleted file has no lines
						o.Paths[rd.Repo] = append(o.Paths[rd.Repo], f)
					}
				}
			}
		}
		hits, more, err := workspace.Grep(w, repos, o)
		return api.WorkspaceGrepResult{Hits: hits, Truncated: more}, err
	})
	h(api.MSessionFilesRead, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		w, err := d.store.Workspace(s.WorkspaceID)
		if err != nil {
			return nil, err
		}
		rows, err := d.filesRead(w, s.ID)
		if err != nil {
			return nil, err
		}
		out := api.SessionFilesReadResult{Session: s.ID, Files: []api.FileReadInfo{}}
		for _, r := range rows {
			c := d.change(w, s.ID, r)
			out.Files = append(out.Files, api.FileReadInfo{FileRead: r, Stale: c.stale, ChangedAt: c.at, ChangedBy: c.by})
		}
		return out, nil
	})
}

// fileIndex returns the workspace's file index, built once per
// invalidation or TTL however many searches ask at once.
func (d *Daemon) fileIndex(w store.Workspace) *workspace.FileIndex {
	for {
		d.files.mu.Lock()
		if d.files.idx == nil {
			d.files.idx = map[string]*indexSlot{}
		}
		s := d.files.idx[w.ID]
		if s != nil {
			select {
			case <-s.ready:
				if time.Since(s.at) < fileIndexTTL {
					d.files.mu.Unlock()
					return s.ix
				}
			default:
				d.files.mu.Unlock()
				<-s.ready
				continue
			}
		}
		s = &indexSlot{ready: make(chan struct{})}
		d.files.idx[w.ID] = s
		d.files.mu.Unlock()
		ix, err := workspace.BuildIndex(w, d.config().Project[w.ProjectID].CopyFiles)
		if err != nil {
			d.log.Warn("file index", "workspace", w.Ref(), "err", err)
		}
		d.files.mu.Lock()
		s.ix, s.at = ix, time.Now()
		close(s.ready)
		d.files.mu.Unlock()
		return ix
	}
}

// dropFileIndex forgets a workspace's file index (its files changed: a
// git check diffed it, a turn ended); a build under way finishes for those
// who wait for it.
func (d *Daemon) dropFileIndex(wsID string) {
	d.files.mu.Lock()
	delete(d.files.idx, wsID)
	d.files.mu.Unlock()
}

// filesSeen is called when a read or edit tool call completed live, and
// when a shell call's writes were recorded: its session's new rows get
// their hash soon, so they record what the agent saw, not what the file
// holds later, and clients hear of them (session.files).
func (d *Daemon) filesSeen(wsID, sessionID string, seq int64) {
	d.bus.Publish(bus.Event{Type: bus.SessionFiles, WorkspaceID: wsID, SessionID: sessionID, Data: map[string]int64{"seq": seq}})
	select {
	case d.files.kick <- sessionID:
	default: // full: the rows are hashed when someone asks for them
	}
}

func (d *Daemon) hashLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-d.files.kick:
			s, err := d.store.Session(id)
			if err != nil {
				continue
			}
			w, err := d.store.Workspace(s.WorkspaceID)
			if err != nil {
				continue
			}
			if _, err := d.filesRead(w, id); err != nil {
				d.log.Warn("hash files read", "session", id, "err", err)
			}
		}
	}
}

// filesRead returns a session's files read and edited, the missing hashes
// computed first (up to maxLazyHashes): resolved to a repo of the
// workspace, sized and hashed as the file is now.
func (d *Daemon) filesRead(w store.Workspace, sessionID string) ([]store.FileRead, error) {
	rows, err := d.store.FilesRead(sessionID)
	if err != nil {
		return nil, err
	}
	n := 0
	for i, r := range rows {
		if r.Hashed() || n >= maxLazyHashes {
			continue
		}
		n++
		path := r.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(w.Path, path) // relative to the agent's directory
		}
		h, err := workspace.HashFile(w, path)
		if err != nil {
			h = workspace.FileHash{RepoID: h.RepoID, Rel: h.Rel} // outside the repos, gone: known, but nothing to compare
		}
		if err := d.store.SetFileHash(sessionID, r.Seq, r.Path, h.RepoID, h.Rel, h.Size, h.MTime, h.Hash); err != nil {
			return rows, err
		}
		rows[i].Repo, rows[i].Rel, rows[i].Size, rows[i].MTime, rows[i].Hash = h.RepoID, h.Rel, h.Size, h.MTime, h.Hash
	}
	return rows, nil
}

// fileChange is what changed in a file since the agent read or edited
// it: stale, when (the file's modification time, unix ms) and, when
// sulky can tell, by whom.
type fileChange struct {
	stale bool
	at    int64
	by    *store.FileWriter
}

// change reports whether a file changed since the agent read or edited
// it (r, a row of session sessionID): its size or modification time
// differ and so does its content (or it has no hash to compare: over the
// limit). A row without a repo, or a file that is gone, is not stale. A
// stale file names its writer only when a recorded sulky edit left it as
// it is now (writer).
func (d *Daemon) change(w store.Workspace, sessionID string, r store.FileRead) fileChange {
	if r.Repo == "" || r.Rel == "" {
		return fileChange{}
	}
	var root string
	for _, x := range w.Repos {
		if x.RepoID == r.Repo {
			root = x.Path
		}
	}
	if root == "" {
		return fileChange{}
	}
	abs := filepath.Join(root, filepath.FromSlash(r.Rel))
	fi, err := os.Lstat(abs)
	if err != nil {
		return fileChange{}
	}
	if fi.Size() == r.Size && fi.ModTime().UnixMilli() == r.MTime {
		return fileChange{}
	}
	cur := ""
	if r.Hash != "" {
		h, err := workspace.HashFile(w, abs)
		if err != nil || h.Hash == r.Hash {
			return fileChange{}
		}
		cur = h.Hash
	}
	c := fileChange{stale: true, at: fi.ModTime().UnixMilli()}
	c.by = d.writer(w, sessionID, root, r, fi, abs, cur)
	return c
}

// writer names the sulky session whose edit last wrote a stale file: the
// newest edit row of the file after r (an edit tool call or a shell
// write, of any session or subagent in a workspace on the same folder,
// r's own session's later calls included), and only when what that edit
// left is what the file holds now: the same size and modification time,
// or the same content. Anything else, and a file nobody in sulky wrote
// after r, has no writer: a terminal, the person or another program
// changed it, or something did after that edit, and sulky never guesses
// whom. cur is the file's hash when already computed.
func (d *Daemon) writer(w store.Workspace, sessionID, root string, r store.FileRead, fi os.FileInfo, abs, cur string) *store.FileWriter {
	e, ok, err := d.store.LastEditAfter(root, r.Rel, sessionID, r.Seq, r.TS)
	if err != nil || !ok {
		return nil
	}
	if e.Size == fi.Size() && e.MTime == fi.ModTime().UnixMilli() {
		return &e.FileWriter
	}
	if e.Hash == "" {
		return nil
	}
	if cur == "" {
		h, err := workspace.HashFile(w, abs)
		if err != nil {
			return nil
		}
		cur = h.Hash
	}
	if cur != e.Hash {
		return nil
	}
	return &e.FileWriter
}

// seenFiles are the files the workspace's newest session (session) read
// or edited, by workspace.Key, each with its latest row.
type seenFiles struct {
	session string
	rows    map[string]store.FileRead
}

// agentSeen returns what the workspace's newest session read or edited.
func (d *Daemon) agentSeen(w store.Workspace) seenFiles {
	s, err := d.store.LatestSession(w.ID)
	if err != nil {
		return seenFiles{}
	}
	rows, err := d.filesRead(w, s.ID)
	if err != nil {
		return seenFiles{}
	}
	out := map[string]store.FileRead{}
	for _, r := range rows {
		if r.Repo != "" && r.Rel != "" {
			if _, ok := out[workspace.Key(r.Repo, r.Rel)]; !ok { // newest first
				out[workspace.Key(r.Repo, r.Rel)] = r
			}
		}
	}
	return seenFiles{session: s.ID, rows: out}
}

// markSeen sets read, read_turn, stale, changed_at and changed_by on
// entries the agent read.
func (d *Daemon) markSeen(w store.Workspace, seen seenFiles, repoID func(e workspace.FileEntry) string, entries []workspace.FileEntry) {
	for i, e := range entries {
		if e.Dir {
			continue
		}
		r, ok := seen.rows[workspace.Key(repoID(e), e.Path)]
		if !ok {
			continue
		}
		c := d.change(w, seen.session, r)
		entries[i].Read, entries[i].ReadTurn, entries[i].Stale = true, r.Turn, c.stale
		entries[i].ChangedAt, entries[i].ChangedBy = c.at, c.by
	}
}

// listFiles serves workspace.files: one directory level of a repo, or with
// a query or limit a ranked search across the workspace's repos.
func (d *Daemon) listFiles(w store.Workspace, q api.WorkspaceFilesParams) (api.WorkspaceFilesResult, error) {
	seen := d.agentSeen(w)
	if q.Query == "" && q.Limit <= 0 {
		r, err := workspace.ResolveRepo(w, q.Repo)
		if err != nil {
			return api.WorkspaceFilesResult{}, err
		}
		l, err := workspace.Files(r, q.Dir, q.Ignored)
		d.markSeen(w, seen, func(workspace.FileEntry) string { return r.RepoID }, l.Entries)
		return l, err
	}
	read := map[string]bool{}
	for k := range seen.rows {
		read[k] = true
	}
	repo := ""
	if q.Repo != "" {
		r, err := workspace.ResolveRepo(w, q.Repo)
		if err != nil {
			return api.WorkspaceFilesResult{}, err
		}
		repo = r.RepoID
	}
	ix := d.fileIndex(w)
	entries := ix.Search(workspace.SearchOptions{Query: q.Query, Limit: q.Limit, Read: read, Repo: repo})
	ids := map[string]string{} // short name → repo id
	for _, r := range w.Repos {
		ids[strings.TrimPrefix(r.RepoID, w.ProjectID+"/")] = r.RepoID
	}
	d.markSeen(w, seen, func(e workspace.FileEntry) string { return ids[e.Repo] }, entries)
	return api.WorkspaceFilesResult{Repo: repo, Entries: entries, Truncated: ix.Truncated}, nil
}

// readFile serves workspace.file: the preview, with turns which turn last
// wrote each range of lines.
func (d *Daemon) readFile(w store.Workspace, q api.WorkspaceFileParams) (workspace.FileContent, error) {
	f, err := workspace.ReadFile(w, q.Repo, q.Path, q.MaxBytes)
	if err != nil || !q.Turns || f.Binary || f.Link != "" {
		return f, err
	}
	r, err := workspace.ResolveRepo(w, f.Repo)
	if err != nil {
		return f, nil
	}
	snaps, err := d.store.Snapshots(w.ID)
	if err != nil {
		return f, err
	}
	// Only a commit a turn's end made new names that turn (turnCommits).
	turnOf := map[string]workspace.TurnRef{}
	for c, s := range turnCommits(snaps) {
		if s.Commits[r.RepoID] == c {
			turnOf[c] = workspace.TurnRef{Seq: s.Seq, Session: s.SessionID}
		}
	}
	f.Turns = workspace.FileTurns(w.ID, r, f.Path, turnOf)
	return f, nil
}

// archivedSnapshot selects the newest stored tree by default. Sequence
// numbers belong to a session, as they do for a turn diff.
func (d *Daemon) archivedSnapshot(w store.Workspace, session string, turn int64) (store.Snapshot, []store.Snapshot, error) {
	if session == "" && turn != 0 {
		latest, err := d.store.LatestSession(w.ID)
		if err != nil {
			return store.Snapshot{}, nil, err
		}
		session = latest.ID
	}
	snaps, err := d.store.Snapshots(w.ID)
	if err != nil {
		return store.Snapshot{}, nil, err
	}
	for i := len(snaps) - 1; i >= 0; i-- {
		s := snaps[i]
		if (session == "" || s.SessionID == session) && (turn == 0 || s.Kind == store.SnapshotEnd && s.Seq == turn) {
			return s, snaps[:i+1], nil
		}
	}
	return store.Snapshot{}, nil, &api.Error{Code: api.CodeNotFound, Message: "no matching snapshot in archived workspace " + w.Ref()}
}

func (d *Daemon) archivedFiles(ctx context.Context, w store.Workspace, q api.WorkspaceFilesParams) (api.WorkspaceFilesResult, error) {
	sn, _, err := d.archivedSnapshot(w, q.Session, q.Turn)
	if err != nil {
		return api.WorkspaceFilesResult{}, err
	}
	w, err = d.historyRepos(w)
	if err != nil {
		return api.WorkspaceFilesResult{}, err
	}
	if q.Query != "" || q.Limit > 0 {
		repo := ""
		if q.Repo != "" {
			r, err := workspace.ResolveRepo(w, q.Repo)
			if err != nil {
				return api.WorkspaceFilesResult{}, err
			}
			repo = r.RepoID
		}
		ix, err := workspace.SnapshotIndex(ctx, w, sn.Commits)
		entries := ix.Search(workspace.SearchOptions{Query: q.Query, Limit: q.Limit, Repo: repo})
		return api.WorkspaceFilesResult{Repo: repo, Entries: entries, Truncated: ix.Truncated}, err
	}
	r, err := workspace.ResolveRepo(w, q.Repo)
	if err != nil {
		return api.WorkspaceFilesResult{}, err
	}
	commit, err := archivedCommit(sn, r)
	if err != nil {
		return api.WorkspaceFilesResult{}, err
	}
	return workspace.SnapshotFiles(ctx, r, commit, q.Dir)
}

func (d *Daemon) archivedFile(ctx context.Context, w store.Workspace, q api.WorkspaceFileParams) (workspace.FileContent, error) {
	repo, rel, err := archivedFilePath(w, q.Repo, q.Path)
	if err != nil {
		return workspace.FileContent{}, err
	}
	sn, snaps, err := d.archivedSnapshot(w, q.Session, q.Turn)
	if err != nil {
		return workspace.FileContent{}, err
	}
	w, err = d.historyRepos(w)
	if err != nil {
		return workspace.FileContent{}, err
	}
	r, err := workspace.ResolveRepo(w, repo)
	if err != nil {
		return workspace.FileContent{}, err
	}
	commit, err := archivedCommit(sn, r)
	if err != nil {
		return workspace.FileContent{}, err
	}
	f, err := workspace.SnapshotFile(ctx, r, commit, rel, q.MaxBytes)
	f.Repo = strings.TrimPrefix(repo, w.ProjectID+"/")
	if err == nil && q.Turns && !f.Binary && f.Link == "" {
		turnOf := map[string]workspace.TurnRef{}
		for c, s := range turnCommits(snaps) {
			if s.Commits[r.RepoID] == c {
				turnOf[c] = workspace.TurnRef{Seq: s.Seq, Session: s.SessionID}
			}
		}
		f.Turns = workspace.SnapshotFileTurns(ctx, r, commit, f, turnOf)
	}
	return f, err
}

func archivedCommit(sn store.Snapshot, r store.WorkspaceRepo) (string, error) {
	if commit := sn.Commits[r.RepoID]; commit != "" {
		return commit, nil
	}
	return "", &api.Error{Code: api.CodeNotFound, Message: "no snapshot for repo " + r.RepoID}
}

// Absolute paths from the transcript refer to the former workspace, not
// the project's checkout we use to read its Git objects.
func archivedFilePath(w store.Workspace, repo, path string) (string, string, error) {
	if !filepath.IsAbs(path) {
		r, err := workspace.ResolveRepo(w, repo)
		if err != nil {
			return "", "", err
		}
		rel, err := workspace.CleanRel(path)
		if rel == "" && err == nil {
			err = fmt.Errorf("a file path is required")
		}
		return r.RepoID, rel, err
	}
	r, rel := "", ""
	for _, candidate := range w.Repos {
		if repo != "" && repo != candidate.RepoID && repo != strings.TrimPrefix(candidate.RepoID, w.ProjectID+"/") {
			continue
		}
		p, err := filepath.Rel(candidate.Path, path)
		if err == nil && p != "." && p != ".." && !strings.HasPrefix(p, ".."+string(filepath.Separator)) && (r == "" || len(p) < len(rel)) {
			r, rel = candidate.RepoID, p
		}
	}
	if r == "" {
		return "", "", fmt.Errorf("%s is outside the archived workspace's repos", path)
	}
	return r, filepath.ToSlash(rel), nil
}
