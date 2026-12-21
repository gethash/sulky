package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The app asks for a workspace's diff after every batch of events, and
// each git process costs milliseconds. What does not change between two
// such calls is kept here: the filter drivers a repo configures, and what
// follows from its commits alone (merge base, ahead and behind).

// filterTTL bounds how long a filter listing is used. Within it, a change
// to the repo's own or the person's global config file starts a new
// listing at once; a change only to an included or the system config
// waits for the TTL.
var filterTTL = 5 * time.Second

var filters filterCache

type filterCache struct {
	mu sync.Mutex
	m  map[string]filterEntry // by repo path
}

type filterEntry struct {
	sig string // configSig when listed
	at  time.Time
	env []string
}

// get returns list(dir), from the cache while dir's config files are
// unchanged and the entry is younger than filterTTL. The slice is the
// caller's own: callers append to it.
func (c *filterCache) get(dir string, list func(string) ([]string, error)) ([]string, error) {
	sig, ok := configSig(dir)
	if ok {
		c.mu.Lock()
		e, hit := c.m[dir]
		c.mu.Unlock()
		if hit && e.sig == sig && time.Since(e.at) < filterTTL {
			return slices.Clone(e.env), nil
		}
	}
	at := time.Now()
	env, err := list(dir)
	if err != nil || !ok {
		return env, err
	}
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]filterEntry{}
	}
	c.m[dir] = filterEntry{sig: sig, at: at, env: env}
	c.mu.Unlock()
	return slices.Clone(env), nil
}

// configSig describes the config files git reads for the repo at dir, as
// far as they can be found without running git: the repo's (shared and
// per worktree) and the person's global ones. ok is false when dir's git
// directory cannot be found that way; then nothing is cached.
func configSig(dir string) (sig string, ok bool) {
	gitDir, common, ok := gitDirs(dir)
	if !ok {
		return "", false
	}
	files := []string{filepath.Join(common, "config"), filepath.Join(gitDir, "config.worktree")}
	if g := os.Getenv("GIT_CONFIG_GLOBAL"); g != "" {
		files = append(files, g)
	} else {
		home := os.Getenv("HOME")
		xdg := os.Getenv("XDG_CONFIG_HOME")
		if xdg == "" && home != "" {
			xdg = filepath.Join(home, ".config")
		}
		if home != "" {
			files = append(files, filepath.Join(home, ".gitconfig"))
		}
		if xdg != "" {
			files = append(files, filepath.Join(xdg, "git", "config"))
		}
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f)
		fi, err := os.Stat(f)
		switch {
		case err != nil:
		case !fi.Mode().IsRegular():
			b.WriteString(" special") // /dev/null's time changes with every write to it
		default:
			var ino uint64
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				ino = uint64(st.Ino)
			}
			fmt.Fprintf(&b, " %d %d %d", fi.Size(), fi.ModTime().UnixNano(), ino)
		}
		b.WriteByte(0)
	}
	return b.String(), true
}

// gitDirs finds the git directory of the checkout at dir and the common
// directory it shares with the other worktrees, the way git does for a
// .git directory or a .git file ("gitdir: …", a linked worktree).
func gitDirs(dir string) (gitDir, common string, ok bool) {
	dotgit := filepath.Join(dir, ".git")
	fi, err := os.Stat(dotgit)
	switch {
	case err != nil:
		return "", "", false
	case fi.IsDir():
		gitDir = dotgit
	default:
		b, err := os.ReadFile(dotgit)
		p, found := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
		if err != nil || !found || p == "" {
			return "", "", false
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		gitDir = p
	}
	common = gitDir
	if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		c := strings.TrimSpace(string(b))
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitDir, c)
		}
		common = c
	}
	return gitDir, common, true
}

// resolveRefs resolves names to object ids in one git process ("" for a
// name that does not resolve). It fails in a folder that is no git repo.
func resolveRefs(dir string, names []string) ([]string, error) {
	// Only the object name is asked for, so git does not look the objects
	// up (no lazy fetch in a partial clone).
	out, errOut, err := gitRun(dir, strings.Join(names, "\n")+"\n", "cat-file", "--batch-check=%(objectname)")
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(errOut))
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	shas := make([]string, len(names))
	if len(lines) != len(names) {
		return shas, nil // unexpected: nothing resolved, nothing cached
	}
	for i, l := range lines {
		if !strings.Contains(l, " ") { // "<name> missing", "<name> ambiguous"
			shas[i] = l
		}
	}
	return shas, nil
}

// refFacts are what Diff takes from commits alone, with the commits they
// were computed from (key). A ref that moves gives another key.
type refFacts struct {
	key       string
	mergeBase string
	mbOK      bool
	pos       [3]int // ahead, behind, behind origin
	posOK     bool
}

var refs struct {
	sync.Mutex
	m map[string]refFacts // by repo path
}

func cachedFacts(dir, key string) refFacts {
	refs.Lock()
	defer refs.Unlock()
	if f, ok := refs.m[dir]; ok && f.key == key {
		return f
	}
	return refFacts{key: key}
}

