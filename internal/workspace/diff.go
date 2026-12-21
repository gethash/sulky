package workspace

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/gethash/sulky/internal/store"
)

// MaxPatch caps the patch size per repo.
const MaxPatch = 4 << 20

// RepoDiff is the diff of one repo of a workspace against its base (§10.3).
type RepoDiff struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	// RealPath is Path with symlinks resolved, where that differs
	// (/private/tmp/… for /tmp/…, a linked ~/src): harnesses name files as
	// getcwd reports them, so an edit's file matches the repo's files
	// under either.
	RealPath  string   `json:"real_path,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Base      string   `json:"base"`       // branch/commit compared against
	MergeBase string   `json:"merge_base"` // commit actually diffed against
	Files     []string `json:"files"`      // changed files (incl. untracked)
	Untracked []string `json:"untracked,omitempty"`
	// Numstat has the lines added and deleted per file, untracked files
	// included (all lines added).
	Numstat []FileStat `json:"numstat,omitempty"`
	// CopyFiles are the changed files that match the project's copy_files:
	// a commit never takes them.
	CopyFiles []string `json:"copy_files,omitempty"`
	// Ahead and Behind count the commits of the workspace branch that are
	// not in its base and those of the base that are not in the branch;
	// BehindOrigin those of origin/<base> not in the branch (as last
	// fetched: sulky fetches only when the person asks, project.fetch).
	// Zero without a branch.
	Ahead        int `json:"ahead,omitempty"`
	Behind       int `json:"behind,omitempty"`
	BehindOrigin int `json:"behind_origin,omitempty"`
	// BranchTip and OriginTip are the commits the branch and
	// refs/remotes/origin/<base> pointed to when Ahead and the others were
	// computed ("" for one that does not resolve, or without a branch),
	// for the daemon to compare with what the forge says.
	BranchTip string `json:"-"`
	OriginTip string `json:"-"`
	// UpstreamTip is what refs/remotes/origin/<branch> pointed to: the
	// branch as last fetched or pushed, a commit the forge knows (the
	// local branch may hold commits it never saw). "" without it.
	UpstreamTip string `json:"-"`
	Stat        string `json:"stat"`
	Patch       string `json:"patch,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	Error       string `json:"error,omitempty"`
	// Hunks are the patch's hunks with the turns that wrote them
	// (provenance), with DiffOptions.TurnOf.
	Hunks []Hunk `json:"hunks,omitempty"`
	// TurnLines, with the hunks, count per file and finished turn the
	// patch's lines that turn added and removed, by path, session and
	// turn. A file whose lines blame could not read in full (binary, past
	// MaxBlameFiles, cut off by Truncated) has none, nor has a pair that
	// counts nothing: no entry means no number to show.
	TurnLines []TurnLines `json:"turn_lines,omitempty"`
}

// FileStat is the size of one file's change.
type FileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"`
	// Status is git's letter for the change: A(dded), M(odified),
	// D(eleted), R(enamed), C(opied), T(ype changed); untracked files are A.
	Status string `json:"status,omitempty"`
	// OldPath is where a renamed or copied file came from.
	OldPath string `json:"old_path,omitempty"`
	// Uncommitted: the file also differs from the workspace's last commit
	// (changed in the index or worktree, or untracked), not only from the
	// base. Set with DiffOptions.Uncommitted.
	Uncommitted bool `json:"uncommitted,omitempty"`
}

