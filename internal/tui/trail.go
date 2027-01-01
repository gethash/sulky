package tui

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// The transcript stands on a step trail (foundation Glyphs, option A
// "tree"): the tool calls, permissions and decisions of one run hang on
// "┌ ├ └", "│" carries the line past a decision and a subagent's rows. A
// message, a thought, a prompt or a turn end ends a run. A subagent is a
// node whose head is the bold word; its own calls hang under it as a second
// trail. The trail depends on the neighbours of an entry, so the entries
// are grouped first and drawn after.

// maxSubCalls is how many of a running subagent's calls its branch shows;
// the earlier ones are counted on one line.
const maxSubCalls = 6

// tnode is one step of a trail.
type tnode struct {
	kind     string // call, decision, sub, plan, fold, step, thought
	callID   string
	text     string
	failed   bool
	denied   bool   // kind decision: it did not let the call run
	perm     bool   // asked for an answer
	permText string // an MCP call's request, in words (approvalWords); else text says it
	permSeq  int64  // the request's seq (an approval id's <seq>)
	stale    bool   // asked, but its turn or process ended unanswered
	// question is what a question asks (its permission entry's text);
	// qDecision and qAnswer how it closed, once it did.
	question, qDecision, qAnswer string
	ask                          *attention.EntryAsk // who asks a question that is not the agent's choice
	notes                        []string            // styled lines under the node (its decision)
	sub                          *subHead            // kind sub
	children                     []*tnode
	hidden                       int    // earlier children left out
	result                       string // a failed subagent's report, first line; a call of sulky's tools: its answer
	sulky                        *attention.SulkyCall
	status                       string  // a call of sulky's tools: its tool status
	lines                        *[2]int // an edit: the lines it added and removed (trailCtx.edits)
	cmd                          string  // a call: its whole title, the command y copies
	// walkable: a call of the run being read whose output O can open
	// (session.tool_output names it by this session's tool call id).
	walkable bool
	// A call's facts (Entry.Command and what follows it) and what the
	// stretch of calls it stands in needs.
	tkind              string // the ACP tool kind
	command, cwd       string // the whole command and where it ran
	exit               *int
	ts, started, ended int64  // unix ms: the entry's, the call began, it ended
	running            bool   // the harness says it is still in flight
	auto               bool   // a failed command's card opens by itself
	foldID             string // a call that hangs under that fold or step
	fold               *foldInfo
}

// foldInfo is a command run's head (3 or more consecutive calls that are not
// edits) or a finished step's, drawn as one node.
type foldInfo struct {
	cmds []string // the commands of the calls it holds, for y
	// words is a step's head, styled (its edits' +/− in their colours);
	// the node's text holds the same words plain.
	words string
}

// subHead is what a subagent's head says.
type subHead struct {
	task, status string
	since        int64 // running: when it started (unix ms)
	tools        int
	files        int  // -1: unknown
	beside       bool // open beside the pane
}

// tblock is a run of steps, one entry that stands alone, or the divider
// before a run.
type tblock struct {
	run     []*tnode
	entry   *attention.Entry
	divider string // the divider's words
	turnEnd string // the words of a turn end
	// shared: the turn's end snapshot was taken while another workspace's
	// agent worked in the same folder (Turn.shared).
	shared bool
	// warn: a system entry that is the run's start warnings, drawn as
	// yellow "!" lines.
	warn bool
	// raw are a run's steps before its command runs were folded: what a
	// step's head counts.
	raw []*tnode
	// gap: a blank row stands before it (a new step's message or thought
	// in the running turn).
	gap bool
	// interim: an agent message more calls follow in its turn.
	interim bool
	// thought is an ended thought as a node of the walk: one line until it
	// is opened (ac.folds).
	thought *tnode
}

// run is one session of a workspace (PROJECT.md §4: a run is a session,
// however often its harness process was started again): its entries and
// the divider before it ("" none).
type run struct {
	entries []attention.Entry
	divider string
	// warnings are the session's start warnings (store.Session.Warnings):
	// the system entry that carries them is drawn as a warning.
	warnings []string
}

// trailCtx is what drawing a transcript needs besides its entries.
type trailCtx struct {
	agents map[string]attention.Subagent // by subagent id
	// shared are the turns of the last run whose snapshot holds another
	// workspace's edits too (by the seq that ended them); sharedWith names
	// the workspaces that share the folder now ("" unknown).
	shared     map[int64]bool
	sharedWith string
	now        time.Time // for how long a subagent runs (zero: the wall clock)
	// beside is the subagent open beside the pane: its head reads
	// "beside →" and its calls stay folded (they are on the right).
	beside string
	// model names a model as its harness lists it (nil: as passed); the
	// start-workspace call shows it.
	model func(harness, model string) string
	// edits are the lines the last run's edits added and removed, by tool
	// call id (Model.editCounts): only edits whose lines can be named.
	edits map[string][2]int
	// outs are the tool outputs opened with O, by tool call id; sel is the
	// call the walk's cursor stands on ("" no walk) and selOut how many
	// lines its output took, for the pane to keep both in view.
	outs   map[string]*toolOut
	sel    string
	selOut *int
	// folds are the command runs, steps and thoughts opened with O, by
	// their node's id.
	folds map[string]bool
	// steps: the running turn's finished steps fold (the session's pane).
	steps bool
	// harness is the session's harness, for the name of the harness's own
	// dialogs ("Claude Code: …"); "" where unknown.
	harness string
	// paths is what the trail's paths are worded against.
	paths pathCtx
}

func (c trailCtx) agent(id string) (attention.Subagent, bool) {
	a, ok := c.agents[id]
	return a, ok && id != ""
}

// agentName is a harness as people know it.
func agentName(harness string) string { return acp.HarnessName(harness) }

// isStart reports whether a system entry marks a new harness process.
// Within a run it draws nothing: a reclaim goes on with the same
// conversation; only the requests asked before it wait no more.
func isStart(e attention.Entry) bool {
	return e.Kind == attention.KindSystem && strings.HasPrefix(e.Text, "harness started")
}

