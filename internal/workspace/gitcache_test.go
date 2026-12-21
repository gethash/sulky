package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// resolveRefs turns names into object ids in one git process; a name that
// does not resolve comes back empty, an unborn HEAD too, and a folder that
// is no git repo fails.
func TestResolveRefs(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)
	run(t, repo, "commit", "-q", "--allow-empty", "-m", "two")
	head := strings.TrimSpace(run(t, repo, "rev-parse", "HEAD"))
	run(t, repo, "branch", "feature/x")

	got, err := resolveRefs(repo, []string{"HEAD", "feature/x", "refs/heads/nope", "no-such-thing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("resolveRefs = %d ids, want 4", len(got))
	}
	if got[0] != head {
		t.Errorf("HEAD = %q, want %q", got[0], head)
	}
	if want := strings.TrimSpace(run(t, repo, "rev-parse", "feature/x")); got[1] != want {
		t.Errorf("feature/x = %q, want %q", got[1], want)
	}
	if got[2] != "" || got[3] != "" {
		t.Errorf("missing refs resolved: %q %q", got[2], got[3])
	}

	// An unborn HEAD does not resolve.
	fresh := filepath.Join(t.TempDir(), "fresh")
	os.MkdirAll(fresh, 0o755)
	run(t, fresh, "init", "-q", "-b", "trunk")
	got, err = resolveRefs(fresh, []string{"HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "" {
		t.Errorf("unborn HEAD = %q, want empty", got[0])
	}

	// A folder that is no git repo fails.
	if _, err := resolveRefs(t.TempDir(), []string{"HEAD"}); err == nil {
		t.Fatal("resolveRefs outside a repo did not fail")
	}
}

// cachedFacts and storeFacts keep what Diff takes from commits alone, by
// repo and the key the refs resolved to; facts with neither a merge base nor
// a position are not kept, and a changed key misses.
func TestCachedFacts(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "r")
	t.Cleanup(func() {
		refs.Lock()
		delete(refs.m, dir)
		refs.Unlock()
	})
	if f := cachedFacts(dir, "k"); f.key != "k" || f.mbOK || f.posOK {
		t.Fatalf("nothing stored: %+v", f)
	}
	// neither ok: not stored
	storeFacts(dir, refFacts{key: "k"})
	if f := cachedFacts(dir, "k"); f.mbOK || f.posOK || f.mergeBase != "" {
		t.Fatalf("empty facts stored: %+v", f)
	}
	// stored and returned for the same key
	want := refFacts{key: "k", mergeBase: "abc", mbOK: true, pos: [3]int{1, 2, 3}, posOK: true}
	storeFacts(dir, want)
	if got := cachedFacts(dir, "k"); got != want {
		t.Fatalf("cached = %+v, want %+v", got, want)
	}
	// a different key misses
	if f := cachedFacts(dir, "other"); f.key != "other" || f.mbOK || f.posOK {
		t.Fatalf("other key: %+v", f)
	}
}

// filterCache.get keeps the filter listing while the repo's config files are
// unchanged and the entry is young, and hands out a slice of its own. A
// config change, an error or a folder that is no repo all skip the cache.
func TestFilterCacheGet(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(repo, 0o755)
	gitInit(t, repo)

	var c filterCache
	calls := 0
	list := func(string) ([]string, error) {
		calls++
		return []string{"GIT_OPTIONAL_LOCKS=0", "MARK"}, nil
	}
	env, err := c.get(repo, list)
	if err != nil || !slices.Equal(env, []string{"GIT_OPTIONAL_LOCKS=0", "MARK"}) {
		t.Fatalf("first get: %q %v", env, err)
	}
	if calls != 1 {
		t.Fatalf("first get ran the list %d times", calls)
	}
	// a hit: the list does not run, the same value comes back
	again, err := c.get(repo, list)
	if err != nil || !slices.Equal(again, env) {
		t.Fatalf("second get: %q %v", again, err)
	}
	if calls != 1 {
		t.Fatalf("a cache hit ran the list again (%d calls)", calls)
	}
	// the slice is the caller's own: changing it does not touch the cache
	again[0] = "MUTATED"
	third, _ := c.get(repo, list)
	if third[0] != "GIT_OPTIONAL_LOCKS=0" {
		t.Fatalf("the cache handed out a changed slice: %q", third)
	}
	// a config change starts a new listing
	run(t, repo, "config", "filter.x.clean", "true")
	if _, err := c.get(repo, list); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("a config change did not invalidate the entry (%d calls)", calls)
	}

	// a folder that is no repo is never cached
	var nc filterCache
	n := 0
	nlist := func(string) ([]string, error) { n++; return []string{"X"}, nil }
	plain := t.TempDir()
	if _, err := nc.get(plain, nlist); err != nil {
		t.Fatal(err)
	}
	if _, err := nc.get(plain, nlist); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("a non-repo was cached (%d calls)", n)
	}

	// an error is not cached
	var ec filterCache
	e := 0
	elist := func(string) ([]string, error) { e++; return nil, errors.New("boom") }
	if _, err := ec.get(repo, elist); err == nil {
		t.Fatal("an error did not come back")
	}
	if _, err := ec.get(repo, elist); err == nil {
		t.Fatal("the error did not come back again")
	}
	if e != 2 {
		t.Fatalf("an error was cached (%d calls)", e)
	}
}
