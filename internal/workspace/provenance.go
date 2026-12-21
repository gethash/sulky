package workspace

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/gethash/sulky/internal/store"
)

// Hunk is one hunk of a file's patch and the turns that wrote its added
// lines: Turns holds the seq that ended each such turn (session_turn.seq),
// 0 for lines no finished turn wrote (the person between turns, a commit
// from before sulky's snapshots, or the turn still running). A hunk that
// only deletes has no Turns.
//
// Seqs count per session (a fork's log starts again at 1), and the
// snapshots of every session of the workspace take part, so a seq alone
// does not name a turn: TurnRefs names the same turns with their session
// (no entry for the 0). Turns stays for clients that read only it.
type Hunk struct {
	Path     string    `json:"path"`
	OldStart int       `json:"old_start"`
	OldLines int       `json:"old_lines"`
	NewStart int       `json:"new_start"`
	NewLines int       `json:"new_lines"`
	Turns    []int64   `json:"turns,omitempty"`
	TurnRefs []TurnRef `json:"turn_refs,omitempty"`
	added    []int     // new-side line numbers of its + lines
	removed  []int     // old-side line numbers of its - lines
	oldPath  string    // the file's path on the old side ("" for a new file)
}

// TurnLines counts the lines of one file's patch that one finished turn
// added and removed (RepoDiff.TurnLines): its + lines that blame over the
// snapshot chain gives to that turn, and its - lines that the turn's end
// snapshot was the first to lack (blame --reverse over the chain). Lines
// no finished turn wrote or removed (the person between turns, a commit
// from before sulky's snapshots, the turn still running) count for none.
type TurnLines struct {
	Path    string `json:"path"`
	Turn    int64  `json:"turn"`              // the seq that ended the turn
	Session string `json:"session,omitempty"` // the turn's session
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// MaxBlameFiles caps how many files of one repo get a blame per diff.
const MaxBlameFiles = 200

// maxBlameParallel bounds how many per-file blames run at once. Each keeps
// its own timeout and process group (gitExec), so a slow or hung blame
// never stalls the others and none waits on a lock; the blames are reads of
// the repository, which git handles concurrently.
const maxBlameParallel = 4

// ParseHunks reads the hunks of a patch in the form Diff writes it (a/ and
// b/ prefixes, unquoted names).
func ParseHunks(patch string) []Hunk {
	var out []Hunk
	var path, oldPath string
	var cur *Hunk
	newLine, oldLine := 0, 0
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			cur, path, oldPath = nil, "", ""
			if i := strings.LastIndex(l, " b/"); i >= 0 {
				path = l[i+3:]
			}
		case cur == nil && strings.HasPrefix(l, "--- "):
			if p := strings.TrimSuffix(strings.TrimPrefix(l, "--- "), "\t"); strings.HasPrefix(p, "a/") {
				oldPath = p[2:] // "/dev/null" (a new file) leaves it empty
			}
		case cur == nil && strings.HasPrefix(l, "+++ "):
			if p := strings.TrimSuffix(strings.TrimPrefix(l, "+++ "), "\t"); strings.HasPrefix(p, "b/") {
				path = p[2:]
			}
		case strings.HasPrefix(l, "@@ "):
			h, ok := parseHunkHeader(l)
			if !ok {
				cur = nil
				continue
			}
			h.Path, h.oldPath = path, oldPath
			out = append(out, h)
			cur = &out[len(out)-1]
			newLine, oldLine = h.NewStart, h.OldStart
		case cur != nil && strings.HasPrefix(l, "+"):
			cur.added = append(cur.added, newLine)
			newLine++
		case cur != nil && strings.HasPrefix(l, "-"):
			cur.removed = append(cur.removed, oldLine)
			oldLine++
		case cur != nil && strings.HasPrefix(l, " "):
			newLine++
			oldLine++
		}
	}
	return out
}

// parseHunkHeader reads "@@ -a[,b] +c[,d] @@ …".
func parseHunkHeader(l string) (Hunk, bool) {
	f := strings.Fields(l)
	if len(f) < 3 || !strings.HasPrefix(f[1], "-") || !strings.HasPrefix(f[2], "+") {
		return Hunk{}, false
	}
	rng := func(s string) (int, int, bool) {
		a, b, found := strings.Cut(s, ",")
		start, err := strconv.Atoi(a)
		if err != nil {
			return 0, 0, false
		}
		n := 1
		if found {
			if n, err = strconv.Atoi(b); err != nil {
				return 0, 0, false
			}
		}
		return start, n, true
	}
	var h Hunk
	var ok1, ok2 bool
	h.OldStart, h.OldLines, ok1 = rng(f[1][1:])
	h.NewStart, h.NewLines, ok2 = rng(f[2][1:])
	return h, ok1 && ok2
}