// runDivider is the divider before a run, worded as the app does:
// "restarted · OpenCode · today 14:02"; a fork names when its source run
// started: "forked from today 13:40 · Claude Code · today 14:02".
func runDivider(s store.Session, source *store.Session, now time.Time) string {
	when := runTime(s.CreatedAt, now)
	switch {
	case s.ForkedFrom == "":
		return "restarted · " + agentName(s.Harness) + " · " + when
	case source == nil || source.CreatedAt == 0:
		return "forked from an earlier run · " + agentName(s.Harness) + " · " + when
	}
	return "forked from " + runTime(source.CreatedAt, now) + " · " + agentName(s.Harness) + " · " + when
}

// runTime: "today 14:02", "Dec 7 14:02", "Dec 7 2025 14:02".
func runTime(ms int64, now time.Time) string {
	t := time.UnixMilli(ms).In(now.Location())
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return "today " + t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 2 15:04")
	}
	return t.Format("Jan 2 2006 15:04")
}

// buildBlocks groups runs of entries into blocks. root is the parent whose
// entries count as top level: "" for the agent, a subagent's spawn for its
// own transcript.
//
// The result is memoised (blocksCache): a frame that changes nothing — a
// tick, a key that does not move the trail — draws the same blocks again
// without rebuilding them over every entry. The key is everything the
// blocks depend on (blocksFingerprint), the look and the second of the
// clock; a call that names no clock (turnNodes) is never cached, because a
// running turn's fold head then counts on the wall clock and changes every
// frame. The cached blocks are read only: nothing that draws them writes to
// them.
func buildBlocks(runs []run, root string, ac trailCtx) []tblock {
	if ac.now.IsZero() {
		return buildBlocksOf(runs, root, ac)
	}
	key := blocksKey{root: root, fp: blocksFingerprint(runs, root, ac), look: lookGen, sec: ac.now.Unix()}
	if blocks, ok := blocksCache[key]; ok {
		return blocks
	}
	blocks := buildBlocksOf(runs, root, ac)
	if len(blocksCache) >= blocksCacheMax {
		blocksCache = map[blocksKey][]tblock{}
	}
	blocksCache[key] = blocks
	return blocks
}

// blocksKey names one buildBlocks call: the root, a fingerprint of the runs
// and the trailCtx fields that reach the blocks, the look (the styled lines
// carry setLook's colours) and the second of ac.now (a running turn's fold
// head counts whole seconds).
type blocksKey struct {
	root string
	fp   uint64
	look uint64
	sec  int64
}

// blocksCache memoises buildBlocks' result. The TUI draws on one goroutine,
// so the map needs no lock; the bound keeps a long session's per-second
// snapshots from piling up.
var blocksCache = map[blocksKey][]tblock{}

// blocksCacheMax bounds the memo: one session's pane, a subagent's pane and
// the archive's runs at a few seconds each is the working set.
const blocksCacheMax = 16

// fpSeed seeds the fingerprint hashes: one per process, so the same inputs
// fingerprint the same within a run. The cache lives in one process, so a
// seed that differs between processes costs nothing.
var fpSeed = maphash.MakeSeed()

// blocksFingerprint hashes everything buildBlocks and the drawing of its
// blocks read: the root, the runs' dividers, warnings and entries — whole,
// every field, because a stale key would show stale text — and the
// trailCtx fields that reach the blocks: the subagents, the shared turns,
// the edits' counts, the opened folds, the subagent open beside, and the
// model labeler's words for the sulky calls that name one. The maps are
// hashed in sorted key order, so the same content fingerprints the same
// however Go iterates them.
func blocksFingerprint(runs []run, root string, ac trailCtx) uint64 {
	var h maphash.Hash
	h.SetSeed(fpSeed)
	fpStr(&h, root)
	for _, r := range runs {
		fpStr(&h, r.divider)
		for _, w := range r.warnings {
			fpStr(&h, w)
		}
		for i := range r.entries {
			hashEntry(&h, &r.entries[i], ac.model)
		}
		h.WriteByte(runSep)
	}
	for _, id := range slices.Sorted(maps.Keys(ac.agents)) {
		fpStr(&h, "agent")
		fpStr(&h, id)
		hashSubagent(&h, ac.agents[id])
	}
	for _, seq := range slices.Sorted(maps.Keys(ac.shared)) {
		fpStr(&h, "shared")
		fpInt(&h, seq)
		if ac.shared[seq] {
			h.WriteByte(trueSep)
		}
	}
	fpStr(&h, "beside")
	fpStr(&h, ac.beside)
	for _, id := range slices.Sorted(maps.Keys(ac.edits)) {
		fpStr(&h, "edit")
		fpStr(&h, id)
		fpInt(&h, int64(ac.edits[id][0]))
		fpInt(&h, int64(ac.edits[id][1]))
	}
	for _, id := range slices.Sorted(maps.Keys(ac.folds)) {
		fpStr(&h, "fold")
		fpStr(&h, id)
		if ac.folds[id] {
			h.WriteByte(trueSep)
		}
	}
	if ac.steps {
		h.WriteByte(trueSep)
	}
	fpStr(&h, ac.paths.root)
	fpStr(&h, ac.paths.home)
	fpStr(&h, ac.harness)
	return h.Sum64()
}

// The fingerprint's separators: bytes no transcript text carries, so the
// fields' boundaries stay distinct in the hashed stream.
const (
	runSep  = 1
	trueSep = 2
)

// fpStr hashes a string with its length first, so no two field sequences
// hash alike.
func fpStr(h *maphash.Hash, s string) {
	fpInt(h, int64(len(s)))
	h.WriteString(s)
}

func fpInt(h *maphash.Hash, v int64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(v))
	h.Write(b[:])
}

