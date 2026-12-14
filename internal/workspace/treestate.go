package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/gethash/sulky/internal/store"
)

// TreeState is a cheap picture of one repo's working tree, taken around a
// command an agent runs through its shell to tell which files it changed:
// HEAD and the files git status reports changed or untracked, each with
// its size, modification and change time, small ones with a hash. A file git
// reports clean is left out; its content is HEAD's. Taken as the "after"
// of an earlier state (ReadTreeState with prev), it also holds the files
// the earlier one listed and those HEAD's move changed, so ChangedFiles
// compares like with like.
type TreeState struct {
	Head  string
	Files map[string]TreeFile // by path relative to the repo, "/"-separated
}

// TreeFile is one file of a TreeState.
type TreeFile struct {
	// Status is git's record for it without the path ("" when git
	// reports it clean: listed only to compare with another state).
	Status string
	Gone   bool  // not there (deleted, or never there)
	Size   int64 // bytes
	MTime  int64 // modification time, unix ns
	// CTime is when the inode last changed (unix ns): a write, a rename or
	// a chmod, also one that keeps the modification time (mv, tar, cp -p).
	CTime int64
	Hash  string
}

// Limits of a TreeState: a tree with more changed or untracked files is
// not pictured (ErrTreeTooLarge); files up to treeHashBytes get a hash
// while treeHashBudget bytes last.
const (
	maxTreeFiles   = 20000
	treeHashBytes  = 1 << 20
	treeHashBudget = 8 << 20
)

// ErrTreeTooLarge: more changed or untracked files than a TreeState holds.
var ErrTreeTooLarge = errors.New("too many changed files to picture")