// Provenance fills in which turn wrote the added lines of each hunk: git
// blame over the workspace's snapshot chain (SnapshotRef), with the working
// tree as the newest version, or the commit to when the diff ends at one.
// turnOf maps a snapshot commit that ended a turn to that turn's seq; any
// other commit counts as 0. Without snapshots it leaves the hunks as they
// are. Runs no repo code (filters off, no textconv).
func Provenance(wsID string, r store.WorkspaceRepo, to string, hunks []Hunk, turnOf map[string]TurnRef) []Hunk {
	hunks, _ = provenance(wsID, r, "", to, "", hunks, turnOf)
	return hunks
}

// provenance is Provenance; with contentsOf (a commit, to empty) the
// newest version is that commit's file instead of the working tree: which
// turns wrote the lines a commit holds, though the commit itself is not
// in the snapshot chain. With from, the commit the diff starts at, it also
// counts each file's lines per turn (TurnLines); a file whose lines blame
// could not read in full gets no counts, so a count is never a guess.
func provenance(wsID string, r store.WorkspaceRepo, from, to, contentsOf string, hunks []Hunk, turnOf map[string]TurnRef) ([]Hunk, []TurnLines) {
	tip := to
	if tip == "" {
		var err error
		if tip, err = gitOut(r.Path, "rev-parse", "--verify", "--quiet", SnapshotRef(wsID)+"^{commit}"); err != nil {
			return hunks, nil
		}
		tip = strings.TrimSpace(tip)
	}
	env, err := filtersOff(r.Path)
	if err != nil {
		return hunks, nil
	}
	byFile := map[string][]int{} // path → indexes of its hunks with added lines
	var files []string
	for i, h := range hunks {
		if len(h.added) == 0 || h.Path == "" {
			continue
		}
		if _, ok := byFile[h.Path]; !ok {
			files = append(files, h.Path)
		}
		byFile[h.Path] = append(byFile[h.Path], i)
	}
	if len(files) > MaxBlameFiles {
		files = files[:MaxBlameFiles]
	}
	type fileTurn struct {
		path string
		ref  TurnRef
	}
	added, deleted := map[fileTurn]int{}, map[fileTurn]int{}
	read := map[string]bool{} // files whose + lines blame read
	// The per-file blames run a few at a time, each in its own goroutine
	// with its own timeout and process group (gitExec) and the same env and
	// args, so a slow or hung blame never stalls the others. A hunk belongs
	// to one file alone, so the goroutine blaming that file is the only one
	// touching its hunks; the per-turn counts are kept per goroutine and
	// merged in file order, so the result is the serial one.
	outs := make([]map[fileTurn]int, len(files))
	sem := make(chan struct{}, maxBlameParallel)
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Add(1)
		go func(i int, f string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			args := []string{"blame", "--porcelain", "--no-textconv"}
			for _, j := range byFile[f] {
				h := hunks[j]
				args = append(args, "-L", strconv.Itoa(h.added[0])+","+strconv.Itoa(h.added[len(h.added)-1]))
			}
			stdin := ""
			switch {
			case contentsOf != "":
				// cat-file blob applies no filter: the bytes as committed.
				blob, _, err := gitExec(r.Path, "", env, "cat-file", "blob", contentsOf+":"+f)
				if err != nil || blob == "" {
					return
				}
				args, stdin = append(args, "--contents", "-"), blob
			case to == "":
				args = append(args, "--contents", filepath.Join(r.Path, f))
			}
			args = append(args, tip, "--", f)
			o, _, err := gitExec(r.Path, stdin, env, args...)
			if err != nil {
				return // a file blame cannot follow (binary, gone): no provenance
			}
			line := blameLines(o)
			local := map[fileTurn]int{}
			for _, j := range byFile[f] {
				var turns []int64
				var refs []TurnRef
				for _, n := range hunks[j].added {
					ref := turnOf[line[n]] // a commit outside the chain, or none: seq 0
					if !slices.Contains(turns, ref.Seq) {
						turns = append(turns, ref.Seq)
					}
					if ref.Seq != 0 {
						local[fileTurn{f, ref}]++
						if !slices.Contains(refs, ref) {
							refs = append(refs, ref)
						}
					}
				}
				slices.Sort(turns)
				slices.SortFunc(refs, func(a, b TurnRef) int {
					return cmp.Or(cmp.Compare(a.Session, b.Session), cmp.Compare(a.Seq, b.Seq))
				})
				hunks[j].Turns, hunks[j].TurnRefs = turns, refs
			}
			outs[i] = local
		}(i, f)
	}
	wg.Wait()
	for i, f := range files {
		if outs[i] == nil {
			continue
		}
		read[f] = true
		for k, n := range outs[i] {
			added[k] += n
		}
	}
	if from == "" {
		return hunks, nil
	}
	removedRead := removals(r.Path, env, from, tip, hunks, turnOf, func(path string, ref TurnRef) {
		deleted[fileTurn{path, ref}]++
	})
	// A file counts only when every line of it blame had to read was read.
	unread := map[string]bool{}
	for _, h := range hunks {
		if (len(h.added) > 0 && !read[h.Path]) || (len(h.removed) > 0 && !removedRead[h.Path]) {
			unread[h.Path] = true
		}
	}
	var out []TurnLines
	for k, n := range added {
		if !unread[k.path] {
			out = append(out, TurnLines{Path: k.path, Turn: k.ref.Seq, Session: k.ref.Session, Added: n, Deleted: deleted[k]})
		}
	}
	for k, n := range deleted {
		if _, both := added[k]; !both && !unread[k.path] {
			out = append(out, TurnLines{Path: k.path, Turn: k.ref.Seq, Session: k.ref.Session, Deleted: n})
		}
	}
	slices.SortFunc(out, func(a, b TurnLines) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Session, b.Session), cmp.Compare(a.Turn, b.Turn))
	})
	return hunks, out
}

