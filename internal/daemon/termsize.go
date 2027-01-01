package daemon

import (
	"sync"

	"github.com/gethash/sulky/internal/api"
)

// termSizes keeps the size each connection asks for per terminal. Two
// views of one PTY (the app's drawer and a terminal window) would fight
// over its size if the last resize won; the PTY takes the smallest rows
// and columns among them instead, like tmux, so every view shows all of
// it. A connection's size goes when it detaches or closes. All of it lives
// in the daemon: the terminal shim keeps its one resize op.
type termSizes struct {
	mu sync.Mutex
	m  map[string]map[*api.Conn][2]uint16 // terminal id → connection → rows, cols
}

// set records c's size for terminal id and returns the size the PTY takes
// now; first is true when c had none for it before.
func (s *termSizes) set(id string, c *api.Conn, rows, cols uint16) (r, k uint16, first bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]map[*api.Conn][2]uint16{}
	}
	if s.m[id] == nil {
		s.m[id] = map[*api.Conn][2]uint16{}
	}
	_, had := s.m[id][c]
	s.m[id][c] = [2]uint16{rows, cols}
	r, k = s.minLocked(id)
	return r, k, !had
}

// drop forgets c's size for id and returns the size the PTY takes then
// (ok false: nobody else asked for one, leave it as it is).
func (s *termSizes) drop(id string, c *api.Conn) (r, k uint16, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, had := s.m[id][c]; !had {
		return 0, 0, false
	}
	delete(s.m[id], c)
	if len(s.m[id]) == 0 {
		delete(s.m, id)
		return 0, 0, false
	}
	r, k = s.minLocked(id)
	return r, k, true
}

// dropConn forgets every size c asked for and returns the terminals whose
// size was then set by the others (id → rows, cols).
func (s *termSizes) dropConn(c *api.Conn) map[string][2]uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	left := map[string][2]uint16{}
	for id, m := range s.m {
		if _, had := m[c]; !had {
			continue
		}
		delete(m, c)
		if len(m) == 0 {
			delete(s.m, id)
			continue
		}
		r, k := s.minLocked(id)
		left[id] = [2]uint16{r, k}
	}
	return left
}

func (s *termSizes) minLocked(id string) (rows, cols uint16) {
	for _, v := range s.m[id] {
		if rows == 0 || (v[0] > 0 && v[0] < rows) {
			rows = v[0]
		}
		if cols == 0 || (v[1] > 0 && v[1] < cols) {
			cols = v[1]
		}
	}
	return rows, cols
}

// resizeFor records c's size and resizes the PTY to the smallest size.
func (d *Daemon) resizeFor(c *api.Conn, id string, rows, cols uint16) (api.TerminalResizeResult, error) {
	t, err := d.terms.Get(id)
	if err != nil {
		return api.TerminalResizeResult{}, err
	}
	r, k, first := d.termSizes.set(id, c, rows, cols)
	if first {
		d.connOnce(c, "sizes", func() { d.dropSizes(c) })
	}
	return api.TerminalResizeResult{Rows: r, Cols: k}, t.Resize(r, k)
}

// dropSizes forgets all of a closed connection's sizes.
func (d *Daemon) dropSizes(c *api.Conn) {
	for id, rk := range d.termSizes.dropConn(c) {
		if t, err := d.terms.Get(id); err == nil {
			_ = t.Resize(rk[0], rk[1])
		}
	}
}

// dropSize forgets c's size for a terminal; the others' smallest applies.
func (d *Daemon) dropSize(c *api.Conn, id string) {
	r, k, ok := d.termSizes.drop(id, c)
	if !ok {
		return
	}
	if t, err := d.terms.Get(id); err == nil {
		_ = t.Resize(r, k)
	}
}