// ReadTreeState pictures r's working tree, a background read like every
// status of sulky's (no filters, no index lock, no descent into
// submodules). With prev it is the "after" of that state: it also stats
// the files prev listed and, when HEAD moved, the files the move changed,
// and hashes a file prev hashed whose size stayed but whose times did not.
func ReadTreeState(r store.WorkspaceRepo, prev *TreeState) (TreeState, error) {
	env, err := filtersOff(r.Path)
	if err != nil {
		return TreeState{}, err
	}
	out := TreeState{Files: map[string]TreeFile{}}
	if head, _, err := gitExec(r.Path, "", env, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
		out.Head = strings.TrimSpace(head) // none in a repo without commits
	}
	st, errOut, err := gitExec(r.Path, "", env, "status", "--porcelain=v2", "-z", "--untracked-files=all", "--ignore-submodules=dirty")
	if err != nil {
		return TreeState{}, fmt.Errorf("git status: %v: %s", err, strings.TrimSpace(errOut))
	}
	recs := parseStatusV2(st)
	if len(recs) > maxTreeFiles {
		return TreeState{}, ErrTreeTooLarge
	}
	for _, e := range recs {
		for _, p := range []string{e.path, e.old} {
			if p != "" {
				if _, ok := out.Files[p]; !ok || p == e.path {
					out.Files[p] = TreeFile{Status: e.status}
				}
			}
		}
	}
	if prev != nil {
		for p := range prev.Files {
			if _, ok := out.Files[p]; !ok {
				out.Files[p] = TreeFile{}
			}
		}
		if prev.Head != "" && out.Head != "" && prev.Head != out.Head {
			moved, errOut, err := gitExec(r.Path, "", env, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-ext-diff", "--no-textconv", prev.Head, out.Head)
			if err != nil {
				return TreeState{}, fmt.Errorf("git diff-tree: %v: %s", err, strings.TrimSpace(errOut))
			}
			for _, p := range strings.Split(moved, "\x00") {
				if _, ok := out.Files[p]; !ok && p != "" {
					out.Files[p] = TreeFile{}
				}
			}
			if len(out.Files) > maxTreeFiles {
				return TreeState{}, ErrTreeTooLarge
			}
		}
	}
	budget := int64(treeHashBudget)
	for p, f := range out.Files {
		abs := filepath.Join(r.Path, filepath.FromSlash(p))
		var st unix.Stat_t
		if err := unix.Lstat(abs, &st); err != nil {
			f.Gone = true
			out.Files[p] = f
			continue
		}
		f.Size, f.MTime, f.CTime = st.Size, st.Mtim.Nano(), st.Ctim.Nano()
		hash := false
		if st.Mode&unix.S_IFMT == unix.S_IFREG && f.Size <= treeHashBytes && f.Size <= budget {
			if prev == nil {
				hash = f.Status != "" // the before: every changed file it can afford
			} else if b, ok := prev.Files[p]; ok && b.Hash != "" && b.Size == f.Size && (b.MTime != f.MTime || b.CTime != f.CTime) {
				hash = true // the after: only to tell a rewrite of the same bytes
			}
		}
		if hash {
			if h, err := hashPlain(abs); err == nil {
				f.Hash = h
				budget -= f.Size
			}
		}
		out.Files[p] = f
	}
	return out, nil
}

// hashPlain is the sha256 of a regular file, in hex.
func hashPlain(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, treeHashBytes+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// WrittenSince reports whether a file s lists as changed changed at or
// after t (unix ns, its CTime): s was taken after something had already
// written.
func (s TreeState) WrittenSince(t int64) bool {
	for _, f := range s.Files {
		if !f.Gone && f.Status != "" && f.CTime >= t {
			return true
		}
	}
	return false
}

// ChangedFiles returns the files whose content differs between before and
// after (after read with before as its prev), sorted. A file there after
// counts only when its inode changed within [from, to] (unix ns, CTime):
// one older was not written in between (git add, a commit, a soft reset
// change only its status), one newer was written after the command ended.
// One that is there in both with the same size and times, or the same size
// and hash, did not change; one gone after counts when it was there before
// (listed, or clean: then it was HEAD's).
func ChangedFiles(before, after TreeState, from, to int64) []string {
	var out []string
	for p, a := range after.Files {
		b, listed := before.Files[p]
		switch {
		case a.Gone && listed && b.Gone:
			continue // gone both times
		case a.Gone:
		case a.CTime < from || a.CTime > to:
			continue
		case listed && !b.Gone && b.Size == a.Size && (b.MTime == a.MTime && b.CTime == a.CTime || b.Hash != "" && b.Hash == a.Hash):
			continue
		}
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// statusV2 is one record of `git status --porcelain=v2 -z`: the path, the
// source of a rename or copy, and the record's fields before the path.
type statusV2 struct {
	status, path, old string
}

// parseStatusV2 reads `git status --porcelain=v2 -z`: "1 XY sub mH mI mW
// hH hI path", "2 XY sub mH mI mW hH hI Xscore path\0origPath", "u XY sub
// m1 m2 m3 mW h1 h2 h3 path", "? path" (and "! path", "# header"). A
// submodule's record (sub not "N...") is left out: its path is a folder.
func parseStatusV2(s string) []statusV2 {
	var out []statusV2
	tok := strings.Split(s, "\x00")
	for i := 0; i < len(tok); i++ {
		t := tok[i]
		if len(t) < 3 {
			continue
		}
		fields := 0
		switch t[0] {
		case '1':
			fields = 8
		case '2':
			fields = 9
		case 'u':
			fields = 10
		case '?':
			out = append(out, statusV2{status: "?", path: t[2:]})
			continue
		default:
			continue // "!", "#"
		}
		parts := strings.SplitN(t, " ", fields+1)
		if len(parts) != fields+1 {
			continue
		}
		e := statusV2{status: strings.Join(parts[:fields], " "), path: parts[fields]}
		if t[0] == '2' && i+1 < len(tok) {
			i++
			e.old = tok[i]
		}
		if !strings.HasPrefix(parts[2], "N") {
			continue // a submodule
		}
		out = append(out, e)
	}
	return out
}
