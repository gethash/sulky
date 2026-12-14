package daemon

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Ref watching: while a client shows a workspace's history it holds a lease
// (workspace.watch) and the daemon stats the files that move when refs move,
// every few seconds, and publishes workspace.changed {"refs": ref} when one
// did. No git process runs for it, and nothing runs at all while no lease
// is held: clients renew their lease while the view is visible, and a lease
// that is not renewed (a client that vanished without closing, a view
// hidden) ends by itself.

const (
	defaultRefPoll     = 2 * time.Second
	defaultRefDebounce = 300 * time.Millisecond
)

// refWatch is the leases and the watcher goroutines they keep alive, one
// per workspace. mu guards the maps only; it is never held while a file is
// statted, the store read or an event published.
type refWatch struct {
	poll, debounce time.Duration
	ttl            time.Duration // how long a lease holds without renewal

	mu     sync.Mutex
	leases map[string]map[*api.Conn]time.Time // by workspace id: the connections' lease expiries
	stops  map[string]context.CancelFunc      // the running watchers, by workspace id
	conns  map[*api.Conn]bool                 // connections whose close releases their leases
}

// newRefWatch reads the test knobs SULKY_TEST_REFWATCH_POLL and
// SULKY_TEST_REFWATCH_LEASE: tests cannot wait seconds for each poll.
func newRefWatch() *refWatch {
	rw := &refWatch{poll: defaultRefPoll, debounce: defaultRefDebounce, ttl: api.WatchLeaseSeconds * time.Second,
		leases: map[string]map[*api.Conn]time.Time{}, stops: map[string]context.CancelFunc{}, conns: map[*api.Conn]bool{}}
	if v, err := time.ParseDuration(os.Getenv("SULKY_TEST_REFWATCH_POLL")); err == nil && v > 0 {
		rw.poll = v
	}
	if v, err := time.ParseDuration(os.Getenv("SULKY_TEST_REFWATCH_LEASE")); err == nil && v > 0 {
		rw.ttl = v
	}
	return rw
}

// watchRefs takes, renews (on) or releases (!on) c's lease on w. The first
// lease starts the watcher; the last one to end stops it.
func (d *Daemon) watchRefs(c *api.Conn, w store.Workspace, on bool) {
	rw := d.refs
	if !on {
		rw.release(c, w.ID)
		return
	}
	// The baseline is read before the lease is answered, so a change right
	// after is seen as one, and outside the lock (stats).
	base := refSignature(w)
	rw.mu.Lock()
	m := rw.leases[w.ID]
	if m == nil {
		m = map[*api.Conn]time.Time{}
		rw.leases[w.ID] = m
	}
	m[c] = time.Now().Add(rw.ttl)
	first := !rw.conns[c]
	rw.conns[c] = true
	var wctx context.Context
	if rw.stops[w.ID] == nil {
		parent := d.ctx
		if parent == nil {
			parent = context.Background()
		}
		var cancel context.CancelFunc
		wctx, cancel = context.WithCancel(parent)
		rw.stops[w.ID] = cancel
	}
	rw.mu.Unlock()
	if first {
		c.OnClose(func() { rw.dropConn(c) })
	}
	if wctx != nil {
		go d.watchLoop(wctx, w.ID, base)
	}
}

// release ends c's lease on one workspace; the watcher stops with the last.
func (rw *refWatch) release(c *api.Conn, wsID string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	rw.removeLocked(c, wsID)
}

// dropConn ends every lease c holds: the connection closed.
func (rw *refWatch) dropConn(c *api.Conn) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	delete(rw.conns, c)
	for id := range rw.leases {
		rw.removeLocked(c, id)
	}
}

func (rw *refWatch) removeLocked(c *api.Conn, wsID string) {
	m := rw.leases[wsID]
	delete(m, c)
	if len(m) == 0 {
		rw.endLocked(wsID)
	}
}

// live drops the leases that ran out and reports whether any is left. With
// none the watcher is unregistered here, under the same lock a new lease
// takes, so a lease that arrives next starts a fresh watcher.
func (rw *refWatch) live(ctx context.Context, wsID string) bool {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if ctx.Err() != nil {
		return false // stopped: removeLocked did the bookkeeping
	}
	now := time.Now()
	m := rw.leases[wsID]
	for c, exp := range m {
		if now.After(exp) {
			delete(m, c)
		}
	}
	if len(m) > 0 {
		return true
	}
	rw.endLocked(wsID)
	return false
}

// end stops the watcher of ctx and drops its workspace's leases (the
// workspace was archived or removed). A watcher that was stopped already
// leaves the books alone: another one may have taken its place.
func (rw *refWatch) end(ctx context.Context, wsID string) {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if ctx.Err() == nil {
		rw.endLocked(wsID)
	}
}

func (rw *refWatch) endLocked(wsID string) {
	delete(rw.leases, wsID)
	if stop := rw.stops[wsID]; stop != nil {
		stop()
		delete(rw.stops, wsID)
	}
}

// watchLoop is the watcher of one workspace: it compares the signature of
// its ref files every poll, and after a change waits debounce (a commit
// writes several files, a rebase many commits) before it tells clients.
func (d *Daemon) watchLoop(ctx context.Context, wsID, sig string) {
	rw := d.refs
	tick := time.NewTicker(rw.poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !rw.live(ctx, wsID) {
			return
		}
		w, err := d.store.Workspace(wsID)
		if err != nil || w.ArchivedAt != 0 {
			rw.end(ctx, wsID)
			return
		}
		if refSignature(w) == sig {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(rw.debounce):
		}
		sig = refSignature(w)
		d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]any{"refs": w.Ref()}})
		d.kickGit(w.ID) // the status' ahead and behind follow the refs
	}
}

// refSignature is what the workspace's ref files look like now: for each,
// whether it exists, its modification time and size. Reads no git state
// but stats.
func refSignature(w store.Workspace) string {
	var b strings.Builder
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		for _, p := range workspace.RefPaths(r) {
			fi, err := os.Stat(p)
			if err != nil {
				fmt.Fprintf(&b, "%s -\n", p)
				continue
			}
			fmt.Fprintf(&b, "%s %d %d\n", p, fi.ModTime().UnixNano(), fi.Size())
		}
	}
	return b.String()
}