// hashEntry hashes one transcript entry: every field buildBlocks or the
// drawing of its block reads, so no change of content slips past the cache.
func hashEntry(h *maphash.Hash, e *attention.Entry, label func(harness, model string) string) {
	fpInt(h, e.Seq)
	fpInt(h, e.TS)
	fpStr(h, e.Kind)
	fpStr(h, e.Text)
	fpStr(h, e.ToolCallID)
	fpStr(h, e.Parent)
	fpStr(h, e.Subagent)
	fpStr(h, e.Spawns)
	fpStr(h, e.AgentStatus)
	fpStr(h, e.ToolKind)
	for _, a := range e.Attachments {
		fpStr(h, a)
	}
	if e.From == nil {
		h.WriteByte(3)
	} else {
		fpStr(h, e.From.Session)
		fpStr(h, e.From.Workspace)
		fpStr(h, e.From.Title)
	}
	for _, f := range e.Files {
		fpStr(h, f.Path)
		fpInt(h, int64(f.Line))
	}
	fpStr(h, e.ToolStatus)
	fpStr(h, e.Output)
	fpInt(h, int64(e.OutputCut))
	if e.HasOutput {
		h.WriteByte(4)
	}
	fpStr(h, e.Command)
	fpStr(h, e.Cwd)
	if e.ExitCode == nil {
		h.WriteByte(5)
	} else {
		fpInt(h, int64(*e.ExitCode))
	}
	fpInt(h, e.StartedTS)
	fpInt(h, e.EndedTS)
	if e.Sulky == nil {
		h.WriteByte(6)
	} else {
		hashSulky(h, e.Sulky, label)
	}
	fpStr(h, e.MCP)
	if e.Warning {
		h.WriteByte(7)
	}
	fpStr(h, e.Approval)
	fpStr(h, e.DecidedBy)
	fpStr(h, e.Rule)
	if e.Ask == nil {
		h.WriteByte(8)
	} else {
		fpStr(h, e.Ask.From)
		fpStr(h, e.Ask.Server)
		fpStr(h, e.Ask.Kind)
		fpStr(h, e.Ask.Host)
	}
}

// hashSubagent hashes a subagent as the trail's head reads it.
func hashSubagent(h *maphash.Hash, a attention.Subagent) {
	fpStr(h, a.Session)
	fpStr(h, a.Task)
	fpStr(h, a.Type)
	fpStr(h, a.Prompt)
	fpStr(h, a.Report)
	fpStr(h, a.Status)
	if a.Tracked {
		h.WriteByte(8)
	}
	fpInt(h, a.StartedAt)
	fpInt(h, a.EndedAt)
	fpInt(h, int64(a.Tools))
	for _, f := range a.Files {
		fpStr(h, f)
	}
	for _, p := range a.Paths {
		fpStr(h, p)
	}
	fpStr(h, a.Waiting)
	if a.Cancellable {
		h.WriteByte(9)
	}
}

// hashSulky hashes a call of sulky's tools and the model labeler's words
// for the agent it starts: the label depends on the model's harness info,
// which changes without the entry changing.
func hashSulky(h *maphash.Hash, c *attention.SulkyCall, label func(harness, model string) string) {
	fpStr(h, c.Tool)
	if c.Input == nil {
		h.WriteByte(10)
	} else {
		in := c.Input
		fpStr(h, in.Prompt)
		fpStr(h, in.Harness)
		fpStr(h, in.Model)
		fpStr(h, in.Effort)
		fpStr(h, in.Name)
		fpStr(h, in.Base)
		fpStr(h, in.Stop)
		fpStr(h, in.Workspace)
		fpStr(h, in.Text)
		for _, w := range in.Workspaces {
			fpStr(h, w)
		}
		fpInt(h, int64(in.TimeoutS))
		fpStr(h, in.Message)
		fpStr(h, in.Title)
		fpStr(h, in.Body)
		if in.Draft {
			h.WriteByte(11)
		}
		if label != nil && c.Tool == attention.ToolStartWorkspace && in.Model != "" {
			fpStr(h, label(in.Harness, in.Model))
		}
	}
	fpStr(h, c.Result)
	for i := range c.More {
		hashSulky(h, &c.More[i], label)
	}
}

// buildBlocksOf groups the runs into blocks without the cache.
func buildBlocksOf(runs []run, root string, ac trailCtx) []tblock {
	spawns := map[string]bool{}
	for _, r := range runs {
		for _, e := range r.entries {
			if e.Kind == attention.KindSubagent && e.ToolCallID != "" {
				spawns[e.ToolCallID] = true
			}
		}
	}
	var blocks []tblock
	for ri, r := range runs {
		from := len(blocks)
		var ends []int64 // seqs where a turn or the process ended
		byParent := map[string][]attention.Entry{}
		var top []attention.Entry
		for _, e := range r.entries {
			if e.Parent != root && spawns[e.Parent] {
				byParent[e.Parent] = append(byParent[e.Parent], e)
				continue
			}
			top = append(top, e)
		}
		pairLinks(top)
		var cur []*tnode
		// running: the turn has begun and not ended, so far in the entries.
		running := false
		// flush closes the run of steps; live says its turn goes on after
		// it, tail that nothing came after it yet.
		flush := func(live, tail bool) {
			if len(cur) > 0 {
				blocks = append(blocks, tblock{run: foldRuns(cur, live, tail, ac), raw: cur})
				cur = nil
			}
		}
		if r.divider != "" {
			blocks = append(blocks, tblock{divider: r.divider})
		}
		last := ri == len(runs)-1
		var promptTS int64
		files := map[string]bool{}
		for i := range top {
			e := top[i]
			noteFiles(e, files)
			switch e.Kind {
			case attention.KindToolCall, attention.EntryToolFailed, attention.KindPermission, attention.KindDecision, attention.KindSubagent, attention.KindPlan:
				cur = addNode(cur, e, byParent, ac)
				for _, c := range byParent[e.ToolCallID] {
					noteFiles(c, files)
				}
				continue
			}
			flush(running && e.Kind != attention.KindTurnEnd && e.Kind != attention.KindError && e.Kind != attention.KindPrompt, false)
			switch e.Kind {
			case attention.KindPrompt:
				running = true
			case attention.KindTurnEnd, attention.KindError:
				running = false
			}
			switch {
			case isStart(e):
				ends = append(ends, e.Seq)
			case e.Kind == attention.KindSystem && e.Text == "terminate requested":
			case startWarning(e, r.warnings):
				blocks = append(blocks, tblock{entry: &top[i], warn: true})
			case e.Kind == attention.KindPrompt:
				promptTS, files = e.TS, map[string]bool{}
				blocks = append(blocks, tblock{entry: &top[i]})
			case e.Kind == attention.KindTurnEnd:
				ends = append(ends, e.Seq)
				// Seqs count per session: ac.shared names the last run's.
				blocks = append(blocks, tblock{entry: &top[i], turnEnd: turnEndText(e, promptTS, len(files)), shared: last && ac.shared[e.Seq]})
			case e.Kind == attention.KindError:
				ends = append(ends, e.Seq)
				blocks = append(blocks, tblock{entry: &top[i]})
			default:
				blocks = append(blocks, tblock{entry: &top[i]})
			}
		}
		flush(running, true)
		markProse(blocks[from:], last && running, last, ac)
		// A request nobody answered before its turn or its process ended
		// waits no more: an earlier run's, or one before a later end.
		for _, b := range blocks[from:] {
			walkNodes(b.run, func(n *tnode) {
				// Tool call ids are the session's own: the counts are the
				// last run's.
				if c, ok := ac.edits[n.callID]; ok && last && n.kind == "call" && !n.failed && n.sulky == nil && !hasCounts(n.text) {
					n.lines = &c
				}
				n.walkable = last && n.callID != "" && (n.kind == "call" || n.kind == "fold" || n.kind == "step")
				if !n.perm {
					return
				}
				if !last {
					n.stale = true
				}
				for _, end := range ends {
					if end > n.permSeq {
						n.stale = true
					}
				}
			})
		}
	}
	return blocks
}