// removals says which finished turn removed each - line of the hunks: git
// blame --reverse from..tip names the last snapshot that still had the
// line, and the snapshot after it on the chain is the one that removed
// it; count gets each line a finished turn removed (by the file's new
// path). It returns the files whose - lines it read: none when from is not
// on the snapshot chain, so who removed a line cannot be known.
func removals(dir string, env []string, from, tip string, hunks []Hunk, turnOf map[string]TurnRef, count func(path string, ref TurnRef)) map[string]bool {
	byFile := map[string][]int{} // old path → indexes of its hunks with removed lines
	var files []string
	for i, h := range hunks {
		if len(h.removed) == 0 || h.oldPath == "" || h.Path == "" {
			continue
		}
		if _, ok := byFile[h.oldPath]; !ok {
			files = append(files, h.oldPath)
		}
		byFile[h.oldPath] = append(byFile[h.oldPath], i)
	}
	if len(files) == 0 {
		return nil
	}
	o, _, err := gitExec(dir, "", env, "rev-list", "--first-parent", "--parents", "--reverse", from+".."+tip)
	if err != nil {
		return nil
	}
	next := map[string]string{} // a commit on the chain → the one after it
	ends := false               // some commit after from ended a turn
	for _, l := range strings.Split(o, "\n") {
		if f := strings.Fields(l); len(f) >= 2 {
			next[f[1]] = f[0]
			ends = ends || turnOf[f[0]].Seq != 0
		}
	}
	if _, ok := next[from]; !ok {
		return nil
	}
	out := map[string]bool{}
	if !ends { // no turn removed anything: nothing to blame
		for _, idx := range byFile {
			for _, i := range idx {
				out[hunks[i].Path] = true
			}
		}
		return out
	}
	if len(files) > MaxBlameFiles {
		files = files[:MaxBlameFiles]
	}
	// The per-file blames run a few at a time, each with its own timeout and
	// process group (gitExec) and the same env and args. The count callback
	// and out are shared, so each goroutine keeps the lines it counted and
	// the caller applies them in file order: the result is the serial one.
	type removedLine struct {
		path string
		ref  TurnRef
	}
	outs := make([][]removedLine, len(files))
	sem := make(chan struct{}, maxBlameParallel)
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Add(1)
		go func(i int, f string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			args := []string{"blame", "--porcelain", "--no-textconv", "--reverse"}
			for _, j := range byFile[f] {
				h := hunks[j]
				args = append(args, "-L", strconv.Itoa(h.removed[0])+","+strconv.Itoa(h.removed[len(h.removed)-1]))
			}
			o, _, err := gitExec(dir, "", env, append(args, from+".."+tip, "--", f)...)
			if err != nil {
				return // binary, or a path blame cannot follow: unknown
			}
			line := blameLines(o)
			counted := []removedLine{} // non-nil even when nothing was counted: the blame read
			for _, j := range byFile[f] {
				for _, n := range hunks[j].removed {
					// The line's last snapshot, and the one that dropped it.
					if ref := turnOf[next[line[n]]]; ref.Seq != 0 {
						counted = append(counted, removedLine{hunks[j].Path, ref})
					}
				}
			}
			outs[i] = counted
		}(i, f)
	}
	wg.Wait()
	for i, f := range files {
		if outs[i] == nil {
			continue
		}
		for _, c := range outs[i] {
			count(c.path, c.ref)
		}
		for _, j := range byFile[f] {
			out[hunks[j].Path] = true
		}
	}
	return out
}

// blameLines maps final line numbers to commits from `git blame
// --porcelain`: each group starts "<sha> <orig> <final> [<count>]".
func blameLines(porcelain string) map[int]string {
	out := map[int]string{}
	for _, l := range strings.Split(porcelain, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || len(f[0]) < 40 || strings.HasPrefix(l, "\t") {
			continue
		}
		if _, err := strconv.ParseUint(f[0][:8], 16, 64); err != nil {
			continue
		}
		final, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		out[final] = f[0]
	}
	return out
}
