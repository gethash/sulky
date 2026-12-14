package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/store"
)

// Search limits (workspace.files with query, workspace.grep).
const (
	MaxIndexFiles     = 100_000 // per workspace
	DefaultSearchHits = 50
	MaxSearchHits     = 200
	DefaultGrepHits   = 200
	MaxGrepHits       = 500
	maxGrepText       = 400 // bytes of a hit's line
)

// RecentWindow: a file modified within it counts as recent in a search.
var RecentWindow = 24 * time.Hour

// What lifts a file in a search. Each step is larger than any match score
// (at most 3000) and than the steps below it together, so the order is
// changed, read, recent, the rest, and how well the path matches decides
// within each.
const (
	bonusChanged = 16000
	bonusRead    = 8000
	bonusRecent  = 4000
)

// FileIndex lists the files of a workspace's repos for searching: what git
// tracks and what is untracked but not ignored, with the files the
// workspace's diff changes. Modification times are read lazily, once per
// index.
type FileIndex struct {
	Files     []IndexedFile
	Truncated bool // over MaxIndexFiles
	// Changed: "repo id\x00path" → git's letter from the workspace's diff;
	// Lines the lines it adds and deletes there (not for a binary file).
	Changed map[string]string
	Lines   map[string][2]int

	mu       sync.Mutex
	snapshot bool          // archived snapshot entries have no working-tree mtime
	mtime    map[int]int64 // by index in Files; -1: gone
}

// IndexedFile is one file of a FileIndex.
type IndexedFile struct {
	RepoID string
	Repo   string // short name
	Path   string // relative to the repo, "/"-separated
	repo   string // its repo's path
	lower  string // Path in lower case
	base   int    // where the base name starts in Path
}

// Key is how FileIndex.Changed and the read sets name a file.
func Key(repoID, path string) string { return repoID + "\x00" + path }