// DiffOptions says what Diff adds besides the file list and line counts.
type DiffOptions struct {
	Patch     bool     // the patch itself (capped at MaxPatch)
	CopyFiles []string // the project's copy_files: matches are listed in RepoDiff.CopyFiles
	NoStat    bool     // leave RepoDiff.Stat empty (the background git check needs no summary)
	// Uncommitted marks the files that also differ from the last commit
	// (one git status per repo more).
	Uncommitted bool
	// From replaces the merge-base per repo id with another commit (HEAD
	// for the uncommitted changes, a snapshot); repos it does not name are
	// left out. To, per repo id, compares with that commit instead of the
	// working tree: a tree-to-tree diff, without untracked files.
	From map[string]string
	To   map[string]string
	// Committed compares with HEAD instead of the working tree: what the
	// branch committed since it left its base, tree to tree, without
	// uncommitted changes or untracked files (workspace.diff scope
	// commits). Its provenance (TurnOf) blames HEAD's lines over the
	// snapshot chain.
	Committed bool
	// TurnOf, with Patch, maps the workspace's snapshot commits that ended
	// a turn to that turn (its seq and session): RepoDiff.Hunks then says
	// which turn wrote what.
	TurnOf map[string]TurnRef
	// IgnoreWhitespace, with Patch, diffs the patch with -w (untracked
	// files too). Only the patch and its Hunks change: Files, Numstat and
	// Stat still count every changed line, so a file that changed only in
	// whitespace stays listed and has no hunk in the patch.
	IgnoreWhitespace bool
	// Context, with Patch, is the patch's lines of context (-U); 0 leaves
	// git's default (3), more than MaxContext counts as MaxContext.
	Context int
	// Path, relative to each repo and checked with CleanDiffPath, keeps the
	// whole result (files, counts, stat, patch, hunks) to that file, or the
	// files under it for a folder. A rename is kept whole when either of
	// its paths matches.
	Path string
}

// MaxContext caps DiffOptions.Context.
const MaxContext = 10000

// CleanDiffPath checks a path for DiffOptions.Path: relative, inside the
// repo once cleaned (no leading ".."), not the repo itself. It returns the
// path cleaned and with forward slashes.
func CleanDiffPath(p string) (string, error) {
	if p == "" {
		return "", errors.New("path: empty")
	}
	if filepath.IsAbs(p) {
		return "", fmt.Errorf("path %q: not relative to the repo", p)
	}
	c := filepath.ToSlash(filepath.Clean(p))
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("path %q: outside the repo", p)
	}
	return c, nil
}

// underPath says whether f is p or lies under the folder p, as git's
// literal pathspec matches.
func underPath(f, p string) bool {
	return f == p || strings.HasPrefix(f, p+"/")
}

// emptyTree is the id of the empty tree in the repo at dir (it differs
// between SHA-1 and SHA-256 repos); hash-object without -w writes nothing.
func emptyTree(dir string) (string, error) {
	out, errOut, err := gitRun(dir, "", "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", fmt.Errorf("empty tree: %s", strings.TrimSpace(out+errOut))
	}
	return strings.TrimSpace(out), nil
}

// Diff compares each git repo of the workspace with its base: committed and
// uncommitted changes plus untracked files. In the main workspace (no
// worktree) it shows the uncommitted changes against HEAD.
func Diff(w store.Workspace, o DiffOptions) []RepoDiff {
	var out []RepoDiff
	for _, r := range w.Repos {
		if d, ok := diffRepo(w, r, o); ok {
			out = append(out, d)
		}
	}
	return out
}

