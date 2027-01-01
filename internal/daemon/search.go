package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

// searchKinds are the transcript entries worth finding: what the person
// asked, what the agent said and did, and what went wrong. Thoughts,
// decisions and turn ends would only add noise.
var searchKinds = map[string]bool{
	attention.KindPrompt: true, attention.KindMessage: true, attention.KindToolCall: true, attention.EntryToolFailed: true,
	attention.KindSubagent: true, attention.KindPermission: true, attention.KindError: true,
}

// searchBatch is how many entries one store transaction indexes: the
// store has one connection, which sessions and the API wait for.
const searchBatch = 200

// maxSearchHits caps one search's answer.
const maxSearchHits = 200

// searchIndexer keeps the full-text index of transcripts current: one
// goroutine indexes the new part of a session's log when a turn ends (and
// at the start and after a lost event, every log the index is behind
// on). It never blocks Recover; the index is rebuilt from events.jsonl
// whenever its rows are gone.
type searchIndexer struct {
	mu      sync.Mutex
	pending map[string]bool
	all     bool // look for every session behind (start, resync)
	kick    chan struct{}
}

func (ix *searchIndexer) add(id string, all bool) {
	ix.mu.Lock()
	if id != "" {
		ix.pending[id] = true
	}
	ix.all = ix.all || all
	ix.mu.Unlock()
	select {
	case ix.kick <- struct{}{}:
	default: // a run is already due; it takes this one too
	}
}

func (d *Daemon) searchLoop(ctx context.Context) {
	ix := &searchIndexer{pending: map[string]bool{}, kick: make(chan struct{}, 1)}
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-sub.C:
				switch ev.Type {
				case bus.SessionStateChanged:
					if snap, ok := ev.Data.(supervisor.StateSnapshot); ok && turnEnded[snap.State] && ev.SessionID != "" {
						ix.add(ev.SessionID, false)
					}
				case bus.SessionReport:
					// Every run ends with a usage report, also one the agent
					// started itself without changing the session's state.
					ix.add(ev.SessionID, false)
				case bus.Resync:
					ix.add("", true) // a turn end may be among the lost events
				}
			}
		}
	}()
	ix.add("", true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ix.kick:
		}
		ix.mu.Lock()
		ids, all := ix.pending, ix.all
		ix.pending, ix.all = map[string]bool{}, false
		ix.mu.Unlock()
		if all {
			behind, err := d.store.SearchBehind()
			if err != nil {
				d.log.Warn("search index: list sessions", "err", err)
			}
			for _, id := range behind {
				ids[id] = true
			}
		}
		for id := range ids {
			if err := d.indexSession(ctx, id); err != nil && ctx.Err() == nil {
				d.log.Warn("search index", "session", id, "err", err)
			}
			if ctx.Err() != nil {
				return
			}
		}
	}
}