func storeFacts(dir string, f refFacts) {
	if !f.mbOK && !f.posOK {
		return
	}
	refs.Lock()
	defer refs.Unlock()
	if refs.m == nil {
		refs.m = map[string]refFacts{}
	}
	refs.m[dir] = f
}

// factsKey joins names and the ids they resolved to ("" for one that did
// not resolve: a missing origin/<base> is a state like any other).
func factsKey(names, shas []string) string {
	var b strings.Builder
	for i, n := range names {
		b.WriteString(n + "=" + shas[i] + "\x00")
	}
	return b.String()
}

// logFacts are what Log takes from a repo's refs alone — whether it is
// shallow, the position against the base, the upstream and the ref chips —
// with the ids, the branch and the refs listing they were computed from
// (key). A ref that moves, a new one or a branch that changes gives
// another key. Like refFacts, an entry
// is only stored once it was computed (ok); the chips and the upstream
// counts are read-only once stored, so pages of one log share them.
type logFacts struct {
	key       string
	ok        bool
	shallow   bool
	mergeBase string
	// aheadBase, behindBase: the commits the branch has that base does not
	// and those base has that the branch does not.
	aheadBase      int
	behindBase     int
	upstream       string
	aheadUpstream  *int
	behindUpstream *int
	// chips maps a commit id to the refs pointing at it.
	chips map[string][]RefChip
}

var logFactsCache struct {
	sync.Mutex
	m map[string]logFacts // by repo path
}

func cachedLogFacts(dir, key string) logFacts {
	logFactsCache.Lock()
	defer logFactsCache.Unlock()
	if f, ok := logFactsCache.m[dir]; ok && f.key == key {
		return f
	}
	return logFacts{key: key}
}

func storeLogFacts(dir string, f logFacts) {
	if !f.ok {
		return
	}
	logFactsCache.Lock()
	defer logFactsCache.Unlock()
	if logFactsCache.m == nil {
		logFactsCache.m = map[string]logFacts{}
	}
	logFactsCache.m[dir] = f
}

// countPair reads `rev-list --left-right --count`: "<left>\t<right>".
func countPair(s string) (left, right int, ok bool) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return 0, 0, false
	}
	l, err1 := strconv.Atoi(f[0])
	r, err2 := strconv.Atoi(f[1])
	return l, r, err1 == nil && err2 == nil
}

// ancestry keeps the answers of IsAncestor by repository and commit pair.
// A yes or a no about two commits never changes; "an object is missing"
// does (a fetch brings it), so it is kept for missingTTL and dropped when
// Fetch ran in the repository.
var ancestry struct {
	sync.Mutex
	m map[string]ancestryAnswer
}

type ancestryAnswer struct {
	yes     bool
	missing bool
	at      time.Time
}

const (
	missingTTL  = time.Minute
	maxAncestry = 4096 // entries; the cache starts over past it
)

// commonDirOf is the key of a repository for caches: the git directory
// its worktrees share.
func commonDirOf(dir string) string {
	if _, common, ok := gitDirs(dir); ok {
		return common
	}
	return dir
}

// forgetMissing drops the answers "object missing" of a repository.
func forgetMissing(dir string) {
	prefix := commonDirOf(dir) + "\x00"
	ancestry.Lock()
	defer ancestry.Unlock()
	for k, v := range ancestry.m {
		if v.missing && strings.HasPrefix(k, prefix) {
			delete(ancestry.m, k)
		}
	}
}

// IsAncestor reports whether commit anc is reachable from desc (a commit
// is its own ancestor). It is a background read like Diff: no filter
// driver runs, no index lock is taken, and no object is fetched lazily in
// a partial clone. A commit the repository does not have counts as no, as
// does anything that is not a commit id (the ids come from a forge, and
// never reach git as an option). Answers are cached by commit pair.
func IsAncestor(dir, anc, desc string) bool {
	if !IsCommitID(anc) || !IsCommitID(desc) {
		return false
	}
	if anc == desc {
		return true
	}
	key := commonDirOf(dir) + "\x00" + anc + "\x00" + desc
	ancestry.Lock()
	a, ok := ancestry.m[key]
	ancestry.Unlock()
	if ok && (!a.missing || time.Since(a.at) < missingTTL) {
		return a.yes
	}
	env, err := filtersOff(dir)
	if err != nil {
		return false
	}
	_, _, err = gitExec(dir, "", append(env, "GIT_NO_LAZY_FETCH=1"), "merge-base", "--is-ancestor", anc, desc)
	switch {
	case err == nil:
		a = ancestryAnswer{yes: true}
	case exitCode(err) == 1:
		a = ancestryAnswer{}
	default: // a commit is missing, or git failed
		a = ancestryAnswer{missing: true, at: time.Now()}
	}
	ancestry.Lock()
	if ancestry.m == nil || len(ancestry.m) >= maxAncestry {
		ancestry.m = map[string]ancestryAnswer{}
	}
	ancestry.m[key] = a
	ancestry.Unlock()
	return a.yes
}
