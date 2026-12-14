package daemon

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// fileHistoryCursor is where the next page of a file's timeline starts:
// FileLog's cursor, the edits already shown (those at or after Hi, a time
// cut to the second, came on earlier pages) and the file's path at Hi.
type fileHistoryCursor struct {
	Git  string `json:"g"`
	Hi   int64  `json:"h"`
	Path string `json:"p"`
}

// fileEdit is one entry of kind edit: the turn n of a session that edited
// the file at rel, last at time.
type fileEdit struct {
	session string
	turn    int
	rel     string
	time    int64
}

// second cuts a time in unix ms to its second: commit times have no more,
// so edits and commits compare at that precision.
func second(ms int64) int64 { return ms - ms%1000 }

// workspaceFileHistory is workspace.file_history: one page of the file's
// commits (FileLog: the workspace branch, renames followed) with the turns
// of the workspace's sessions that edited it merged in by time.
//
// Paging: a page holds the commits FileLog gives and the edits newer than
// the oldest of them (compared at the second; a commit in the same second
// as an edit counts as the newer, since agents commit what they edited);
// the cursor carries that bound, so the next page takes the edits from
// there down and each edit comes on exactly one page. The last page takes
// every edit left. An edit is matched against the file's path at its
// place in the timeline: the asked path down to the first rename, the
// rename's old path after it.
func (d *Daemon) workspaceFileHistory(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceFileHistoryParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	invalid := func(format string, a ...any) error {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf(format, a...)}
	}
	if q.Path == "" {
		return nil, invalid("a file path is required")
	}
	var cur fileHistoryCursor
	if q.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err == nil {
			err = json.Unmarshal(b, &cur)
		}
		if err == nil {
			if rel, e := workspace.CleanRel(cur.Path); e != nil || rel == "" || rel != cur.Path || cur.Git == "" {
				err = errors.New("invalid")
			}
		}
		if err != nil {
			return nil, invalid("invalid cursor")
		}
	}
	orig, err := d.resolveWSHistory(q.Workspace)
	if err != nil {
		return nil, err
	}
	w := orig
	archived := w.ArchivedAt != 0
	if archived { // read in the repo folders: the worktrees are gone
		if w, err = d.historyRepos(w); err != nil {
			return nil, err
		}
	}
	r, rel, err := fileHistoryPath(orig, w, q.Repo, q.Path)
	if err != nil {
		return nil, err
	}
	res := api.FileHistory{Repo: r.RepoID, Path: rel, Entries: []api.FileHistoryEntry{}}
	if r.RepoID == "" {
		res.Path = q.Path
		res.Note = q.Path + " is in none of the workspace's repos"
		return res, nil
	}
	hi, at := int64(math.MaxInt64), rel
	if q.Cursor != "" {
		hi, at = cur.Hi, cur.Path
	}

	var commits []workspace.FileLogEntry
	next := ""
	readGit := r.HasGit()
	if readGit && archived {
		switch workspace.BranchStateOf(r) {
		case workspace.BranchKept:
		case workspace.BranchDeleted:
			res.Note, readGit = "branch "+r.Branch+" was deleted: its commits are no longer listed", false
		default:
			res.Note, readGit = "the workspace worked in the project folder: it had no branch of its own", false
		}
	} else if readGit && !r.IsWorktree {
		r.Branch = workspace.CurrentBranch(r.Path) // the branch the folder has now ("" detached)
	}
	if readGit {
		fl := workspace.FileLog(ctx, r, rel, cur.Git, q.Limit)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		commits, next, res.Error = fl.Entries, fl.Next, fl.Error
		if remote, err := workspace.RemoteURL(r); err == nil {
			if repo, ok := forge.ParseRemote(remote); ok {
				res.CommitURL = commitURLPrefix(remote, repo, forgeKind(d.forgeAccounts(), repo.Host))
			}
		}
	} else if q.Cursor != "" {
		return nil, invalid("invalid cursor") // a page after the last
	}

	who := &attributions{d: d, sessions: map[string]*attributionSession{}}
	edits, err := d.fileEdits(orig, r.RepoID, who)
	if err != nil {
		return nil, err
	}
	page := timelinePage(commits, edits, hi, next == "", at)
	for _, x := range page.items {
		if c := x.commit; c != nil {
			res.Entries = append(res.Entries, api.FileHistoryEntry{
				Kind: api.FileEntryCommit, Time: c.Time, Path: x.path, SHA: c.SHA, Subject: c.Subject, Body: c.Body, Author: c.Author,
				Status: c.Status, OldPath: c.OldPath, Attribution: who.of(c.Session, c.Turn),
			})
			continue
		}
		res.Entries = append(res.Entries, api.FileHistoryEntry{Kind: api.FileEntryEdit, Time: x.edit.time, Path: x.path, Attribution: who.of(x.edit.session, x.edit.turn)})
	}
	if next != "" {
		b, _ := json.Marshal(fileHistoryCursor{Git: next, Hi: page.lo, Path: page.at})
		res.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	return res, nil
}

// timelineItem is a commit or an edit of a file's timeline, with the
// file's path there.
type timelineItem struct {
	commit *workspace.FileLogEntry
	edit   *fileEdit
	path   string
}

// timeline is one page of a file's timeline: its items, the bound lo
// below which the next page's edits lie, and the file's path at lo.
type timeline struct {
	items []timelineItem
	lo    int64
	at    string
}