// walkNodes calls fn for every node of a trail, children included.
func walkNodes(nodes []*tnode, fn func(*tnode)) {
	for _, n := range nodes {
		fn(n)
		walkNodes(n.children, fn)
	}
}

// noteFiles adds the files an edit names.
func noteFiles(e attention.Entry, files map[string]bool) {
	switch e.ToolKind {
	case "edit", "delete", "move":
		for _, f := range e.Files {
			files[f.Path] = true
		}
	}
}

// addNode adds an entry to a run: a call, a permission (on its call when
// the agent named it first), a decision (under the request it answers), a
// failure (on its call), a subagent with its own calls, a plan as one line
// (its markdown is read with i, never in the trail).
func addNode(nodes []*tnode, e attention.Entry, byParent map[string][]attention.Entry, ac trailCtx) []*tnode {
	find := func(id string) *tnode {
		if id == "" {
			return nil
		}
		for _, n := range nodes {
			if n.callID == id {
				return n
			}
		}
		return nil
	}
	text := firstLine(e.Text)
	switch e.Kind {
	case attention.KindToolCall:
		if find(e.ToolCallID) != nil {
			return nodes
		}
		n := &tnode{kind: "call", callID: e.ToolCallID, text: text, cmd: strings.TrimSpace(e.Text), failed: e.ToolStatus == "failed", sulky: e.Sulky, status: e.ToolStatus,
			tkind: e.ToolKind, command: e.Command, cwd: e.Cwd, exit: e.ExitCode, ts: e.TS, started: e.StartedTS, ended: e.EndedTS,
			running: e.ToolStatus == "pending" || e.ToolStatus == "in_progress"}
		if n.sulky != nil {
			n.text, n.result = sulkyWords(n.sulky, n.status, n.failed, ac.model)
		}
		return append(nodes, n)
	case attention.EntryToolFailed:
		text = strings.TrimSpace(strings.TrimPrefix(text, "failed"))
		full := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e.Text), "failed"))
		if n := find(e.ToolCallID); n != nil {
			n.failed, n.running, n.text, n.cmd = true, false, cmp.Or(text, n.text), cmp.Or(full, n.cmd)
			if n.sulky != nil {
				n.text, n.result = sulkyWords(n.sulky, n.status, true, ac.model)
			}
			return nodes
		}
		return append(nodes, &tnode{kind: "call", callID: e.ToolCallID, text: text, cmd: full, failed: true})
	case attention.KindPermission:
		words := mcpPermWords(e)
		if e.ToolKind == attention.ToolKindQuestion {
			q, _, _ := strings.Cut(strings.TrimSpace(e.Text), "\n")
			words = questionAskWords(e.Ask, ac.harness, q)
			if n := find(e.ToolCallID); n != nil && e.ToolCallID != "" {
				n.perm, n.permSeq, n.permText, n.question, n.ask = true, e.Seq, words, q, e.Ask
				return nodes
			}
			return append(nodes, &tnode{kind: "call", callID: e.ToolCallID, text: q, perm: true, permSeq: e.Seq, permText: words, question: q, ask: e.Ask})
		}
		if n := find(e.ToolCallID); n != nil {
			n.perm, n.permSeq, n.permText = true, e.Seq, words
			return nodes
		}
		return append(nodes, &tnode{kind: "call", callID: e.ToolCallID, text: text, perm: true, permSeq: e.Seq, permText: words})
	case attention.KindDecision:
		kind, _, _ := strings.Cut(e.Text, ": ")
		if e.DecidedBy == attention.DecidedByReviewer {
			// The harness's own reviewer: no request of sulky's to answer.
			return append(nodes, &tnode{kind: "decision", text: reviewerText(e), denied: !strings.HasPrefix(kind, "allow")})
		}
		if n := answered(nodes, e); n != nil && n.question != "" {
			_, rest, _ := strings.Cut(e.Text, ": ")
			n.perm, n.stale, n.permText = false, false, ""
			n.qDecision, n.qAnswer = kind, rest
			return nodes
		}
		if n := answered(nodes, e); n != nil {
			n.perm, n.stale, n.permText = false, false, ""
			n.notes = append(n.notes, decisionNote(kind))
			return nodes
		}
		if words := mcpDecisionWords(e); words != "" {
			kind, _, _ := strings.Cut(text, ": ")
			return append(nodes, &tnode{kind: "decision", text: decisionText(kind + ": " + words)})
		}
		return append(nodes, &tnode{kind: "decision", text: decisionText(text)})
	case attention.KindPlan:
		return append(nodes, &tnode{kind: "plan", text: "plan · " + cmp.Or(planHeading(e.Text), "(empty)")})
	case attention.KindSubagent:
		return append(nodes, subNode(e, byParent, ac))
	}
	return nodes
}

