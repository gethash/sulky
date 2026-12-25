package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/gethash/sulky/internal/store"
)

// CheckedOut maps each branch checked out in a worktree of the repo at
// path (its main checkout included) to that worktree's path. It reads
// git's records only (git worktree list), through gitRead: no repo code.
func CheckedOut(path string) map[string]string {
	out := map[string]string{}
	o, _, err := gitRead(path, "worktree", "list", "--porcelain")
	if err != nil {
		return out
	}
	wt := ""
	for _, l := range strings.Split(o, "\n") {
		switch {
		case strings.HasPrefix(l, "worktree "):
			wt = strings.TrimPrefix(l, "worktree ")
		case strings.HasPrefix(l, "branch refs/heads/"):
			if wt != "" {
				out[strings.TrimPrefix(l, "branch refs/heads/")] = wt
			}
		}
	}
	return out
}

// CurrentBranch is the branch checked out at path ("" when detached or
// not a git repo). It reads HEAD as a file where it can, so status calls
// cost no git process.
func CurrentBranch(path string) string {
	if b, err := os.ReadFile(filepath.Join(path, ".git", "HEAD")); err == nil {
		if ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/"); ok {
			return ref
		}
		return ""
	}
	o, _, err := gitRead(path, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(o)
}

// OriginHead is the branch refs/remotes/origin/HEAD points to ("main"),
// "" when the clone has none (git clone sets it; `git remote set-head
// origin --auto` does later). Unlike DefaultBranch it never falls back to
// what happens to be checked out.
func OriginHead(path string) string {
	o, _, err := gitRead(path, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(o), "origin/")
}

// LastCommitAt is when HEAD was committed (unix ms), 0 without a commit.
func LastCommitAt(path string) int64 {
	o, _, err := gitRead(path, "log", "-1", "--format=%ct", "HEAD", "--")
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(o), 10, 64)
	return n * 1000
}

// Branch is one branch of a repo for project.branches.
type Branch struct {
	// Name is the branch's name without the remote ("feature/x").
	Name string `json:"name"`
	// Remote is the remote of a remote-tracking branch that has no local
	// branch of that name ("origin"); "" for a local branch. Creating a
	// workspace on it makes the local branch, tracking it.
	Remote  string `json:"remote,omitempty"`
	Commit  string `json:"commit"`            // short sha of its tip
	Subject string `json:"subject,omitempty"` // of its tip
	// CommittedAt is when its tip was committed (unix ms): its age.
	CommittedAt int64 `json:"committed_at"`
	// Default: the repo's default branch.
	Default bool `json:"default,omitempty"`
	// CheckedOut is where the branch is checked out (git allows one
	// worktree per branch); nil: nowhere.
	CheckedOut *store.BranchHolder `json:"checked_out,omitempty"`
}

// Branches lists the local branches of the repo at path and the
// remote-tracking ones without a local branch of that name, the newest
// tip first, at most limit (0: all). It reads refs and commits only,
// through gitRead.
func Branches(path, defaultBranch string, limit int) ([]Branch, error) {
	o, e, err := gitRead(path, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%00%(objectname:short)%00%(committerdate:unix)%00%(subject)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, fmt.Errorf("git for-each-ref: %v: %s", err, strings.TrimSpace(e))
	}
	type ref struct {
		Branch
		local bool
	}
	var all []ref
	local := map[string]bool{}
	for _, l := range lines(o) {
		f := strings.SplitN(l, "\x00", 4)
		if len(f) != 4 {
			continue
		}
		ct, _ := strconv.ParseInt(f[2], 10, 64)
		b := Branch{Commit: f[1], CommittedAt: ct * 1000, Subject: f[3]}
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			b.Name = name
			local[name] = true
			all = append(all, ref{b, true})
			continue
		}
		rest := strings.TrimPrefix(f[0], "refs/remotes/")
		remote, name, ok := strings.Cut(rest, "/")
		if !ok || name == "HEAD" {
			continue
		}
		b.Name, b.Remote = name, remote
		all = append(all, ref{b, false})
	}
	var out []Branch
	for _, r := range all {
		if !r.local && local[r.Name] {
			continue
		}
		r.Default = r.local && r.Name == defaultBranch
		out = append(out, r.Branch)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

// maxSlugWords and maxSlugLen bound a name derived from a prompt.
const (
	maxSlugWords = 4
	maxSlugLen   = 30
)

// Slug turns the first words of a prompt into a workspace name: lower
// case ASCII letters and digits, words joined by hyphens, at most four
// words and 30 characters ("" when nothing usable is left). German
// umlauts and ß are spelled out; other letters outside ASCII are dropped.
func Slug(prompt string) string {
	repl := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "ae", "Ö", "oe", "Ü", "ue", "ß", "ss")
	text := repl.Replace(prompt)
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for _, c := range text {
		switch {
		case c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c)):
			cur.WriteRune(unicode.ToLower(c))
		case c == '\'' || c > unicode.MaxASCII && unicode.IsLetter(c):
			// "don't" stays one word; other scripts' letters are dropped
		default:
			flush()
		}
		if len(words) == maxSlugWords {
			break
		}
	}
	flush()
	out := ""
	for i, w := range words {
		if i == maxSlugWords {
			break
		}
		next := w
		if out != "" {
			next = out + "-" + w
		}
		if len(next) > maxSlugLen {
			if out == "" {
				out = w[:maxSlugLen]
			}
			break
		}
		out = next
	}
	return out
}

// FreeName is base, or base-2, base-3, … : the first name no active
// workspace of the project has, no folder under its worktrees takes and
// no git repo of it has a branch sulky/<name> for (a derived name must
// not continue an archived workspace's work by chance).
func (m *Manager) FreeName(projectID, base string) (string, error) {
	repos, err := m.Store.Repos(projectID)
	if err != nil {
		return "", err
	}
	if base == "" || base == MainName {
		base = "workspace"
	}
	for i := 1; i <= 100; i++ {
		n := base
		if i > 1 {
			n = fmt.Sprintf("%s-%d", base, i)
		}
		if m.nameFree(projectID, repos, n) {
			return n, nil
		}
	}
	return "", fmt.Errorf("no free workspace name for %q in project %s", base, projectID)
}

// nameFree reports whether n is free as FreeName means it.
func (m *Manager) nameFree(projectID string, repos []store.Repo, n string) bool {
	if _, err := m.Store.WorkspaceByName(projectID, n); err == nil {
		return false
	}
	if _, err := os.Stat(m.Layout.WorkspaceDir(projectID, n)); err == nil {
		return false
	}
	return !branchExists(repos, n)
}

// branchExists reports whether a git repo of repos has the branch
// sulky/<n>.
func branchExists(repos []store.Repo, n string) bool {
	for _, r := range repos {
		if r.IsGit && git(r.Path, "rev-parse", "--verify", "--quiet", "refs/heads/sulky/"+n) == nil {
			return true
		}
	}
	return false
}