// timelinePage merges a page of commits (FileLog's order) with a file's
// edits (newest first): those at or below hi and, unless the page is the
// last, above its oldest commit. An edit goes before the first commit it
// is newer than at the second, and only when it edited the file under the
// path it had there: at, the path at hi, down to the first rename, the
// rename's old path after it.
func timelinePage(commits []workspace.FileLogEntry, edits []fileEdit, hi int64, last bool, at string) timeline {
	lo := int64(math.MinInt64)
	if !last {
		lo = hi
		for _, c := range commits {
			lo = min(lo, c.Time)
		}
	}
	edits = slices.DeleteFunc(slices.Clone(edits), func(e fileEdit) bool { t := second(e.time); return t > hi || t <= lo })
	var items []timelineItem
	flush := func(t int64) {
		for len(edits) > 0 && second(edits[0].time) > t {
			if edits[0].rel == at {
				items = append(items, timelineItem{edit: &edits[0], path: at})
			}
			edits = edits[1:]
		}
	}
	for i := range commits {
		c := &commits[i]
		flush(c.Time)
		items = append(items, timelineItem{commit: c, path: cmp.Or(c.Path, at)})
		// Older than this commit the file had the path it was renamed from.
		at = cmp.Or(c.OldPath, c.Path, at)
	}
	flush(math.MinInt64)
	return timeline{items: items, lo: lo, at: at}
}

// fileEdits lists the turns of w's sessions (and those of the workspaces
// it was restored from) that edited a file of the repo repoID, one per
// session, turn and path, newest first.
func (d *Daemon) fileEdits(w store.Workspace, repoID string, who *attributions) ([]fileEdit, error) {
	chain := map[string]store.Workspace{w.ID: w}
	ids := []string{w.ID}
	for cur := w; cur.RestoredFrom != "" && chain[cur.RestoredFrom].ID == ""; {
		prev, err := d.store.Workspace(cur.RestoredFrom)
		if err != nil {
			break
		}
		chain[prev.ID] = prev
		ids = append(ids, prev.ID)
		cur = prev
	}
	rows, err := d.store.WorkspaceEdits(ids...)
	if err != nil {
		return nil, err
	}
	keys := map[string]func(store.TurnEdit) string{}
	type group struct {
		session string
		turn    int
		rel     string
	}
	last := map[group]int64{}
	for _, row := range rows {
		ws := chain[row.Workspace]
		key := keys[ws.ID]
		if key == nil {
			key = editKey(ws)
			keys[ws.ID] = key
		}
		p := row.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(ws.Path, p) // relative to the agent's directory
		}
		repo, rel, ok := strings.Cut(key(store.TurnEdit{Path: p, Repo: row.Repo, Rel: row.Rel}), "\x00")
		if !ok || repo != repoID {
			continue
		}
		g := group{row.Session, who.turnOf(row.Session, row.Seq), rel}
		last[g] = max(last[g], row.TS)
	}
	out := make([]fileEdit, 0, len(last))
	for g, t := range last {
		out = append(out, fileEdit{session: g.session, turn: g.turn, rel: g.rel, time: t})
	}
	slices.SortFunc(out, func(a, b fileEdit) int {
		return cmp.Or(cmp.Compare(b.time, a.time), strings.Compare(a.session, b.session), cmp.Compare(b.turn, a.turn), strings.Compare(a.rel, b.rel))
	})
	return out, nil
}

// fileHistoryPath finds the repo of w (an archived workspace's in the
// project's folders: repos holds those, orig the workspace as stored) and
// the path in it that workspace.file_history asks for: relative to the repo
// named (or the only one; with several, to the workspace's folder) or
// absolute, under the repo's folder as configured, as the workspace had it
// or with symlinks resolved. A path in none of them gives an empty repo.
func fileHistoryPath(orig, repos store.Workspace, repo, p string) (store.WorkspaceRepo, string, error) {
	invalid := func(err error) error { return &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()} }
	if !filepath.IsAbs(p) && (repo != "" || len(repos.Repos) == 1) {
		r, err := workspace.ResolveRepo(repos, repo)
		if err != nil {
			return r, "", &api.Error{Code: api.CodeNotFound, Message: err.Error()}
		}
		rel, err := workspace.CleanRel(p)
		if err == nil && rel == "" {
			err = errors.New("a file path is required")
		}
		if err != nil {
			return r, "", invalid(err)
		}
		return r, rel, nil
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(orig.Path, p)
	}
	if repo != "" {
		if _, err := workspace.ResolveRepo(repos, repo); err != nil {
			return store.WorkspaceRepo{}, "", &api.Error{Code: api.CodeNotFound, Message: err.Error()}
		}
	}
	p = filepath.Clean(p)
	paths := []string{p}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		paths = append(paths, real)
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil { // a file that is gone
		paths = append(paths, filepath.Join(dir, filepath.Base(p)))
	}
	was := map[string]string{}
	for _, r := range orig.Repos {
		was[r.RepoID] = r.Path
	}
	var best store.WorkspaceRepo
	bestRel := ""
	for _, r := range repos.Repos {
		if repo != "" && repo != r.RepoID && repo != strings.TrimPrefix(r.RepoID, repos.ProjectID+"/") {
			continue
		}
		roots := []string{filepath.Clean(r.Path), filepath.Clean(cmp.Or(was[r.RepoID], r.Path))}
		for _, root := range roots[:2] {
			if real, err := filepath.EvalSymlinks(root); err == nil {
				roots = append(roots, real)
			}
		}
		for _, root := range roots {
			for _, x := range paths {
				rel, err := filepath.Rel(root, x)
				if err != nil || !filepath.IsLocal(rel) {
					continue
				}
				// The innermost repo of nested ones: the shortest path in it.
				if best.RepoID == "" || len(rel) < len(bestRel) {
					best, bestRel = r, filepath.ToSlash(rel)
				}
			}
		}
	}
	return best, bestRel, nil
}