// BuildIndex lists each git repo of w (ls-files of tracked and untracked,
// not ignored files: one process, no repo code, no descent into
// submodules) and takes the changed files from the workspace's diff.
func BuildIndex(w store.Workspace, copyFiles []string) (*FileIndex, error) {
	ix := &FileIndex{Changed: map[string]string{}, Lines: map[string][2]int{}, mtime: map[int]int64{}}
	var errs []string
	for _, r := range w.Repos {
		short := strings.TrimPrefix(r.RepoID, w.ProjectID+"/")
		o, e, err := gitRead(r.Path, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		if err != nil {
			if strings.Contains(e, "not a git repository") {
				continue // plain folder
			}
			errs = append(errs, fmt.Sprintf("%s: git ls-files: %v: %s", short, err, strings.TrimSpace(e)))
			continue
		}
		seen := map[string]bool{}
		for _, p := range zlines(o) {
			// an unmerged file comes once per stage; a nested repo as "dir/"
			if p == "" || seen[p] || strings.HasSuffix(p, "/") {
				continue
			}
			seen[p] = true
			if len(ix.Files) >= MaxIndexFiles {
				ix.Truncated = true
				break
			}
			ix.Files = append(ix.Files, IndexedFile{RepoID: r.RepoID, Repo: short, Path: p, repo: r.Path,
				lower: strings.ToLower(p), base: strings.LastIndexByte(p, '/') + 1})
		}
	}
	for _, d := range Diff(w, DiffOptions{CopyFiles: copyFiles, NoStat: true}) {
		for _, n := range d.Numstat {
			ix.Changed[Key(d.Repo, n.Path)] = n.Status
			if !n.Binary {
				ix.Lines[Key(d.Repo, n.Path)] = [2]int{n.Added, n.Deleted}
			}
		}
		for _, f := range d.Files {
			if _, ok := ix.Changed[Key(d.Repo, f)]; !ok {
				ix.Changed[Key(d.Repo, f)] = "M"
			}
		}
	}
	if len(errs) > 0 {
		return ix, errors.New(strings.Join(errs, "; "))
	}
	return ix, nil
}

// modTime returns file i's modification time (unix ms), -1 when it is gone
// (a tracked file deleted in the worktree).
func (ix *FileIndex) modTime(i int) int64 {
	if ix.snapshot {
		return 0
	}
	ix.mu.Lock()
	t, ok := ix.mtime[i]
	ix.mu.Unlock()
	if ok {
		return t
	}
	f := ix.Files[i]
	t = -1
	if fi, err := os.Lstat(filepath.Join(f.repo, filepath.FromSlash(f.Path))); err == nil {
		t = fi.ModTime().UnixMilli()
	}
	ix.mu.Lock()
	ix.mtime[i] = t
	ix.mu.Unlock()
	return t
}

// SearchOptions: Query is matched against each path (empty: every file,
// ranked by what lifts it alone); Read names the files the agent read or
// edited (by Key); Repo limits the search to one repo (id or short name).
type SearchOptions struct {
	Query string
	Limit int
	Read  map[string]bool
	Repo  string
	Now   time.Time
}

// Search ranks the index's files for a query: first the files the
// workspace's diff changes, then those the agent read, then those
// modified within RecentWindow, then the rest; within each by how well
// the path matches (a run of the letters in the base name first, at its
// start best, then in the path; scattered letters at word starts beat
// others; a shorter name wins a tie: "tot" finds total.ts before
// totals.go). Files gone from the worktree are left out. At most
// MaxSearchHits.
func (ix *FileIndex) Search(o SearchOptions) []FileEntry {
	limit := o.Limit
	if limit <= 0 {
		limit = DefaultSearchHits
	}
	limit = min(limit, MaxSearchHits)
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	q := strings.ToLower(strings.Join(strings.Fields(o.Query), ""))
	recent := o.Now.Add(-RecentWindow).UnixMilli()
	type hit struct {
		i     int
		score int
		mtime int64
		why   string
	}
	var hits []hit
	for i, f := range ix.Files {
		if o.Repo != "" && o.Repo != f.RepoID && o.Repo != f.Repo {
			continue
		}
		m := 0
		if q != "" {
			var ok bool
			if m, ok = matchPath(q, f.Path, f.lower, f.base); !ok {
				continue
			}
		}
		h := hit{i: i, score: m}
		k := Key(f.RepoID, f.Path)
		if _, ok := ix.Changed[k]; ok {
			h.score += bonusChanged
			h.why = "changed"
		}
		if o.Read[k] {
			h.score += bonusRead
			if h.why == "" {
				h.why = "read"
			}
		}
		hits = append(hits, h)
	}
	// Times only for what matched: an empty query stats every file, once
	// per index.
	kept := hits[:0]
	for _, h := range hits {
		h.mtime = ix.modTime(h.i)
		if h.mtime < 0 {
			continue
		}
		if h.mtime >= recent {
			h.score += bonusRecent
			if h.why == "" {
				h.why = "recent"
			}
		}
		kept = append(kept, h)
	}
	hits = kept
	sort.Slice(hits, func(a, b int) bool {
		x, y := hits[a], hits[b]
		if x.score != y.score {
			return x.score > y.score
		}
		if q == "" && x.mtime != y.mtime {
			return x.mtime > y.mtime
		}
		fx, fy := ix.Files[x.i], ix.Files[y.i]
		if len(fx.Path) != len(fy.Path) {
			return len(fx.Path) < len(fy.Path)
		}
		if fx.Path != fy.Path {
			return fx.Path < fy.Path
		}
		return fx.RepoID < fy.RepoID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]FileEntry, 0, len(hits))
	for _, h := range hits {
		f := ix.Files[h.i]
		k := Key(f.RepoID, f.Path)
		e := FileEntry{Name: f.Path[f.base:], Path: f.Path, Repo: f.Repo, Score: h.score, Why: h.why,
			Status: ix.Changed[k], Added: ix.Lines[k][0], Deleted: ix.Lines[k][1]}
		if fi, err := os.Lstat(filepath.Join(f.repo, filepath.FromSlash(f.Path))); err == nil {
			e.Size = fi.Size()
			e.Dir = fi.IsDir() // a submodule
		}
		out = append(out, e)
	}
	return out
}

// matchPath scores how well q (lower case, no spaces) matches a path
// (lower: the path in lower case; base: where its base name starts); ok
// is false when q is not a subsequence of it. A q with a "/" is matched
// against the whole path only.
func matchPath(q, path, lower string, base int) (int, bool) {
	penalty := 2*(len(path)-base) + len(path)/2
	if !strings.Contains(q, "/") {
		if i := strings.Index(lower[base:], q); i >= 0 {
			switch {
			case i == 0:
				return 3000 - penalty, true
			case boundary(path, base+i):
				return 2500 - penalty, true
			default:
				return 2000 - penalty, true
			}
		}
	}
	if i := strings.Index(lower, q); i >= 0 {
		s := 1500
		if boundary(path, i) {
			s += 200
		}
		return s - penalty, true
	}
	s, ok := subsequence(q, path, lower, base)
	return s - penalty, ok
}

// subsequence scores q as scattered letters of the path: each letter
// prefers a word start or the place right after the previous letter, as
// long as the rest still fits after it.
func subsequence(q, path, lower string, base int) (int, bool) {
	n := len(q)
	limit := make([]int, n) // the last place q[k] may take
	j := len(lower) - 1
	for k := n - 1; k >= 0; k-- {
		for j >= 0 && lower[j] != q[k] {
			j--
		}
		if j < 0 {
			return 0, false
		}
		limit[k] = j
		j--
	}
	score, pos, last := 0, 0, -2
	for k := 0; k < n; k++ {
		at := -1
		for i := pos; i <= limit[k]; i++ {
			if lower[i] != q[k] {
				continue
			}
			if at < 0 {
				at = i
			}
			if i == last+1 || boundary(path, i) {
				at = i
				break
			}
		}
		score += 10
		if at == last+1 {
			score += 50
		}
		if boundary(path, at) {
			score += 80
		}
		if at >= base {
			score += 30
		}
		last, pos = at, at+1
	}
	return min(score, 1400), true
}

// boundary: i starts a word of the path (after a separator, or a capital
// after a small letter).
func boundary(path string, i int) bool {
	if i == 0 {
		return true
	}
	p, c := path[i-1], path[i]
	switch p {
	case '/', '_', '-', '.', ' ':
		return true
	}
	return p >= 'a' && p <= 'z' && c >= 'A' && c <= 'Z'
}

// GrepHit is one line a search in the files found.
type GrepHit struct {
	Repo   string `json:"repo"` // short name
	Path   string `json:"path"` // relative to the repo
	Line   int    `json:"line"`
	Column int    `json:"column"` // of the first match, in bytes from 1
	Text   string `json:"text"`   // the line, cut at 400 bytes
}

// GrepOptions: Query is a fixed string unless Regex (extended regular
// expression); case is ignored unless MatchCase. Paths, by repo id,
// limits a repo to those files (nil: all; an empty list skips the repo).
type GrepOptions struct {
	Query     string
	Regex     bool
	MatchCase bool
	Limit     int
	Paths     map[string][]string
}

// Grep searches the files of the given repos with git grep: tracked and
// untracked files, not ignored ones, binary files skipped, no descent
// into submodules, no textconv. It returns at most Limit (≤ MaxGrepHits)
// hits and whether more were found.
func Grep(w store.Workspace, repos []store.WorkspaceRepo, o GrepOptions) ([]GrepHit, bool, error) {
	if o.Query == "" {
		return nil, false, errors.New("grep: empty query")
	}
	limit := o.Limit
	if limit <= 0 {
		limit = DefaultGrepHits
	}
	limit = min(limit, MaxGrepHits)
	var out []GrepHit
	truncated := false
	for _, r := range repos {
		if len(out) >= limit {
			truncated = true
			break
		}
		paths, only := o.Paths[r.RepoID]
		if o.Paths != nil && (!only || len(paths) == 0) {
			continue
		}
		args := []string{"grep", "-n", "--column", "-I", "--untracked", "--null", "--no-color", "--max-count=" + strconv.Itoa(limit)}
		if !o.MatchCase {
			args = append(args, "-i")
		}
		if o.Regex {
			args = append(args, "-E")
		} else {
			args = append(args, "-F")
		}
		args = append(args, "-e", o.Query, "--")
		args = append(args, paths...)
		env, err := filtersOff(r.Path)
		if err != nil {
			return out, truncated, err
		}
		env = append(env, "GIT_LITERAL_PATHSPECS=1")
		stdout, stderr, err := gitExec(r.Path, "", env, args...)
		if err != nil {
			if exitCode(err) == 1 && strings.TrimSpace(stderr) == "" {
				continue // nothing found
			}
			if strings.Contains(stderr, "not a git repository") {
				continue
			}
			return out, truncated, fmt.Errorf("git grep: %v: %s", err, strings.TrimSpace(stderr))
		}
		short := strings.TrimPrefix(r.RepoID, w.ProjectID+"/")
		for _, l := range strings.Split(stdout, "\n") {
			// path NUL line NUL column NUL text
			f := strings.SplitN(l, "\x00", 4)
			if len(f) != 4 {
				continue
			}
			if len(out) >= limit {
				truncated = true
				break
			}
			line, _ := strconv.Atoi(f[1])
			col, _ := strconv.Atoi(f[2])
			text := strings.TrimSuffix(f[3], "\r")
			if len(text) > maxGrepText {
				text = text[:maxGrepText]
				for len(text) > 0 && !utf8.ValidString(text) {
					text = text[:len(text)-1]
				}
			}
			out = append(out, GrepHit{Repo: short, Path: f[0], Line: line, Column: col, Text: strings.ToValidUTF8(text, "�")})
		}
	}
	return out, truncated, nil
}

// LineTurns is a range of lines (from 1, both included) that one turn last
// wrote: Turn is the seq that ended it, Session its session.
type LineTurns struct {
	From    int    `json:"from"`
	To      int    `json:"to"`
	Turn    int64  `json:"turn"`
	Session string `json:"session"`
}

// TurnRef names a turn: the seq that ended it and its session (seqs count
// per session).
type TurnRef struct {
	Seq     int64  `json:"seq"`
	Session string `json:"session"`
}

// maxTurnsFile: a larger file gets no line turns (blame reads it whole).
const maxTurnsFile = 4 << 20

// FileTurns says which turn last wrote each line of a file of repo r (rel:
// relative to the repo) as it is in the working tree: blame over the
// workspace's snapshot chain, like Provenance does per hunk. turnOf maps a
// snapshot commit that ended a turn to that turn; lines of any other
// commit, or not committed to a snapshot, are left out. Runs no repo code.
func FileTurns(wsID string, r store.WorkspaceRepo, rel string, turnOf map[string]TurnRef) []LineTurns {
	if len(turnOf) == 0 {
		return nil
	}
	abs := filepath.Join(r.Path, filepath.FromSlash(rel))
	if fi, err := os.Lstat(abs); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxTurnsFile {
		return nil
	}
	tip, err := gitOut(r.Path, "rev-parse", "--verify", "--quiet", SnapshotRef(wsID)+"^{commit}")
	if err != nil {
		return nil
	}
	env, err := filtersOff(r.Path)
	if err != nil {
		return nil
	}
	env = append(env, "GIT_LITERAL_PATHSPECS=1")
	o, _, err := gitExec(r.Path, "", env, "blame", "--porcelain", "--no-textconv", "--contents", abs, strings.TrimSpace(tip), "--", rel)
	if err != nil {
		return nil // not in the snapshots (never seen at a turn's end), binary
	}
	return blameTurns(o, turnOf)
}

// SnapshotFileTurns attributes the lines at a recorded tree rather than
// at the live checkout.
func SnapshotFileTurns(ctx context.Context, r store.WorkspaceRepo, commit string, f FileContent, turnOf map[string]TurnRef) []LineTurns {
	if len(turnOf) == 0 || f.Size > maxTurnsFile {
		return nil
	}
	var out strings.Builder
	if err := snapshotGit(ctx, &out, r, "blame", "--porcelain", "--no-textconv", commit, "--", f.Path); err != nil {
		return nil
	}
	return blameTurns(out.String(), turnOf)
}

func blameTurns(o string, turnOf map[string]TurnRef) []LineTurns {
	lines := blameLines(o)
	nums := make([]int, 0, len(lines))
	for n := range lines {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	var out []LineTurns
	for _, n := range nums {
		t, ok := turnOf[lines[n]]
		if !ok {
			continue
		}
		if k := len(out) - 1; k >= 0 && out[k].To == n-1 && out[k].Turn == t.Seq && out[k].Session == t.Session {
			out[k].To = n
			continue
		}
		out = append(out, LineTurns{From: n, To: n, Turn: t.Seq, Session: t.Session})
	}
	return out
}
