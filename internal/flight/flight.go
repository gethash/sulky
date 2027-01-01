// Package flight coalesces concurrent calls for one key: while a call for
// a key runs, other callers for that key wait for its result instead of
// starting their own. The daemon's caches run their slow lookups (git, the
// keychain, a CLI) outside their own mutex, so one slow key never holds up
// another; a Group keeps a burst of misses for the same key from starting
// the same lookup many times over.
package flight

import "sync"

// Group coalesces calls per key. The zero value is ready to use.
type Group[V any] struct {
	mu sync.Mutex
	m  map[string]*call[V]
}

type call[V any] struct {
	done chan struct{}
	v    V
}

// Do runs fn for key, unless a call for key is already running: then it
// waits for that call and returns its result. Calls for other keys never
// wait on each other. A call that panics gives its waiters V's zero value.
func (g *Group[V]) Do(key string, fn func() V) V {
	g.mu.Lock()
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		<-c.done
		return c.v
	}
	c := &call[V]{done: make(chan struct{})}
	if g.m == nil {
		g.m = map[string]*call[V]{}
	}
	g.m[key] = c
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.m, key)
		g.mu.Unlock()
		close(c.done)
	}()
	c.v = fn()
	return c.v
}