// diffRepo diffs one repo of the workspace and reports whether it belongs
// in the result (false for a plain folder or a repo DiffOptions.From leaves
// out).
func diffRepo(w store.Workspace, r store.WorkspaceRepo, o DiffOptions) (RepoDiff, bool) {
	d := RepoDiff{Repo: r.RepoID, Path: r.Path, Branch: r.Branch, Base: r.Base}
	if real, err := filepath.EvalSymlinks(r.Path); err == nil && real != filepath.Clean(r.Path) {
		d.RealPath = real
	}
	if d.Base == "" {
		d.Base = "HEAD"
	}
	// One git process resolves what the merge base and the position
	// depend on; while none of it moves, both come from the cache.
	names := []string{"HEAD", d.Base}
	withPos := r.Branch != "" && r.Base != ""
	if withPos {
		names = append(names, tip(r), "refs/remotes/origin/"+r.Base, "refs/remotes/origin/"+r.Branch)
	}
	shas, err := resolveRefs(r.Path, names)
	if err != nil {
		return d, false // plain folder
	}
	facts := cachedFacts(r.Path, factsKey(names, shas))
	to := o.To[r.RepoID]
	if o.Committed && to == "" {
		if shas[0] == "" {
			d.Error = "HEAD: no commit yet"
			return d, true
		}
		to = shas[0]
	}
	if o.From != nil {
		from, ok := o.From[r.RepoID]
		if !ok {
			return d, false
		}
		d.MergeBase = from
	} else {
		if !facts.mbOK && shas[0] == "" {
			// No commit yet (an unborn HEAD): everything in the folder is
			// new, so the base is the empty tree.
			t, err := emptyTree(r.Path)
			if err != nil {
				d.Error = err.Error()
				return d, true
			}
			facts.mergeBase = t
		} else if !facts.mbOK {
			mb, err := gitOut(r.Path, "merge-base", cmp.Or(shas[0], "HEAD"), cmp.Or(shas[1], d.Base))
			if err != nil {
				d.Error = "merge-base: " + strings.TrimSpace(mb)
				return d, true
			}
			facts.mergeBase, facts.mbOK = strings.TrimSpace(mb), shas[0] != "" && shas[1] != ""
		}
		d.MergeBase = facts.mergeBase
	}
	// The commits (or commit and working tree) compared.
	revs := []string{d.MergeBase}
	if to != "" {
		revs = append(revs, to)
	}
	if withPos {
		if !facts.posOK {
			facts.pos, facts.posOK = position(r.Path, shas[1], shas[2], shas[3])
		}
		d.Ahead, d.Behind, d.BehindOrigin = facts.pos[0], facts.pos[1], facts.pos[2]
		d.BranchTip, d.OriginTip, d.UpstreamTip = shas[2], shas[3], shas[4]
	}
	storeFacts(r.Path, facts)
	// Reads of the working tree run without the repo's filters, and do
	// not look into submodules (that would be a git run under their own
	// config); a submodule moved to another commit still shows.
	env, err := filtersOff(r.Path)
	if err != nil {
		d.Error = err.Error()
		return d, true
	}
	// read runs one git read of the diff and keeps its first failure:
	// dropping it would report a clean repo. `git diff --no-index`
	// exits 1 when the files differ, its normal case for an untracked
	// file's patch, so that status is no failure.
	read := func(args ...string) string {
		o, e, err := gitExec(r.Path, "", env, args...)
		if err != nil && d.Error == "" && !(exitCode(err) == 1 && slices.Contains(args, "--no-index")) {
			d.Error = fmt.Sprintf("git %s: %v", gitVerb(args), err)
			if s := strings.TrimSpace(e); s != "" {
				d.Error += ": " + s
			}
		}
		return o
	}
	diff := []string{"diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty"}
	// -M explicitly: a person's diff.renames=false must not turn a
	// rename into a delete and an add here.
	numstat := append(diff, "--raw", "--numstat", "-z", "-M")
	// With a Path the summary needs the pathspec, which needs the
	// numstat first (a rename's other side): its own run then.
	oneRun := !o.NoStat && o.Path == ""
	if oneRun {
		// The summary comes from the same run, after the last NUL of the
		// numstat records (it has none: -z does not change it). With -M
		// like the counts, whatever the person's diff.renames says.
		numstat = append(numstat, "--stat")
	}
	raw := read(append(numstat, revs...)...)
	if oneRun {
		i := strings.LastIndexByte(raw, 0)
		raw, d.Stat = raw[:i+1], raw[i+1:]
	}
	d.Numstat = parseNumstat(raw)
	// The pathspec that keeps git to Path: literal (no glob), and a
	// rename's both sides, so -M still pairs them.
	var only []string
	if o.Path != "" {
		only = []string{"--", ":(literal)" + o.Path}
		d.Numstat = slices.DeleteFunc(d.Numstat, func(f FileStat) bool {
			return !underPath(f.Path, o.Path) && (f.OldPath == "" || !underPath(f.OldPath, o.Path))
		})
		for _, f := range d.Numstat {
			for _, p := range []string{f.Path, f.OldPath} {
				if p != "" && !underPath(p, o.Path) {
					only = append(only, ":(literal)"+p)
				}
			}
		}
	}
	for _, f := range d.Numstat {
		d.Files = append(d.Files, f.Path)
	}
	tracked := len(d.Numstat) > 0
	if o.Path != "" && !o.NoStat && tracked {
		d.Stat = read(append(append(append(slices.Clip(diff), "--stat", "-M"), revs...), only...)...)
	}
	if to == "" {
		d.Untracked = zlines(read(append([]string{"ls-files", "-z", "--others", "--exclude-standard"}, only...)...))
	}
	budget := int64(maxCount)
	for _, f := range d.Untracked {
		n, bin := countLines(filepath.Join(r.Path, f), &budget)
		d.Numstat = append(d.Numstat, FileStat{Path: f, Added: n, Binary: bin, Status: "A"})
	}
	d.Files = append(d.Files, d.Untracked...)
	switch {
	case !o.Uncommitted || o.Committed || len(d.Numstat) == 0:
	case to == "" && shas[0] != "" && d.MergeBase == shas[0]:
		// Compared with HEAD itself: every file listed differs from the
		// last commit, which is all git status would add.
		for i := range d.Numstat {
			d.Numstat[i].Uncommitted = true
		}
	default:
		changed := map[string]bool{}
		for _, e := range parseStatusEntries(read("status", "--porcelain", "-z", "--untracked-files=all", "--ignore-submodules=dirty")) {
			changed[e.path] = true
			if e.old != "" {
				changed[e.old] = true
			}
		}
		for i, f := range d.Numstat {
			d.Numstat[i].Uncommitted = changed[f.Path] || (f.OldPath != "" && changed[f.OldPath])
		}
	}
	if len(o.CopyFiles) > 0 {
		// git's own pathspec matching, as in Commit, so the diff marks
		// exactly what a commit leaves out. Each list only narrows one
		// Diff already has, so an empty one needs no run.
		specs := copySpecs(o.CopyFiles, false)
		if tracked {
			d.CopyFiles = zlines(read(append(append(append(diff, "--name-only", "-z"), revs...), append([]string{"--"}, specs...)...)...))
		}
		if len(d.Untracked) > 0 {
			d.CopyFiles = append(d.CopyFiles, zlines(read(append([]string{"ls-files", "-z", "--others", "--exclude-standard", "--"}, specs...)...))...)
		}
		if o.Path != "" {
			d.CopyFiles = slices.DeleteFunc(d.CopyFiles, func(f string) bool { return !slices.Contains(d.Files, f) })
		}
	}
	if len(d.Untracked) > 0 && !o.NoStat {
		d.Stat += strings.Join(prefix("?? ", d.Untracked), "\n") + "\n"
	}
	if o.Patch {
		// Fixed a/ and b/ prefixes, unquoted names and renames, whatever
		// the person's diff.noprefix, diff.mnemonicPrefix, core.quotePath
		// or diff.renames say: clients parse this patch.
		patch := append(append([]string{"-c", "core.quotePath=false"}, diff...), "-M", "--src-prefix=a/", "--dst-prefix=b/")
		if o.IgnoreWhitespace {
			patch = append(patch, "-w")
		}
		if o.Context > 0 {
			patch = append(patch, "-U"+strconv.Itoa(min(o.Context, MaxContext)))
		}
		var buf bytes.Buffer
		if o.Path == "" || tracked {
			buf.WriteString(read(append(append(slices.Clip(patch), revs...), only...)...))
		}
		for _, f := range d.Untracked {
			if buf.Len() > MaxPatch {
				break
			}
			// git reads the whole file for its patch: one that cannot fit
			// what is left of MaxPatch stays out (truncated says so).
			if fi, err := os.Lstat(filepath.Join(r.Path, f)); err == nil && fi.Mode().IsRegular() && fi.Size() > int64(MaxPatch-buf.Len()) {
				d.Truncated = true
				continue
			}
			// --no-index exits 1 when files differ; output is still the patch.
			buf.WriteString(read(append(slices.Clip(patch), "--no-index", "--", "/dev/null", f)...))
		}
		d.Patch = buf.String()
		if len(d.Patch) > MaxPatch {
			d.Patch, d.Truncated = d.Patch[:MaxPatch], true
		}
		if o.TurnOf != nil && o.Committed {
			d.Hunks, d.TurnLines = provenance(w.ID, r, d.MergeBase, "", to, ParseHunks(d.Patch), o.TurnOf)
		} else if o.TurnOf != nil {
			d.Hunks, d.TurnLines = provenance(w.ID, r, d.MergeBase, to, "", ParseHunks(d.Patch), o.TurnOf)
		}
		if n := len(d.Hunks); d.Truncated && n > 0 {
			// The patch may end inside its last file: its counts would
			// be short.
			cut := d.Hunks[n-1].Path
			d.TurnLines = slices.DeleteFunc(d.TurnLines, func(t TurnLines) bool { return t.Path == cut })
		}
	}
	return d, true
}