// answered is the request a decision answers: by its approval id (the
// request's seq), by its tool call, else the last one still asking –
// subagents' requests included.
func answered(nodes []*tnode, e attention.Entry) *tnode {
	var seq int64
	if i := strings.LastIndexByte(e.Approval, ':'); i >= 0 {
		seq, _ = strconv.ParseInt(e.Approval[i+1:], 10, 64)
	}
	var byID, byCall, lastAsking *tnode
	walkNodes(nodes, func(n *tnode) {
		if !n.perm {
			return
		}
		switch {
		case seq > 0 && n.permSeq == seq:
			byID = n
		case e.ToolCallID != "" && n.callID == e.ToolCallID:
			byCall = n
		}
		lastAsking = n
	})
	switch {
	case byID != nil:
		return byID
	case byCall != nil:
		return byCall
	}
	return lastAsking
}

// decisionNote is a decision under its request: "✓ allowed once".
func decisionNote(kind string) string {
	w := cmp.Or(decisionWords[kind], kind)
	if strings.HasPrefix(kind, "allow") {
		return sOK.Render("✓ " + w)
	}
	return sDim.Render("✓ " + w)
}

// reviewerText words a decision of the harness's own reviewer: "echo:
// whoami allowed by the agent's reviewer (risk low)".
func reviewerText(e attention.Entry) string {
	kind, title, _ := strings.Cut(e.Text, ": ")
	how := "allowed"
	if !strings.HasPrefix(kind, "allow") {
		how = "denied"
	}
	t := title + " " + how + " by the agent's reviewer"
	if e.Rule != "" {
		t += " (risk " + e.Rule + ")"
	}
	return t
}

// subNode is a subagent with its calls: open while it works, its head alone
// once it ended. Its report is read with v and in its own view; only a
// failed one keeps the report's first line under its head.
func subNode(e attention.Entry, byParent map[string][]attention.Entry, ac trailCtx) *tnode {
	n := &tnode{kind: "sub", callID: e.ToolCallID, ts: e.TS}
	h := &subHead{task: firstLine(e.Text), status: cmp.Or(e.AgentStatus, attention.SubagentRunning), since: e.TS, files: -1}
	a, known := ac.agent(e.Spawns)
	if known {
		h.task, h.status, h.since, h.tools, h.files = cmp.Or(firstLine(a.Task), h.task), a.Status, a.StartedAt, a.Tools, len(a.Files)
		n.started, n.ended = a.StartedAt, a.EndedAt
	}
	n.sub = h
	var kids []*tnode
	lastMsg := ""
	for _, c := range byParent[e.ToolCallID] {
		switch c.Kind {
		case attention.KindMessage:
			if t := strings.TrimSpace(c.Text); t != "" {
				lastMsg = t
			}
		case attention.KindToolCall, attention.EntryToolFailed, attention.KindPermission, attention.KindDecision, attention.KindSubagent:
			kids = addNode(kids, c, byParent, ac)
		}
	}
	if !known {
		for _, k := range kids {
			if k.kind != "decision" {
				h.tools++
			}
		}
	}
	if ac.beside != "" && e.Spawns == ac.beside {
		h.beside = true // its calls and its report are on the right
		return n
	}
	switch h.status {
	case attention.SubagentFailed:
		n.result = firstLine(cmp.Or(a.Report, lastMsg))
		return n
	case attention.SubagentDone, attention.SubagentCancelled:
		return n
	}
	if len(kids) > maxSubCalls {
		n.hidden, kids = len(kids)-maxSubCalls, kids[len(kids)-maxSubCalls:]
	}
	n.children = kids
	return n
}

