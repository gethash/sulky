package daemon

import (
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

// What an agent's shell wrote. An execute tool call names no files, so
// the daemon pictures the working tree when one starts and again when it
// ends (workspace.ReadTreeState: git status with sizes and times, no
// commit) and records the files that changed in between as the call's
// edits: rows of file_read with kind edit, so every client that shows what
// the agent edited shows them too. It records only what it can tell for
// sure and nothing otherwise:
//
//   - Exactly one call that can change files (execute, edit, delete,
//     move) of any session in the folder ran from the call's start until
//     its "after" was taken (by the envelopes' times, after a short grace
//     for a session whose frames come later).
//   - The "before" was taken before the command wrote: the command can
//     run only after the call's first frame, so a file the before lists
//     whose inode changed at or after that frame means it came too late.
//     The before is taken off the read loop and may come after the command
//     began; this check is how the daemon knows.
//   - A file counts only when its inode changed between the call's start
//     and end (workspace.ChangedFiles).
//
// What it decides is not in events.jsonl: like the turn snapshots it is
// what the working tree looked like, which no log can bring back. The
// rows stay in the store (a log folded again only adds its own rows); a
// call that ended while the daemon was down is simply not attributed.

// Bounds of the attribution: shellSlack allows for the envelope's time
// (when the shim read the frame, in ms) against the files' change times;
// shellGrace waits for frames of other sessions in the same folder that
// were on their way when the after was taken; a call ended longer ago
// than shellKeep stays only while a call that may overlap it is open.
var (
	shellSlack = 20 * time.Millisecond
	shellGrace = 200 * time.Millisecond
	shellKeep  = time.Minute
)

// shellState tracks the tool calls that can change files, by folder (a
// repo's path: the workspaces in one folder share it).
type shellState struct {
	mu     sync.Mutex
	calls  map[string]*writerCall   // open calls by session and tool call id
	folder map[string][]*writerCall // open and recently ended calls by folder
}

// writerCall is one tool call that can change files.
type writerCall struct {
	session, ws, id, kind, subagent string
	folders                         []string
	repos                           []store.WorkspaceRepo // with git: the ones to picture (execute)
	// start and end are the envelopes' times (unix ms); start 0: unknown
	// (open when the session went live); end 0 while it runs. done is when
	// its after was taken (0 until then): until then it counts as running.
	start, end, done int64
	late             bool // nothing to attribute: its start was not seen, or it was dropped
	pending          bool // an ended execute call whose files are being told
	before           chan struct{}
	pics             map[string]workspace.TreeState // the before, by repo id
	why              string                         // why there is no before ("" when there is)
}

func callKey(session, id string) string { return session + "\x00" + id }

// onWriter is the supervisor's OnWriter: it runs in a session's read loop
// and returns at once; the pictures are taken on goroutines of their own.
func (d *Daemon) onWriter(wsID, sessionID string, e supervisor.WriterEvent) {
	if e.Drop != "" {
		d.dropWriters(sessionID, e.Drop, e.TS)
		return
	}
	if e.Call.Start {
		d.startWriter(wsID, sessionID, e)
	}
	if e.Call.End {
		d.endWriter(sessionID, e)
	}
}

func (d *Daemon) startWriter(wsID, sessionID string, e supervisor.WriterEvent) {
	w, err := d.store.Workspace(wsID)
	if err != nil || w.ArchivedAt != 0 {
		return
	}
	c := &writerCall{session: sessionID, ws: wsID, id: e.Call.ID, kind: e.Call.Kind, subagent: e.Subagent, start: e.TS, late: e.Late}
	if e.Late {
		c.start = 0
	}
	for _, r := range w.Repos {
		c.folders = append(c.folders, filepath.Clean(r.Path))
		if r.HasGit() {
			c.repos = append(c.repos, r)
		}
	}
	shell := c.kind == "execute" && !c.late && len(c.repos) > 0
	if shell {
		c.before = make(chan struct{})
	}
	st := &d.shell
	st.mu.Lock()
	if st.calls == nil {
		st.calls, st.folder = map[string]*writerCall{}, map[string][]*writerCall{}
	}
	if old := st.calls[callKey(sessionID, c.id)]; old != nil {
		old.end, old.late = e.TS, true // the same id again: the old one is over
	}
	st.calls[callKey(sessionID, c.id)] = c
	for _, f := range c.folders {
		st.folder[f] = append(st.folder[f], c)
	}
	st.pruneLocked(time.Now().UnixMilli())
	st.mu.Unlock()
	if !shell {
		return
	}
	if !d.snapBegin() {
		c.why = "daemon stopping"
		close(c.before)
		return
	}
	go func() {
		defer d.snaps.Done()
		defer close(c.before)
		c.pics = map[string]workspace.TreeState{}
		for _, r := range c.repos {
			p, err := workspace.ReadTreeState(r, nil)
			if err != nil {
				c.why = "before: " + err.Error()
				return
			}
			c.pics[r.RepoID] = p
		}
		d.log.Debug("shell before", "session", sessionID, "call", c.id)
	}()
}

func (d *Daemon) endWriter(sessionID string, e supervisor.WriterEvent) {
	st := &d.shell
	st.mu.Lock()
	c := st.calls[callKey(sessionID, e.Call.ID)]
	if c != nil {
		delete(st.calls, callKey(sessionID, e.Call.ID))
		c.end = e.TS
	}
	why := ""
	switch {
	case c == nil || c.kind != "execute":
		st.mu.Unlock()
		return
	case len(c.repos) == 0:
		why = "no git"
	case c.late:
		why = "start not seen"
	case !d.snapBegin():
		why = "daemon stopping"
	default:
		c.pending = true
	}
	st.mu.Unlock()
	if why != "" {
		d.log.Debug("shell call", "session", sessionID, "call", c.id, "skipped", why)
		return
	}
	go func() {
		defer d.snaps.Done()
		files, why := d.shellFiles(c)
		st.mu.Lock()
		c.pending = false
		st.mu.Unlock()
		if why != "" {
			d.log.Debug("shell call", "session", sessionID, "call", c.id, "skipped", why)
			return
		}
		rows := make([]store.FileSeen, 0, len(files))
		for _, f := range files {
			rows = append(rows, store.FileSeen{Seq: e.Seq, TS: e.TS, Path: f, Kind: "edit", Subagent: c.subagent, Shell: true})
		}
		if len(rows) > 0 {
			if err := d.store.Apply(store.Apply{SessionID: sessionID, FilesSeen: rows}); err != nil {
				d.log.Warn("record shell writes", "session", sessionID, "call", c.id, "err", err)
				return
			}
			d.filesSeen(c.ws, sessionID, e.Seq)
			// The turn's file count and the inbox's review of it add the
			// files only a shell call wrote (withShellFiles), which may come
			// after the turn ended.
			d.bus.Publish(bus.Event{Type: bus.SessionHistory, WorkspaceID: c.ws, SessionID: sessionID})
			d.bus.Publish(bus.Event{Type: bus.InboxChanged})
		}
		d.log.Debug("shell call", "session", sessionID, "call", c.id, "files", len(rows))
	}()
}

// shellFiles takes the after of an ended execute call and returns the
// files it wrote (absolute paths), or why it tells none.
func (d *Daemon) shellFiles(c *writerCall) ([]string, string) {
	<-c.before
	if c.why != "" {
		return nil, c.why
	}
	from := c.start*int64(time.Millisecond) - shellSlack.Nanoseconds()
	to := (c.end+1)*int64(time.Millisecond) + shellSlack.Nanoseconds()
	for _, p := range c.pics {
		if p.WrittenSince(from) {
			return nil, "before taken after the command wrote"
		}
	}
	after := map[string]workspace.TreeState{}
	for _, r := range c.repos {
		b := c.pics[r.RepoID]
		a, err := workspace.ReadTreeState(r, &b)
		if err != nil {
			return nil, "after: " + err.Error()
		}
		after[r.RepoID] = a
	}
	st := &d.shell
	st.mu.Lock()
	c.done = time.Now().UnixMilli()
	st.mu.Unlock()
	select {
	case <-time.After(shellGrace):
	case <-d.ctx.Done():
		return nil, "daemon stopping"
	}
	if other := st.overlap(c); other != nil {
		return nil, "overlaps " + other.kind + " call " + other.id + " of session " + other.session
	}
	var out []string
	for _, r := range c.repos {
		for _, rel := range workspace.ChangedFiles(c.pics[r.RepoID], after[r.RepoID], from, to) {
			out = append(out, filepath.Join(r.Path, filepath.FromSlash(rel)))
		}
	}
	return out, ""
}

// overlap returns another call in one of c's folders that ran while c did
// (from its start until its after was taken), or nil.
func (st *shellState) overlap(c *writerCall) *writerCall {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, f := range c.folders {
		for _, x := range st.folder[f] {
			if x == c {
				continue
			}
			// an execute call counts until its after was taken
			if x.start <= c.done && (x.end == 0 || x.pending || max(x.end, x.done) >= c.start) {
				return x
			}
		}
	}
	return nil
}

// dropWriters forgets the open calls of a session (only the agent's own:
// DropAgent, at a turn's end; all: the harness is gone) that will never
// end; they stay as ended at ts for the calls they overlapped.
func (d *Daemon) dropWriters(sessionID, which string, ts int64) {
	st := &d.shell
	st.mu.Lock()
	defer st.mu.Unlock()
	for k, c := range st.calls {
		if c.session != sessionID || (which == supervisor.DropAgent && c.subagent != "") {
			continue
		}
		c.end, c.late = ts, true
		delete(st.calls, k)
		if c.before != nil {
			d.log.Debug("shell call", "session", sessionID, "call", c.id, "skipped", "never ended")
		}
	}
}

// pruneLocked forgets ended calls no call can overlap any more: ended
// before shellKeep and before every running call of their folder started.
func (st *shellState) pruneLocked(now int64) {
	running := func(c *writerCall) bool { return c.end == 0 || c.pending }
	for f, cs := range st.folder {
		oldest := now
		for _, c := range cs {
			if running(c) {
				oldest = min(oldest, c.start)
			}
		}
		keep := slices.DeleteFunc(cs, func(c *writerCall) bool {
			ended := max(c.end, c.done)
			return !running(c) && ended < now-shellKeep.Milliseconds() && ended < oldest
		})
		if len(keep) == 0 {
			delete(st.folder, f)
		} else {
			st.folder[f] = keep
		}
	}
}

// shellOnly counts the files only shell calls wrote, per turn: shell rows
// whose file no edit tool call of the same turn named (the fold counts
// those, State.TurnFiles). A row belongs to the first turn whose end seq
// is at or after it; ends lists the turns' end seqs in order, and rows
// after the last end count under 0 (a turn still running). Files compare
// by repo and path, so a harness's resolved path and the configured one
// a shell write is recorded under are the same file.
func shellOnly(w store.Workspace, edits []store.TurnEdit, ends []int64) map[int64]int {
	key := editKey(w)
	type turn struct{ named, shell map[string]bool }
	by := map[int64]*turn{}
	for _, e := range edits {
		end := int64(0)
		if i, _ := slices.BinarySearch(ends, e.Seq); i < len(ends) {
			end = ends[i]
		}
		t := by[end]
		if t == nil {
			t = &turn{named: map[string]bool{}, shell: map[string]bool{}}
			by[end] = t
		}
		if e.Shell {
			t.shell[key(e)] = true
		} else {
			t.named[key(e)] = true
		}
	}
	out := map[int64]int{}
	for end, t := range by {
		for k := range t.shell {
			if !t.named[k] {
				out[end]++
			}
		}
	}
	return out
}

// editKey names an edit row's file by repo and path inside it: resolved
// by the daemon where it has done so, else from the path under a repo's
// folder as configured or with symlinks resolved; else the path itself.
func editKey(w store.Workspace) func(store.TurnEdit) string {
	type root struct{ repo, path string }
	var roots []root
	for _, r := range w.Repos {
		roots = append(roots, root{r.RepoID, filepath.Clean(r.Path)})
		if real, err := filepath.EvalSymlinks(r.Path); err == nil && real != filepath.Clean(r.Path) {
			roots = append(roots, root{r.RepoID, real})
		}
	}
	return func(e store.TurnEdit) string {
		if e.Repo != "" && e.Rel != "" {
			return e.Repo + "\x00" + filepath.ToSlash(e.Rel)
		}
		for _, r := range roots {
			if rel, err := filepath.Rel(r.path, filepath.Clean(e.Path)); err == nil && filepath.IsLocal(rel) {
				return r.repo + "\x00" + filepath.ToSlash(rel)
			}
		}
		return e.Path
	}
}

// withShellFiles adds to each turn's file count the files only shell
// calls wrote in it (shellOnly).
func (d *Daemon) withShellFiles(s store.Session, turns []store.Turn) {
	if len(turns) == 0 {
		return
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return
	}
	edits, err := d.store.TurnEdits(s.ID, 0, 0)
	if err != nil || !slices.ContainsFunc(edits, func(e store.TurnEdit) bool { return e.Shell }) {
		return
	}
	ends := make([]int64, len(turns))
	for i, t := range turns {
		ends[i] = t.Seq
	}
	extra := shellOnly(w, edits, ends)
	for i := range turns {
		turns[i].Files += extra[turns[i].Seq]
	}
}

// lastTurnShellFiles counts the files only shell calls wrote in a
// session's last finished turn (store.LastTurnSpan).
func (d *Daemon) lastTurnShellFiles(s store.Session) int {
	after, to, ok, err := d.store.LastTurnSpan(s.ID)
	if err != nil || !ok {
		return 0
	}
	edits, err := d.store.TurnEdits(s.ID, after, to)
	if err != nil || !slices.ContainsFunc(edits, func(e store.TurnEdit) bool { return e.Shell }) {
		return 0
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range shellOnly(w, edits, nil) {
		n += c
	}
	return n
}