// position counts the commits between the workspace branch (tip) and its
// base, and those of origin/<base> the branch does not have, from the ids
// resolveRefs gave ("" for a ref that is missing). Errors count as 0: the
// position is a hint, never a reason to fail a diff; ok is false then, so
// it is not cached.
func position(dir, base, tip, origin string) (pos [3]int, ok bool) {
	if base == "" || tip == "" {
		return pos, false
	}
	o, err := gitOut(dir, "rev-list", "--left-right", "--count", base+"..."+tip, "--")
	if err == nil {
		pos[1], pos[0], ok = countPair(o)
	}
	if origin != "" {
		o, err := gitOut(dir, "rev-list", "--count", tip+".."+origin, "--")
		n, perr := strconv.Atoi(strings.TrimSpace(o))
		if err != nil || perr != nil {
			return pos, false
		}
		pos[2] = n
	}
	return pos, ok
}

// parseNumstat reads `git diff --raw --numstat -z`. The raw records come
// first, ":<modes> <shas> <letter>[score]\0path\0" (two paths for a rename
// or copy), then the numstat records, "added\tdeleted\tpath\0" or for a
// rename "added\tdeleted\t\0old\0new\0"; binary files show "-". Without
// raw records (plain --numstat) the result just has no status.
func parseNumstat(s string) []FileStat {
	type raw struct{ status, old string }
	raws := map[string]raw{}
	var out []FileStat
	tok := strings.Split(s, "\x00")
	for i := 0; i < len(tok); i++ {
		if strings.HasPrefix(tok[i], ":") {
			f := strings.Fields(tok[i])
			if len(f) == 0 || i+1 >= len(tok) {
				continue
			}
			letter := f[len(f)-1][:1]
			if (letter == "R" || letter == "C") && i+2 < len(tok) {
				raws[tok[i+2]] = raw{letter, tok[i+1]}
				i += 2
			} else {
				raws[tok[i+1]] = raw{status: letter}
				i++
			}
			continue
		}
		f := strings.SplitN(tok[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		st := FileStat{Path: f[2], Binary: f[0] == "-"}
		st.Added, _ = strconv.Atoi(f[0])
		st.Deleted, _ = strconv.Atoi(f[1])
		if st.Path == "" && i+2 < len(tok) { // rename: old, new follow
			st.OldPath, st.Path = tok[i+1], tok[i+2]
			i += 2
		}
		if r, ok := raws[st.Path]; ok {
			st.Status = r.status
			if r.old != "" {
				st.OldPath = r.old
			}
		}
		out = append(out, st)
	}
	return out
}

// maxCount caps how much of a repo's untracked files countLines reads in
// one diff; beyond it counts are lower bounds (a stray dump must not stall
// the background git check).
const maxCount = 32 << 20

// countLines counts the lines of an untracked file the way git's numstat
// would: binary when its first 8000 bytes hold a NUL, a symlink is one line.
// It reads at most *budget bytes and lowers the budget by what it read.
func countLines(path string, budget *int64) (int, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return 1, false
	}
	if !fi.Mode().IsRegular() || *budget <= 0 {
		return 0, false
	}
	// Non-blocking, and checked again after the open: a file swapped for
	// a FIFO in between must not block the reader.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return 0, false
	}
	lr := &io.LimitedReader{R: f, N: *budget}
	defer func() { *budget = lr.N }()
	br := bufio.NewReaderSize(lr, 8192)
	head, _ := br.Peek(8000)
	if bytes.IndexByte(head, 0) >= 0 {
		return 0, true
	}
	n, last := 0, byte('\n')
	buf := make([]byte, 64<<10)
	for {
		k, err := br.Read(buf)
		n += bytes.Count(buf[:k], []byte{'\n'})
		if k > 0 {
			last = buf[k-1]
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return n, false
			}
			break
		}
	}
	if last != '\n' {
		n++ // a last line without newline counts
	}
	return n, false
}

// zlines splits NUL-separated git output (-z: paths unquoted).
func zlines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\x00") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func prefix(p string, ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = p + s
	}
	return out
}