// renderNodes draws a trail; prefix is what stands before its glyphs.
func renderNodes(nodes []*tnode, prefix string, w int, ac trailCtx) []string {
	now := ac.now
	var out []string
	for i, n := range nodes {
		last := i == len(nodes)-1
		g := "├"
		switch {
		case last:
			g = "└"
		case i == 0:
			g = "┌"
		}
		bar := "│"
		if last {
			bar = " "
		}
		lead := sDim.Render(prefix)
		at := len(out)
		// room is what the node's words have of the line.
		room := w - lipgloss.Width(prefix+g+" ")
		switch {
		case n.kind == "sub":
			out = append(out, truncate(lead+sDim.Render(g+" ")+subHeadText(n.sub, now, ac.paths), w))
		case n.kind == "fold":
			out = append(out, truncate(lead+sDim.Render(g+" "+n.text), w))
		case n.kind == "step":
			out = append(out, truncate(lead+sDim.Render(g+" ")+n.fold.words, w))
		case n.kind == "plan":
			out = append(out, truncate(lead+sDim.Render(g+" ▤ "+n.text), w))
		case n.perm && n.stale:
			text := cmp.Or(n.permText, fitPaths(ac.paths.shortPaths(n.text), room-lipgloss.Width("⏸  – not answered")))
			out = append(out, truncate(lead+sDim.Render(g+" ⏸ "+text+" – not answered"), w))
		case n.perm:
			text := cmp.Or(n.permText, fitPaths(ac.paths.shortPaths(n.text), room-lipgloss.Width("⏸ ")))
			out = append(out, truncate(lead+sSignal.Render(g+" ⏸ "+text), w))
		case n.question != "" && n.qDecision != "":
			out = append(out, truncate(lead+sDim.Render(g+" ")+questionTrailLine(n.qDecision, n.qAnswer, n.question, n.ask, ac.harness), w))
		case n.failed:
			text, in := ac.paths.callLine(n.text, n.cwd)
			out = append(out, callRow(lead+sErr.Render(g+" failed "), sErr, text, in, "", room-lipgloss.Width("failed "), w))
		case n.kind == "decision" && n.denied:
			out = append(out, truncate(lead+sDim.Render(g+" ✗ "+n.text), w))
		case n.kind == "decision":
			out = append(out, truncate(lead+sDim.Render(g+" ")+sOK.Render("✓ "+n.text), w))
		default:
			text, in := ac.paths.callLine(n.text, n.cwd)
			counts := ""
			// The counts stay; the call's words give way to them.
			if n.lines != nil {
				if c := lineCounts(*n.lines); c != "" && lipgloss.Width(c)+12 < w {
					counts = c
				}
			}
			out = append(out, callRow(sDim.Render(prefix+g+" "), sDim, text, in, counts, room, w))
		}
		if n.walkable && ac.sel == n.callID {
			out[at] = selectedLine(out[at], w)
		}
		under := prefix + bar
		for _, note := range n.notes {
			out = append(out, truncate(sDim.Render(under+"   ")+note, w))
		}
		if n.walkable && n.kind == "call" {
			rows := n.cardLines(ac.outs[n.callID], under, w, ac.paths)
			out = append(out, rows...)
			if ac.sel == n.callID && ac.selOut != nil {
				*ac.selOut = len(rows)
			}
		}
		if n.hidden > 0 {
			out = append(out, truncate(sDim.Render(fmt.Sprintf("%s … %d earlier", under+" ", n.hidden)), w))
		}
		kids := renderNodes(n.children, under+" ", w, ac)
		out = append(out, kids...)
		if (n.kind == "fold" || n.kind == "step") && ac.sel == n.callID && ac.selOut != nil {
			*ac.selOut = len(kids) // the run's calls stay in view with its head
		}
		switch {
		case n.result != "" && n.kind == "sub": // a failed subagent's report
			out = append(out, truncate(sDim.Render(under+"   ")+sErr.Render(n.result), w))
		case n.result != "":
			out = append(out, truncate(sDim.Render(under+"   "+n.result), w))
		}
	}
	return out
}

// callRow draws a call's line: lead, then its words in st with their paths
// cut to fit room, then the edit's counts and the dim "in <in>": the words
// give way to those two, unless the pane is too narrow for them.
func callRow(lead string, st lipgloss.Style, text, in, counts string, room, w int) string {
	tail := ""
	if counts != "" {
		tail += " " + counts
	}
	if in != "" {
		// The folder takes at most a third of the line; the command's
		// words matter more.
		tail += sDim.Render("  in " + cutPath(in, max(12, w/3-5)))
	}
	tw := lipgloss.Width(tail)
	if tail != "" && tw+12 >= w {
		tail, tw = "", 0
	}
	line := lead + st.Render(fitPaths(text, room-tw))
	if tail == "" {
		return truncate(line, w)
	}
	return truncate(line, w-tw) + tail
}

// subHeadText: "subagent · task · running 2m · 9 tools · 0 files", one row.
func subHeadText(h *subHead, now time.Time, p pathCtx) string {
	st := subStatus(h.status, h.since, 0, now)
	meta := plural(h.tools, "tool")
	if h.files >= 0 {
		meta += " · " + plural(h.files, "file")
	}
	task := sDim.Render(" · " + p.shortPaths(h.task))
	if h.beside { // board 916: open beside the pane
		task += sDim.Render(" · ") + sAccent.Render("beside →")
	}
	return sBold.Render("subagent") + task + sDim.Render(" · ") + st + sDim.Render(" · "+meta)
}

// subStatus names a subagent's status in words, styled: "waits for you"
// in the signal colour, "running 2m", "done 1m 05s" with its end.
func subStatus(status string, started, ended int64, now time.Time) string {
	switch status {
	case attention.SubagentWaits:
		return sSignal.Render("waits for you")
	case attention.SubagentRunning:
		if a := ago(started, now); a != "" {
			return sDim.Render("running " + a)
		}
		return sDim.Render("running")
	case attention.SubagentFailed:
		return sErr.Render("failed")
	case attention.SubagentDone:
		if ended > started && started > 0 {
			return sDim.Render("done " + duration(time.Duration(ended-started)*time.Millisecond))
		}
		return sDim.Render("done")
	}
	return sDim.Render(cmp.Or(status, "unknown"))
}

// turnEndText words a turn's end: "turn ended after 1m 12s · 2 files".
func turnEndText(e attention.Entry, promptTS int64, files int) string {
	reason := strings.TrimSpace(e.Text)
	text := "turn ended"
	switch reason {
	case "", "end_turn":
	case "cancelled":
		text = "turn cancelled"
	case "max_tokens":
		text = "turn ended at the token limit"
	case "max_turn_requests":
		text = "turn ended at the request limit"
	case "refusal":
		text = "the agent refused"
	case "self-started":
		text = "the agent's own run ended"
	default:
		text = "turn ended (" + reason + ")"
	}
	if promptTS > 0 && e.TS > promptTS && reason != "self-started" {
		text += " after " + duration(time.Duration(e.TS-promptTS)*time.Millisecond)
	}
	if files > 0 {
		text += " · " + plural(files, "file")
	}
	return text
}

// duration: 40s, 1m 12s, 2h 05m.
func duration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// renderBlock draws one block in w cells.
func renderBlock(b tblock, ac trailCtx, w int) []string {
	lines := renderBlockOnly(b, ac, w)
	if b.gap && len(lines) > 0 {
		return append([]string{""}, lines...)
	}
	return lines
}

