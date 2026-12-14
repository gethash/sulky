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
		c.OnClose(func() { d.dropSize(c, id) })
	}
	return api.TerminalResizeResult{Rows: r, Cols: k}, t.Resize(r, k)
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
