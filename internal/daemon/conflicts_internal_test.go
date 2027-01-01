package daemon

import (
	"sync"
	"testing"

	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// A purged workspace's pull request entries go; another workspace's stay,
// also one whose id starts with the purged id.
func TestForgetGitCacheDropsPullRequestEntries(t *testing.T) {
	d := &Daemon{}
	gone, kept := store.Workspace{ID: "w1"}, store.Workspace{ID: "w10"}
	for _, m := range []*sync.Map{&d.mergedCache, &d.prSeen} {
		m.Store("w1/web#3", "x")
		m.Store("w10/web#3", "x")
	}
	d.forgetGitCache(gone)
	for name, m := range map[string]*sync.Map{"mergedCache": &d.mergedCache, "prSeen": &d.prSeen} {
		if _, ok := m.Load("w1/web#3"); ok {
			t.Errorf("%s: purged workspace's entry kept", name)
		}
		if _, ok := m.Load(kept.ID + "/web#3"); !ok {
			t.Errorf("%s: another workspace's entry dropped", name)
		}
	}
}

// Purging an archived workspace leaves the conflicts map that status and
// workspace.conflicts encode after conflictMu is released untouched: an
// in-place delete would race their iteration (fatal in the Go runtime) and
// drop the conflicts of an active workspace that reuses the purged one's
// name. Under -race the reader goroutine reports any such write.
func TestPurgeLeavesConflictSnapshot(t *testing.T) {
	active := store.Workspace{ID: "w-active", ProjectID: "web", Name: "login"}
	archived := store.Workspace{ID: "w-archived", ProjectID: "web", Name: "login"} // same ref
	cs := []workspace.Conflict{{With: "web/other"}}
	d := &Daemon{
		conflicts:    map[string][]workspace.Conflict{active.Ref(): cs, "web/other": cs},
		conflictAt:   1,
		gitFacts:     map[string]map[string]store.WorkspaceRepo{archived.ID: {}, active.ID: {}},
		gitRevisions: map[string]int64{archived.ID: 1, active.ID: 1},
		gitDiffs:     map[string][]workspace.RepoDiff{archived.ID: nil, active.ID: nil},
	}
	_, snap := d.conflictSnapshot()

	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(1)
	go func() { // what the API server does while encoding a status result
		defer wg.Done()
		<-start
		for range 1000 {
			n := 0
			for range snap {
				n++
			}
			_ = n
		}
	}()
	close(start)
	for range 100 {
		d.forgetGitCache(archived)
	}
	wg.Wait()

	if len(snap) != 2 || len(snap[active.Ref()]) != 1 {
		t.Fatalf("snapshot changed by the purge: %v", snap)
	}
	if _, cur := d.conflictSnapshot(); len(cur[active.Ref()]) != 1 {
		t.Fatalf("active workspace's conflicts dropped by the purge: %v", cur)
	}
	if _, ok := d.gitFacts[archived.ID]; ok {
		t.Error("purged workspace's git facts kept")
	}
	if _, ok := d.gitRevisions[archived.ID]; ok {
		t.Error("purged workspace's git revision kept")
	}
	if _, ok := d.gitDiffs[archived.ID]; ok {
		t.Error("purged workspace's diff kept")
	}
	if _, ok := d.gitFacts[active.ID]; !ok {
		t.Error("active workspace's git facts dropped")
	}
}