// renderBlockOnly draws one block without the blank row before it.
func renderBlockOnly(b tblock, ac trailCtx, w int) []string {
	switch {
	case b.divider != "":
		return []string{divider(b.divider, w)}
	case b.run != nil:
		return renderNodes(b.run, " ", w, ac)
	case b.thought != nil:
		return thoughtNode(b, ac, w)
	}
	e := *b.entry
	text := strings.TrimRight(e.Text, "\n ")
	var s string
	switch e.Kind {
	case attention.KindPrompt:
		if e.From != nil {
			// The planning agent sent it through sulky's tools: its words,
			// not the person's, so not in their colour, with a dim lead
			// naming the agent's workspace.
			who := truncate(cmp.Or(oneLine(e.From.Title), e.From.Workspace), max(10, w/2))
			s = wrap(sDim.Render("» from "+who+" ·")+" "+text, w)
		} else {
			s = lipgloss.NewStyle().Foreground(cCyan).Bold(true).Render(wrap("» "+text, w))
		}
		if len(e.Attachments) > 0 {
			s += "\n" + sDim.Render(truncate("attached "+strings.Join(e.Attachments, ", "), w))
		}
	case attention.KindMessage:
		if b.interim { // the agent goes on: its words step back
			s = strings.Join(renderMarkdownDim(text, w), "\n")
			break
		}
		s = strings.Join(renderMarkdown(text, w), "\n")
	case attention.KindThought:
		s = strings.Join(thoughtLines(text, w), "\n")
	case attention.KindTurnEnd:
		s = sDim.Render(truncate("· "+b.turnEnd, w))
		if b.shared {
			// The turn's diff may hold the other agent's edits.
			s += "\n" + sDim.Render(indent(wrap(sharedNote(ac.sharedWith), max(10, w-2)), "  "))
		}
	case attention.KindError:
		s = sErr.Render(wrap("! "+text, w))
	case attention.KindSystem:
		if b.warn {
			// Like any other trail line, a long warning wraps under its own text.
			s = sWarn.Render(indentFrom(wrap(text, max(10, w-2)), "! ", "  "))
			break
		}
		s = sDim.Render(truncate("· "+text, w))
	default:
		return nil
	}
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// thoughtLines draws a thought while it streams: dim italic, its inline
// Markdown (**bold**, `code`, links) drawn instead of shown, on at most
// three rows.
func thoughtLines(text string, w int) []string { return thoughtRows(text, "", w, 3) }

// thoughtRows draws a thought behind lead on at most limit rows (0: all),
// the last one cut with "…" when more was left.
func thoughtRows(text, lead string, w, limit int) []string {
	text = oneLine(text)
	if text == "" {
		return nil
	}
	if strings.ContainsRune("#>-+", rune(text[0])) {
		text = "\\" + text // a thought is a line, not a heading, a quote or a list
	}
	r := &mdRenderer{src: []byte(text), osc8: mdOSC8}
	base := mdRun{italic: true, dim: true}
	runs := r.runs(mdParser.Parse(mdReader(r.src)), base)
	if lead != "" {
		l := base
		l.text = lead
		runs = append([]mdRun{l}, runs...)
	}
	lines := mdWrap(runs, max(w, 8), mdOSC8)
	if limit > 0 && len(lines) > limit {
		lines = lines[:limit]
		lines[limit-1] = ansi.Truncate(lines[limit-1], max(w, 8)-1, "") + lipgloss.NewStyle().Foreground(cDim).Italic(true).Render("…")
	}
	return lines
}

// sharedNote is the note under a turn whose end snapshot may hold another
// workspace's edits.
func sharedNote(with string) string {
	return "the folder is shared: these changes may include " + cmp.Or(with, "another workspace") + "'s"
}

// mcpPermWords is the request of an MCP call's permission entry in words,
// as the approval says it ("" for any other entry): the entry's text is the
// harness's title, the line after it the arguments as compact JSON.
func mcpPermWords(e attention.Entry) string {
	if e.MCP == "" {
		return ""
	}
	_, detail, _ := strings.Cut(e.Text, "\n")
	a := store.Approval{MCP: e.MCP, Detail: strings.TrimSpace(detail)}
	if _, ok := mcpCallOf(a); !ok {
		return ""
	}
	return approvalWords(a)
}

// mcpDecisionWords is the call a decision entry of an MCP call answers, in
// words, without its arguments (the decision's text carries only the
// harness's title): "propose pull request", "github: create_issue" ("" for
// any other decision).
func mcpDecisionWords(e attention.Entry) string {
	if e.MCP == "" {
		return ""
	}
	if c, ok := mcpCallOf(store.Approval{MCP: e.MCP}); ok {
		return c.Subject
	}
	return ""
}

// startWarning reports whether a system entry is the start_warnings record
// of a run: the entry the daemon marks, or, from a daemon that does not
// mark it, a system entry whose lines are all of the run's warnings.
func startWarning(e attention.Entry, warnings []string) bool {
	if e.Kind != attention.KindSystem || strings.TrimSpace(e.Text) == "" {
		return false
	}
	if e.Warning {
		return true
	}
	if len(warnings) == 0 {
		return false
	}
	for _, l := range strings.Split(e.Text, "\n") {
		if l = strings.TrimSpace(l); l != "" && !slices.Contains(warnings, l) {
			return false
		}
	}
	return true
}

// carriesWarning reports whether a system entry says the start warning w: a
// marked record has it among its lines; an unmarked one only when it is
// that warning alone.
func carriesWarning(e attention.Entry, w string) bool {
	if !e.Warning {
		return startWarning(e, []string{w})
	}
	return slices.ContainsFunc(strings.Split(e.Text, "\n"), func(l string) bool { return strings.TrimSpace(l) == w })
}

// untrailedWarnings are the start warnings of s that no entry of its
// transcript carries: a shim below protocol 3 writes no start_warnings
// record, so the pane's header says them. Nothing while the transcript is
// not loaded.
func (m *Model) untrailedWarnings(s *store.Session) []string {
	if len(s.Warnings) == 0 {
		return nil
	}
	t := m.transcripts[s.ID]
	if t == nil || (!t.loaded && len(t.entries) == 0) {
		return nil
	}
	var rest []string
	for _, w := range s.Warnings {
		if !slices.ContainsFunc(t.entries, func(e attention.Entry) bool { return carriesWarning(e, w) }) {
			rest = append(rest, w)
		}
	}
	return rest
}

// indentFrom puts first before the first line of s and rest before the
// others.
func indentFrom(s, first, rest string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		p := rest
		if i == 0 {
			p = first
		}
		ls[i] = p + strings.TrimRight(l, " ")
	}
	return strings.Join(ls, "\n")
}

