package daemon

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// TestActivityCacheDoesNotSerialiseRepos: while the git log of one repo
// hangs, a request for another repo is answered; the cache's mutex is not
// held across the log.
func TestActivityCacheDoesNotSerialiseRepos(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	c := &activityLogCache{read: func(r store.WorkspaceRepo) ([]workspace.CommitInfo, error) {
		if r.Path == "/slow" {
			close(started)
			<-release
		}
		return []workspace.CommitInfo{{Repo: r.RepoID, SHA: "a"}}, nil
	}}
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		c.log(store.WorkspaceRepo{RepoID: "slow", Path: "/slow"}, "b", "t")
	}()
	<-started
	fast := make(chan []workspace.CommitInfo)
	go func() { fast <- c.log(store.WorkspaceRepo{RepoID: "fast", Path: "/fast"}, "b", "t") }()
	select {
	case log := <-fast:
		if len(log) != 1 || log[0].Repo != "fast" {
			t.Fatalf("fast log: %+v", log)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a slow repo's git log held up another repo's request")
	}
	close(release)
	<-slowDone
}

// TestActivityCacheKeepsNoFailedLog: a log that could not be read is read
// again at the next request; a log read is kept while the range stays.
func TestActivityCacheKeepsNoFailedLog(t *testing.T) {
	var reads atomic.Int32
	fail := true
	c := &activityLogCache{read: func(r store.WorkspaceRepo) ([]workspace.CommitInfo, error) {
		reads.Add(1)
		if fail {
			return nil, errors.New("git log: timed out")
		}
		return []workspace.CommitInfo{{SHA: "a"}}, nil
	}}
	r := store.WorkspaceRepo{RepoID: "r", Path: "/r"}
	if log := c.log(r, "b", "t"); log != nil {
		t.Fatalf("failed read: %+v", log)
	}
	fail = false
	if log := c.log(r, "b", "t"); len(log) != 1 {
		t.Fatalf("the failed read was kept: %+v", log)
	}
	c.log(r, "b", "t")
	if n := reads.Load(); n != 2 {
		t.Fatalf("reads = %d, want 2 (failed, then read and kept)", n)
	}
	// Another range reads again.
	c.log(r, "b", "t2")
	if n := reads.Load(); n != 3 {
		t.Fatalf("reads after the tip moved = %d, want 3", n)
	}
}