// indexSession indexes the part of a session's log after what is indexed,
// up to the last point at rest (attention.TranscriptBuilder.AtRest): a
// turn still running, a replay of history or the agent's own run waits
// for the next pass, which starts a fresh builder right there. So an
// entry is never split between passes nor a replay taken for new work.
func (d *Daemon) indexSession(ctx context.Context, id string) error {
	seq, off, err := d.store.SearchProgress(id)
	if err != nil {
		return err
	}
	path := d.opts.Layout.Events(id)
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		// No log (removed by hand): nothing to index; mark it done, or it
		// would be listed as behind at every start.
		s, serr := d.store.Session(id)
		if serr != nil {
			return serr
		}
		return d.store.AddSearchDocs(id, nil, nil, s.LastEventSeq, 0)
	}
	if err != nil {
		return err
	}
	if fi.Size() < off { // a different file than the one indexed
		if err := d.store.DropSearchSession(id); err != nil {
			return err
		}
		seq, off = 0, 0
	}
	at, err := d.store.IndexPassState(id)
	if err != nil {
		return err
	}
	if off == 0 {
		at = store.PassState{}
	}
	// The pass state carries the agent's own session as folded where the
	// last pass stopped, so a builder that starts inside the log tells a
	// subagent's child session from it. Not the session's current id: that
	// may belong to a later process than the part of the log read now.
	b := attention.NewTranscript(id)
	b.Seed(at.Status, at.ClosesRuns, at.Root)
	rest := struct {
		seq, end int64
		n        int // entries of b up to the point at rest
		ns       int // status changes of b up to there
		nt       int // turns of b up to there
		at       store.PassState
	}{-1, 0, 0, 0, 0, store.PassState{}}
	flush := func() error {
		var docs []store.SearchDoc
		for _, e := range b.Entries[:rest.n] {
			if searchKinds[e.Kind] && e.Text != "" {
				docs = append(docs, store.SearchDoc{Seq: e.Seq, TS: e.TS, Kind: e.Kind, Text: e.Text})
			}
		}
		var states []store.StateChange
		for _, c := range b.States[:rest.ns] {
			states = append(states, store.StateChange{Seq: c.Seq, TS: c.TS, State: c.State})
		}
		// Turns first, on their own: rewritten when the pass repeats, never lost.
		var turns []store.Turn
		for _, t := range b.Turns[:rest.nt] {
			turns = append(turns, storeTurn(t))
		}
		var report *store.Turn
		if b.Report != nil {
			r := storeTurn(*b.Report)
			report = &r
		}
		if err := d.store.AddTurns(id, turns, report); err != nil {
			return err
		}
		// Docs, pass state and progress in one transaction: the next pass
		// seeds its builder with the state at the progress, not a later one.
		if err := d.store.AddSearchPass(id, docs, states, rest.at, rest.seq, rest.end); err != nil {
			return err
		}
		if len(turns) > 0 || report != nil {
			d.publishHistory(id)
		}
		b, rest.seq, rest.n, rest.ns, rest.nt = attention.NewTranscript(id), -1, 0, 0, 0
		b.Seed(rest.at.Status, rest.at.ClosesRuns, rest.at.Root)
		return nil
	}
	_, err = eventlog.ReadOffsetEach(path, off, seq, func(e eventlog.Envelope, end int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.Add(e)
		if !b.AtRest {
			return nil
		}
		rest.seq, rest.end, rest.n, rest.ns, rest.nt = e.Seq, end, len(b.Entries), len(b.States), len(b.Turns)
		rest.at.Status, rest.at.ClosesRuns, rest.at.Root = b.Resume()
		if rest.n >= searchBatch {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if rest.seq < 0 {
		// Nothing at rest since the last pass. A context report read here
		// belongs to the last turn already recorded; agents send it after
		// that turn ended, and no point at rest need ever follow. Write it
		// now and keep the progress where it is: the next pass reads it
		// again and writes the same values.
		if b.Report == nil {
			return nil
		}
		return d.writeReport(id, storeTurn(*b.Report))
	}
	return flush()
}

// writeReport applies a context report to the session's last recorded
// turn and tells the clients that show its history.
func (d *Daemon) writeReport(id string, report store.Turn) error {
	if err := d.store.AddTurns(id, nil, &report); err != nil {
		return err
	}
	d.publishHistory(id)
	return nil
}

func (d *Daemon) publishHistory(id string) {
	ev := bus.Event{Type: bus.SessionHistory, SessionID: id}
	if s, err := d.store.Session(id); err == nil {
		ev.ProjectID, ev.WorkspaceID = d.projectOf(s), s.WorkspaceID
	}
	d.bus.Publish(ev)
}

func (d *Daemon) registerSearch() {
	d.api.Handle(api.MSessionSearch, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionSearchParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		sq := store.SearchQuery{Text: q.Query, ProjectID: q.Project, Limit: q.Limit, Kinds: q.Kinds}
		switch {
		case sq.Limit <= 0:
			sq.Limit = 50
		case sq.Limit > maxSearchHits:
			sq.Limit = maxSearchHits
		}
		if q.Project != "" {
			if _, err := d.store.Project(q.Project); err != nil { // also one gone from config.toml: its sessions stay
				return nil, noProject(q.Project)
			}
		}
		if q.Workspace != "" {
			// An active workspace by any name resolveWS takes ("web" for the
			// main one): its ref, which archived workspaces of that name
			// share; a workspace id, archived ones too: that workspace
			// alone; else an archived one by its full ref.
			if w, err := d.ws.Resolve(q.Workspace); err == nil {
				sq.WorkspaceRef = w.Ref()
			} else if w, err := d.resolveWSHistory(q.Workspace); err == nil && w.ID == q.Workspace {
				sq.WorkspaceID = w.ID
			} else if ok, aerr := d.store.HasWorkspaceRef(q.Workspace); aerr == nil && ok {
				sq.WorkspaceRef = q.Workspace
			} else {
				return nil, &api.Error{Code: api.CodeNotFound, Message: "workspace " + q.Workspace + ": not found"}
			}
		}
		hits, err := d.store.Search(ctx, sq)
		if errors.Is(err, store.ErrEmptyQuery) {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "the search has no words to look for"}
		}
		if err != nil {
			return nil, err
		}
		return api.SessionSearchResult{Hits: hits}, nil
	})
}

// storeTurn is a turn of the transcript as the store keeps it (Shared
// comes from the snapshots when it is read back).
func storeTurn(t attention.Turn) store.Turn {
	return store.Turn{Seq: t.Seq, TS: t.TS, StartedAt: t.StartedAt, StartSeq: t.StartSeq, ContextUsed: t.ContextUsed, ContextSize: t.ContextSize,
		Cost: t.Cost, CostCurrency: t.CostCurrency, Files: t.Files, Tools: t.Tools,
		InputTokens: t.InputTokens, OutputTokens: t.OutputTokens, CacheReadTokens: t.CacheReadTokens, CacheWriteTokens: t.CacheWriteTokens, ThoughtTokens: t.ThoughtTokens}
}