// indent puts prefix before every line of s.
func indent(s, prefix string) string {
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		ls[i] = prefix + strings.TrimRight(l, " ")
	}
	return strings.Join(ls, "\n")
}

// divider is a rule with words in its middle: "──── restarted · OpenCode · today 14:02 ────".
func divider(text string, w int) string {
	t := " " + text + " "
	if lipgloss.Width(t)+2 > w {
		return sDim.Render(truncate(strings.TrimSpace(t), w))
	}
	n := (w - lipgloss.Width(t)) / 2
	return sDim.Render(strings.Repeat("─", n) + t + strings.Repeat("─", w-n-lipgloss.Width(t)))
}

// renderRuns draws the end of a transcript into at most h lines.
func renderRuns(runs []run, root string, ac trailCtx, w, h int) string {
	blocks := buildBlocks(runs, root, ac)
	if ac.sel != "" {
		return renderFollowing(blocks, ac, w, h)
	}
	var parts [][]string
	used := 0
	for i := len(blocks) - 1; i >= 0 && used < h; i-- {
		ls := renderBlock(blocks[i], ac, w)
		if len(ls) == 0 {
			continue
		}
		parts = append(parts, ls)
		used += len(ls)
	}
	var lines []string
	for i := len(parts) - 1; i >= 0; i-- {
		lines = append(lines, parts[i]...)
	}
	if len(lines) > h {
		lines = lines[len(lines)-h:]
	}
	return strings.Join(lines, "\n")
}

// renderFollowing draws the walk (O): every block, so the call under the
// cursor is found, then the h lines that hold it and its output; the tail
// where the cursor stands on the newest call.
func renderFollowing(blocks []tblock, ac trailCtx, w, h int) string {
	var lines []string
	for _, b := range blocks {
		lines = append(lines, renderBlock(b, ac, w)...)
	}
	sel := -1
	for i, l := range lines {
		if rest, ok := strings.CutPrefix(l, selMark); ok {
			lines[i] = rest
			if sel < 0 {
				sel = i
			}
		}
	}
	if len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	end := len(lines)
	if sel >= 0 {
		out := 0
		if ac.selOut != nil {
			out = *ac.selOut
		}
		end = min(end, max(sel+1+out+2, h))
	}
	return strings.Join(lines[end-h:end], "\n")
}

// renderTranscript draws a session's entries alone (no earlier runs).
func renderTranscript(entries []attention.Entry, w, h int) string {
	return renderRuns([]run{{entries: entries}}, "", trailCtx{}, w, h)
}

// sessionRuns are the runs a pane shows: the earlier sessions of its
// workspace that are loaded, then the current one, with a divider between
// two runs. The oldest one shown has a divider of its own only when it is
// a fork with nothing older left (the app's forkAtTop), or when older runs
// exist and its start is in view.
func (m *Model) sessionRuns(s *store.Session, entries []attention.Entry) []run {
	hist := m.history[s.ID]
	if hist == nil || hist.loading {
		return []run{{entries: entries, warnings: s.Warnings}}
	}
	runs, div := m.earlierRuns(hist, s)
	return append(runs, run{entries: entries, divider: div, warnings: s.Warnings})
}

// restoredRuns are what the pane of a workspace restored from the archive
// shows before its first agent: the archived workspaces' last runs and,
// under them, the "restored from archive" divider the new runs start at
// (as in the app). Nil while loading, and when the archive had no runs.
func (m *Model) restoredRuns(it item) []run {
	if it.session != nil {
		return nil
	}
	hist := m.history[historyKey(it)]
	if hist == nil || hist.loading || len(hist.runs) == 0 {
		return nil
	}
	runs, div := m.earlierRuns(hist, nil)
	if div == "" {
		return runs
	}
	return append(runs, run{divider: div})
}

// earlierRuns are hist's runs with their dividers, and the divider above
// the run after them: cur's, or (cur nil, a restored workspace before its
// first agent) the one where the archive's runs end.
func (m *Model) earlierRuns(hist *history, cur *store.Session) ([]run, string) {
	now := m.now()
	top := func(p store.Session, cut bool) string {
		if (hist.complete && p.ForkedFrom != "") || (!hist.complete && !cut) {
			return runDivider(p, hist.source(p), now)
		}
		return ""
	}
	// Where the runs cross from an archived workspace into the one
	// restored from it, the divider says so.
	restored := func(prev, cur store.Session) bool {
		return prev.WorkspaceID != cur.WorkspaceID && prev.WorkspaceID != "" && cur.WorkspaceID != ""
	}
	var runs []run
	for i, p := range hist.runs {
		div := runDivider(p.sess, hist.source(p.sess), now)
		switch {
		case i == 0:
			div = top(p.sess, p.cut)
		case restored(hist.runs[i-1].sess, p.sess):
			div = restoredDivider(hist.restored[hist.runs[i-1].sess.WorkspaceID], now)
		}
		runs = append(runs, run{entries: p.entries, divider: div, warnings: p.sess.Warnings})
	}
	n := len(hist.runs)
	if cur == nil {
		if n == 0 {
			return runs, ""
		}
		if from, ok := hist.restored[hist.runs[n-1].sess.WorkspaceID]; ok {
			return runs, restoredDivider(from, now)
		}
		return runs, ""
	}
	div := runDivider(*cur, hist.source(*cur), now)
	switch {
	case n == 0:
		// The current run is the oldest shown. Its transcript keeps the
		// newest entries only, so its start may be out of view: a divider
		// there says no more than the chip line.
		div = top(*cur, true)
	case restored(hist.runs[n-1].sess, *cur):
		div = restoredDivider(hist.restored[hist.runs[n-1].sess.WorkspaceID], now)
	}
	return runs, div
}
