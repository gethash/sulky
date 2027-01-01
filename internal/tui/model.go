// Package tui is the terminal UI (`sulky ui`): what needs you, the
// projects with their workspaces and project detail with live transcripts.
// It is just another client of the daemon API (§16).
package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	keymap "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Conn is the daemon connection used by the UI.
type Conn interface {
	Call(ctx context.Context, method string, params, result any) error
	Events() <-chan api.Event
	Close() error
}

// Dialer opens a connection to the daemon.
type Dialer func() (Conn, error)

// ExecFunc builds a command that temporarily takes over the terminal
// (attach to a workspace terminal, run script, …).
type ExecFunc func(args ...string) *exec.Cmd

type view int

const (
	viewOverview view = iota // the Inbox: Needs you, Projects and the pane
	viewBoard                // the panes of the scope's workspaces by urgency
	viewGit                  // every branch of the scope
	viewActivity             // what happened in the scope, over time
	viewDiff
	viewHelp
	viewOptions
	viewTerminals // t: the workspace's terminals
	viewSubagents // v: the run's subagents
	viewSubagent  // one subagent's transcript
	viewRewind    // z: rewind to before an earlier prompt
	viewOutline   // T: the run's turns, each read in a pager
	viewTasks     // L: the agent's task list
	viewPlan      // i: the agent's plan, full screen
	viewPrune     // W: prune workspaces and purge old archives
	viewQuestion  // a on a question: the small form in the pane's place
)

type inputMode int

const (
	inputNone   inputMode = iota
	inputPrompt           // to a running agent
	inputStart            // to a workspace without a running agent: starts or brings it back
	inputNewForm
	inputConfirm
	inputCommit
	inputDecline     // the reason for declining an agent's proposal (pull request or workspace)
	inputRename      // the workspace's title
	inputTermNew     // a new terminal's command
	inputTermRename  // a terminal's title
	inputRestore     // R on an archived workspace: its confirm, name and first prompt
	inputPlanReason  // x in the plan pager: why the plan goes back
	inputGroupNew    // G on a project's line: the name of the group made of it
	inputGroupRename // e on a group's header: its new name
)

// item is one selectable row in the overview.
type item struct {
	section   string // "inbox" (Needs you) | "review" (Review) | "board" (Projects)
	ref       string // workspace ref
	projectID string
	project   string
	wsID      string
	session   *store.Session
	approvals []store.Approval
	ws        store.Workspace
	header    bool  // project line in Projects
	setup     bool  // inbox entry for a workspace whose setup failed
	since     int64 // inbox: since when it waits
	entryID   string
	// proposal: the inbox entry is the agent's pull request proposal;
	// wsProposal: its proposal of a new workspace (the entry's workspace
	// is the planner's).
	proposal   *api.InboxReview
	wsProposal *api.InboxReview
	// failure: the proposal failed to open (nil until it does).
	failure   *proposalFailure
	summary   api.ProjectSummary
	conflicts []workspace.Conflict
	terminals []terminal.Info
	// nested: a workspace an agent started, listed under its planner in
	// Projects.
	nested bool
	// proposals: how many workspace proposals its planner has open, when
	// y, m or x on the planner's row act on the oldest of them.
	proposals int
	// showProject: its chip line starts with its project (the Board
	// across every project).
	showProject bool
	// archHead: the project's "archived · n" line in Projects; archived:
	// an archived workspace's row under it (ref and wsID are its id).
	archHead, archived bool
	// group: the group the row stands in ("" for the ungrouped projects);
	// groupHead: the row is the group's header line (header is set too, so
	// no workspace action takes it for a project).
	group     string
	groupHead bool
	// planner: the ref of the planner whose started workspaces one line of
	// Needs you groups; an inbox entry carries it when it stands in such a
	// group, plannerHead marks the group's line (header is set too, so no
	// workspace action takes it for a workspace). kids are the group's
	// entries in list order, with their states for the line's counts.
	planner     string
	plannerHead bool
	kids        []plannerKid
}

// plannerKid is one entry of a planner's group.
type plannerKid struct{ key, state string }

// key names the row across rebuilds: an inbox entry by its id (a
// workspace can list a session and a proposal), a board row by its ref.
func (it item) key() string {
	if it.entryID != "" {
		return it.section + "|" + it.entryID
	}
	return it.section + "|" + it.ref
}

type transcript struct {
	entries []attention.Entry
	lastSeq int64
	loaded  bool
	// open is the message or thought each speaker (a subagent's id, "" for
	// the agent) is still writing, as attention.TranscriptBuilder keeps it:
	// a running subagent's entries may come between its chunks.
	open map[string]openText
	// builds are the streaming messages' builders, by the entry's seq: a
	// chunk joins the message in constant time instead of copying its whole
	// text every time. The entry's text aliases the builder's buffer, so
	// the builders cost no memory beyond the messages themselves; the trim
	// drops the ones of the entries it lets go.
	builds map[int64]*strings.Builder
}

// openText is a speaker's message or thought entry, by seq, and the
// messageId its chunks carry.
type openText struct {
	seq   int64
	msgID string
}

// wsDetail is what a workspace whose setup failed shows besides its row.
type wsDetail struct {
	setup     string // output of the failed setup script, ANSI stripped
	setupGone bool   // its terminal is gone (terminals end with the daemon)
}

// Model is the Bubble Tea model.
type Model struct {
	dial Dialer
	exec ExecFunc
	// after is tea.Tick; tests swap it so they need not wait out timers.
	after func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
	// now is the clock for ages and times shown (time.Now; the gallery
	// pins it, so two runs draw the same screens).
	now    func() time.Time
	connMu sync.Mutex
	conn   Conn

	width, height int
	view          view
	prevView      view // where help, the options and the diff go back to
	overlayFrom   view // where the terminal picker and the subagent views go back to

	status    api.StatusResult
	inbox     []api.InboxEntry
	items     []item
	sel       int // index into items
	connected bool
	connErr   string

	// scope narrows Board, Git and Activity to one project (its id); ""
	// is every project. The Inbox is never narrowed.
	scope    string
	boardSel int // the Board's focused pane
	// boardSelRef names the workspace the Board's focus is on; the panes
	// re-sort by urgency, so the focus follows its workspace, not its index.
	boardSelRef string
	git         *gitState
	act         *activityState

	transcripts map[string]*transcript
	options     map[string]api.SessionOptionsResult // by session id: what its agent offers, current values
	commands    map[string][]acp.Command            // by session id: the agent's slash commands and skills
	// commandsAsked: sessions whose commands were asked for on selection
	// (Z's footer hint needs them), so a failing ask is not repeated.
	commandsAsked map[string]bool
	// attachments: files for the prompt in the composer (ctrl+o adds one
	// through the path line, attaching = that line is open).
	attachments []string
	attaching   bool
	// attPlan: the attachments as a daemon on another machine gets them
	// (remote.go), read when one is added; nil for a local daemon.
	attPlan []remoteAtt
	// sendHold: ↩ pressed while uploads run; the message goes when the last
	// one commits (uploads.go).
	sendHold *sendHold
	// firstPrompt: the new-workspace form created a workspace (or found the
	// one that holds the branch) and its files still have to upload; the
	// composer opens on it once it is on the board (uploads_first.go).
	firstPrompt *firstPrompt
	// retryFailed: the composer opened by firstPrompt; ↩ tries a failed
	// upload again instead of sending without the file.
	retryFailed bool
	machine     machine // where the daemon runs (board 932)
	// viaApp is the socket of the sulky app's connection when the app opened
	// this TUI ($SULKY_SOCKET with $SULKY_SSH_HOST): when it goes away, the
	// app quit and the offline text says so.
	viaApp string
	// sshHost is the SSH host that reaches a remote daemon (SULKY_SSH_HOST,
	// set by the app); "" when none is known. editorEnv is where editors
	// are looked up on this machine.
	sshHost   string
	editorEnv func() (path string, appDirs []string)
	// openURL opens a page in the browser on this machine (o on an MCP
	// server's page to open; tests never open one).
	openURL func(url string) error
	picker  *picker
	// harnesses: harness.list, for what a workspace proposal would start
	// (its agent's billing and model names); asked once one is in the inbox.
	harnesses      []api.HarnessInfo
	harnessesAsked bool
	// projectCfgs: project.config of the projects whose workspace
	// proposals name edits or auto, for the held-back line (cfgsAsked: once
	// per project).
	projectCfgs map[string]api.ProjectConfig
	cfgsAsked   map[string]bool
	subscribed  map[string]bool
	details     map[string]*wsDetail // by workspace id

	diffLines  []string
	diffFiles  []diffFile
	diffCur    int // file chosen with ]/[, -1: the one at the top line
	diffScroll int
	diffTitle  string
	diffRail   *diffRail  // the turn rail (board 921); nil: none
	diffGen    int        // the newest row of the rail asked for
	diffRef    string     // the workspace the diff is of ("": none named)
	hist       *histState // History under the diff's file list (h); nil: closed
	tl         *tlState   // the current file's Timeline in History's place (l); nil: closed
	helpScroll int        // the first line of help shown, when it is taller than the terminal
	helpFrom   view       // the view help was opened from, and goes back to

	input        textinput.Model
	ta           textarea.Model // the multi-line composer for prompts and commit messages
	composeLabel string
	// composeNote is a line above the composer: for a commit, what it will
	// take, leave out and add as trailers (a dry run).
	composeNote    string
	mode           inputMode
	inputTarget    item
	confirmText    string
	confirmFn      func() tea.Cmd // nil with confirmLines: a refusal any key closes
	confirmLines   []string       // above the question (w's dry run)
	confirmYesOnly bool           // enter cancels: set through onlyY
	confirmFoot    string         // under the question: its keys, always (confirmFootOf)
	// confirmAlt: a second answer to the question, F ("all 3 (--force)" for
	// the marked workspaces); confirmAltText is what the question says
	// after [y/N].
	confirmAlt     func() tea.Cmd
	confirmAltText string
	flash          string
	flashErr       bool
	flashBusy      bool            // the flash is dim, with no mark: what is under way, or why a key did nothing
	flashPlain     string          // the busy flash's tail drawn plain (o's host path); ignored once the flash no longer ends in it
	fetching       map[string]bool // projects with a project.fetch in flight
	openingPR      map[string]bool // workspace refs with a workspace.pr in flight
	flashAt        time.Time
	refreshQueue   bool
	selectRef      string // select this board row once it appears (a new workspace)

	folded map[string]bool // project id (or group:<name>) → folded in Projects
	// plannerOpen: the planners whose group line in Needs you is open
	// (folded is the default); it lives as long as the TUI runs.
	plannerOpen map[string]bool
	kept        string                          // key of the row the right pane shows while a planner's line is selected
	pending     *pendingLayout                  // the layout asked for that the status does not show yet
	usage       api.AccountUsageResult          // account.usage
	subagents   map[string][]attention.Subagent // by session id, in order
	history     map[string]*history             // by session id: the runs before it
	turns       map[string]*turnFacts           // by session id: its finished turns (direct and main workspaces)
	editLines   map[string]*editLines           // by session id: the lines its edits changed
	form        *newForm
	formGen     int // the newest preview asked for, across forms
	terms       *termPicker
	subs        *subList
	focus       *subFocus
	rew         *rewindPick
	qf          *questionForm // viewQuestion
	outl        *outlinePick
	tasks       *tasksPick // viewTasks
	// subTimeline: the subagent list shows the turn over time (t); the
	// choice stays while sulky ui runs.
	subTimeline bool

	archived   map[string]*archList           // by project id: its archived workspaces
	archOpen   map[string]bool                // project id → its archived line unfolded
	marks      map[string]bool                // M: workspace refs marked in Projects (w archives them) and archMarkPrefix+id of archived rows (D purges them)
	archMarked map[string]store.Workspace     // the archived workspaces marked, by id: a reload that no longer lists a row keeps what D shows
	archPanes  map[string]*archPane           // by archived workspace id
	selectArch string                         // select this archived row once it appears
	restore    *restoreState                  // R's confirm
	prune      *pruneState                    // the Prune screen (W)
	plan       *planPager                     // i: the plan being read
	walk       *toolWalk                      // O: the cursor on the pane's tool calls
	toolOuts   map[string]map[string]*toolOut // by session id, then tool call id: the outputs read with O
	folds      map[string]map[string]bool     // by session id, then fold id: the command runs opened with O
	// editor is what config.editor said at the last snapshot; nil while
	// unknown (an older daemon), when o still hands over to `sulky ws open`.
	editor *api.EditorConfig
}

// history are the workspace's runs before a session, oldest first.
// complete: nothing older is left to show (a fork's source, which the
// fork's transcript starts with, does not count).
type history struct {
	runs     []histRun
	complete bool
	loading  bool
	// sources are the runs forks were made from, by the fork's session
	// id: skipped as runs, named in the fork's divider.
	sources map[string]store.Session
	// restored are the archived workspaces the runs reach (the workspace
	// was restored from them), by id: their runs end at a "restored from
	// archive" divider.
	restored map[string]store.Workspace
}

// histRun is an earlier run: its session and the end of its transcript
// (cut: its start is not loaded).
type histRun struct {
	sess    store.Session
	entries []attention.Entry
	cut     bool
}

// source is the run s was forked from, when it was loaded.
func (h *history) source(s store.Session) *store.Session {
	if src, ok := h.sources[s.ID]; ok && s.ForkedFrom != "" {
		return &src
	}
	return nil
}

// turnFacts are what the TUI uses of session.context_history: the turns
// whose end snapshot holds another workspace's edits too.
type turnFacts struct {
	shared  map[int64]bool
	loading bool
}

// New creates the model.
func New(dial Dialer, execFn ExecFunc, opts ...Option) *Model {
	ti := newInput()
	ti.CharLimit = 4000
	m := &Model{
		dial: dial, exec: execFn, after: tea.Tick, now: time.Now, input: ti, ta: newComposer(),
		transcripts: map[string]*transcript{}, subscribed: map[string]bool{}, details: map[string]*wsDetail{},
		options:       map[string]api.SessionOptionsResult{},
		commands:      map[string][]acp.Command{},
		commandsAsked: map[string]bool{},
		folded:        map[string]bool{}, plannerOpen: map[string]bool{}, subagents: map[string][]attention.Subagent{}, history: map[string]*history{},
		turns:    map[string]*turnFacts{},
		archived: map[string]*archList{}, archOpen: map[string]bool{}, marks: map[string]bool{}, archMarked: map[string]store.Workspace{}, archPanes: map[string]*archPane{}, editLines: map[string]*editLines{},
		machine:   machine{localID: localID},
		editorEnv: func() (string, []string) { return editor.LocalPath(), editor.AppDirs() },
		openURL:   openBrowser,
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// ---- messages ----

type connectedMsg struct{ conn Conn }
type disconnectedMsg struct{ err error }
type snapshotMsg struct {
	status api.StatusResult
	inbox  []api.InboxEntry
	usage  api.AccountUsageResult
	editor *api.EditorConfig // nil: a daemon that does not know config.editor
}
type transcriptMsg struct {
	sessionID string
	entries   []attention.Entry
	lastSeq   int64
	options   *api.SessionOptionsResult // nil for a session that does not run
	subagents []attention.Subagent
}

// subscribeFailedMsg: a session's subscribe failed, so the pane keeps no
// live events; Update drops the mark and the next rebuild subscribes again.
type subscribeFailedMsg struct{ id string }
type eventMsg struct{ e api.Event }
type refreshMsg struct{}
type tickMsg struct{}
type flashMsg struct {
	text string
	err  bool
}
type detailMsg struct {
	wsID   string
	detail *wsDetail
}
type diffMsg struct {
	title string
	ref   string // the workspace (an archived one's id)
	diffs []workspace.RepoDiff
	turns turnNames // which turns of the current run wrote each hunk
	head  string    // what each repo compares ("": its base and branch)
	rail  *diffRail // d: the turn rail (nil: none)
	// step: a row of the rail chosen with t/T, the gen-th; err: its diff
	// could not be had.
	step bool
	gen  int
	err  string
}

// ---- init / commands ----

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.connect(), m.tick())
}

func (m *Model) tick() tea.Cmd {
	return m.after(5*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) connect() tea.Cmd {
	dial := m.dial
	return func() tea.Msg {
		c, err := dial()
		if err != nil {
			return disconnectedMsg{err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.Call(ctx, api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
			c.Close()
			return disconnectedMsg{err}
		}
		return connectedMsg{c}
	}
}

func waitEvent(c Conn) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-c.Events()
		if !ok {
			return disconnectedMsg{fmt.Errorf("daemon connection closed")}
		}
		return eventMsg{e}
	}
}

func (m *Model) call(method string, params, result any) error {
	m.connMu.Lock()
	c := m.conn
	m.connMu.Unlock()
	if c == nil {
		return fmt.Errorf("not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, result)
}

func (m *Model) setConn(c Conn) {
	m.connMu.Lock()
	old := m.conn
	m.conn = c
	m.connMu.Unlock()
	if old != nil && old != c {
		old.Close()
	}
}

func (m *Model) fetchSnapshot() tea.Cmd {
	return func() tea.Msg {
		var st api.StatusResult
		if err := m.call(api.MStatus, nil, &st); err != nil {
			return flashMsg{"status: " + err.Error(), true}
		}
		var ib api.InboxResult
		if err := m.call(api.MInboxList, api.InboxListParams{All: true}, &ib); err != nil {
			return flashMsg{"inbox: " + err.Error(), true}
		}
		var u api.AccountUsageResult
		_ = m.call(api.MAccountUsage, nil, &u) // a daemon without plan windows: no usage in the footer
		// The editor "o" opens is resolved by the daemon, which remembers
		// what it found for a few seconds, so asking with every snapshot
		// costs a few stats at most.
		var ed *api.EditorConfig
		var ec api.EditorConfig
		if m.call(api.MConfigEditor, nil, &ec) == nil && len(ec.Known) > 0 {
			ed = &ec
		}
		return snapshotMsg{st, waiting(ib.Entries), u, ed}
	}
}

func (m *Model) loadTranscript(sessionID string) tea.Cmd {
	if sessionID == "" {
		return nil
	}
	if t, ok := m.transcripts[sessionID]; ok && t.loaded {
		return nil
	}
	m.transcripts[sessionID] = &transcript{} // mark as loading
	subscribe := !m.subscribed[sessionID]
	m.subscribed[sessionID] = true
	return func() tea.Msg {
		if subscribe {
			if err := m.call(api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + sessionID}}, nil); err != nil {
				// Without the subscribe the pane would keep no live
				// events: report it so Update drops the mark and the
				// next rebuild subscribes again.
				return subscribeFailedMsg{id: sessionID}
			}
		}
		var res api.SessionTranscriptResult
		if err := m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: sessionID}, Limit: 300}, &res); err != nil {
			return flashMsg{"transcript: " + err.Error(), true}
		}
		msg := transcriptMsg{sessionID: sessionID, entries: res.Entries, lastSeq: res.LastSeq}
		var opts api.SessionOptionsResult
		if m.call(api.MSessionOptions, api.Target{Session: sessionID}, &opts) == nil {
			msg.options = &opts
		}
		var subs api.SessionSubagentsResult
		if m.call(api.MSessionSubagents, api.Target{Session: sessionID}, &subs) == nil {
			msg.subagents = subs.Subagents
		}
		return msg
	}
}

type historyMsg struct {
	key  string // historyKey
	hist *history
}

// maxEarlierRuns is how many runs before the current one a pane loads.
const maxEarlierRuns = 2

// historySessions is how many sessions before the current one a pane asks
// for: the earlier runs, the fork sources among them, one to tell whether
// anything is left.
const historySessions = 4*maxEarlierRuns + 1

// historyKey is what a pane's earlier runs are cached under: its session,
// or – for a workspace restored from the archive before any agent ran in
// it – the workspace, so that its first session loads them anew (then as
// the runs before it). "": the pane has no earlier runs to load.
func historyKey(it item) string {
	switch {
	case it.header || it.archHead || it.archived || it.setup:
		return ""
	case it.session != nil:
		return it.session.ID
	case it.ws.RestoredFrom != "":
		return "ws:" + it.wsID
	}
	return ""
}

// loadHistory fetches the runs of a workspace before its current session,
// for the dividers between them: at most two, their last entries. As in
// the app, a fork's source is not loaded as a run of its own – the fork's
// transcript starts with the source's, copied, and a fork of a fork with
// its source's source too – but named in the fork's divider, and the runs
// before and between the sources go on. A restored workspace without a
// session gets the last runs of the archived ones it came from.
func (m *Model) loadHistory(it item) tea.Cmd {
	hk := historyKey(it)
	if hk == "" || m.history[hk] != nil {
		return nil
	}
	m.history[hk] = &history{loading: true}
	ref := it.ref
	var cur *store.Session
	before := int64(0) // without a session: from the newest
	if it.session != nil {
		c := *it.session
		cur, before = &c, c.CreatedAt
	}
	return func() tea.Msg {
		failed := historyMsg{hk, &history{}}
		var res api.WorkspaceSessionsResult
		if err := m.call(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: ref, Before: before, Limit: historySessions}, &res); err != nil {
			return failed
		}
		var older []store.Session // newest first
		byID := map[string]store.Session{}
		for _, o := range res.Sessions {
			if cur == nil || (o.ID != cur.ID && o.CreatedAt <= cur.CreatedAt) {
				older = append(older, o)
				byID[o.ID] = o
			}
		}
		h := &history{sources: map[string]store.Session{}, restored: map[string]store.Workspace{}}
		for _, w := range res.RestoredFrom {
			h.restored[w.ID] = w
		}
		// copied holds the runs some shown transcript already starts with:
		// the source of the current run or of a run shown, and theirs.
		copied := map[string]bool{}
		shown := func(s store.Session) {
			if s.ForkedFrom != "" {
				copied[s.ForkedFrom] = true
				if src, ok := byID[s.ForkedFrom]; ok {
					h.sources[s.ID] = src
				}
			}
		}
		if cur != nil {
			shown(*cur)
		}
		i := 0
		var runs []histRun // newest first
		for ; i < len(older); i++ {
			prev := older[i]
			if copied[prev.ID] {
				shown(prev)
				continue
			}
			if len(runs) == maxEarlierRuns {
				break
			}
			var tr api.SessionTranscriptResult
			if err := m.call(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: prev.ID}, Limit: 150}, &tr); err != nil {
				return failed
			}
			runs = append(runs, histRun{sess: prev, entries: tr.Entries, cut: tr.More})
			shown(prev)
		}
		h.complete = i >= len(older) && !res.More
		slices.Reverse(runs)
		h.runs = runs
		return historyMsg{hk, h}
	}
}

type turnsMsg struct {
	sessionID string
	shared    map[int64]bool
	err       error
}

// turnsReloadMsg asks for a session's turns again after a turn ended (the
// daemon records the turn and its snapshot right after).
type turnsReloadMsg struct{ sessionID string }

// turnsLate is the second look at a session's turns after one ended: an
// end snapshot runs git over the whole working tree and may take seconds.
const turnsLate = 5 * time.Second

// loadTurns fetches which turns of a session were taken while another
// workspace worked in the same folder (Turn.shared), for the note under
// them. Only main and direct workspaces share a folder.
func (m *Model) loadTurns(it item) tea.Cmd {
	s := it.session
	if s == nil || it.ws.Kind == store.KindWorktree || m.turns[s.ID] != nil {
		return nil
	}
	m.turns[s.ID] = &turnFacts{loading: true}
	sid := s.ID
	return func() tea.Msg {
		var res api.SessionContextHistoryResult
		if err := m.call(api.MSessionContextHistory, api.Target{Session: sid}, &res); err != nil {
			return turnsMsg{sessionID: sid, err: err}
		}
		shared := map[int64]bool{}
		for _, t := range res.Turns {
			if t.Shared {
				shared[t.Seq] = true
			}
		}
		return turnsMsg{sessionID: sid, shared: shared}
	}
}

func (m *Model) loadDetail(it item) tea.Cmd {
	if it.wsID == "" {
		return nil
	}
	ref, wsID, failed := it.ref, it.wsID, it.ws.State == store.WSError
	return func() tea.Msg {
		d := &wsDetail{}
		var terms []terminal.Info
		_ = m.call(api.MTerminalList, api.WorkspaceRef{Workspace: ref}, &terms)
		if failed {
			d.setupGone = true
			for _, t := range terms {
				if t.Name == "setup" {
					var out api.TerminalReadResult
					if m.call(api.MTerminalRead, api.TerminalID{ID: t.ID}, &out) == nil {
						d.setup, d.setupGone = ansi.Strip(string(out.Output)), false
					}
				}
			}
		}
		return detailMsg{wsID, d}
	}
}

func (m *Model) action(okText string, method string, params any) tea.Cmd {
	return func() tea.Msg {
		if err := m.call(method, params, nil); err != nil {
			return flashMsg{err.Error(), true}
		}
		return flashMsg{okText, false}
	}
}

// ---- update ----

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(tea.KeyPressMsg); ok {
		if m.mode == inputNone {
			m.flash = "" // read; the next key brings the footer keys back
		}
		if m.mode != inputNone {
			return m.updateInput(msg)
		}
		return m.updateKey(msg)
	}
	if msg, ok := msg.(tea.PasteMsg); ok {
		return m.paste(msg)
	}
	// Each group handles its own message types; no type is in two.
	for _, update := range []func(tea.Msg) (tea.Cmd, bool){m.updateConn, m.updateSession, m.updateWorkspace, m.updateFlash, m.updateProposals, m.updateProject, m.updateViews, m.updateArchive, m.updatePrune, m.updateHistory, m.updateTimeline, m.updateMachine, m.updateUploads} {
		if cmd, ok := update(msg); ok {
			return m, cmd
		}
	}
	return m, nil
}

// updateConn handles the window, the connection, snapshots and the event
// stream.
func (m *Model) updateConn(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.width <= 0 || m.height <= 0 { // terminal reports no size
			m.width, m.height = 100, 30
		}
		m.input.SetWidth(max(20, msg.Width-20))
		m.resizeComposer()
		return nil, true

	case connectedMsg:
		m.setConn(msg.conn)
		m.connected, m.connErr = true, ""
		m.subscribed = map[string]bool{}
		m.turns = map[string]*turnFacts{}
		m.editLines = map[string]*editLines{}
		for _, l := range m.archived { // ask again: archived or restored while away
			l.sig = ""
		}
		for id, t := range m.transcripts { // reload after reconnect
			if t.loaded {
				delete(m.transcripts, id)
			}
		}
		return tea.Batch(waitEvent(m.conn), m.fetchSnapshot(), m.checkMachine()), true

	case disconnectedMsg:
		m.connected = false
		if msg.err != nil {
			m.connErr = msg.err.Error()
		}
		m.setConn(nil)
		return m.after(2*time.Second, func(time.Time) tea.Msg { return reconnectMsg{} }), true

	case reconnectMsg:
		return m.connect(), true

	case snapshotMsg:
		m.status, m.inbox, m.usage, m.editor = msg.status, msg.inbox, msg.usage, msg.editor
		m.settleLayout()
		m.rebuild()
		return tea.Batch(m.afterSelection(), m.harnessesFor(), m.projectCfgsFor(), m.refreshArchived(), m.openFirstPrompt()), true

	case eventMsg:
		return m.onEvent(msg), true

	case refreshMsg:
		m.refreshQueue = false
		return m.fetchSnapshot(), true

	case tickMsg:
		return m.tick(), true // re-render "since" columns

	case probeMsg:
		msg.ch <- m.render()
		return nil, true

	case execDoneMsg:
		if msg.err != nil {
			return func() tea.Msg { return flashMsg{msg.err.Error(), true} }, true
		}
		return tea.Batch(m.fetchSnapshot(), m.loadTerms("", "")), true
	}
	return nil, false
}

// decodeData decodes an event's payload into T: the payload arrives as
// the daemon's JSON became it (a map of values over the wire, a struct in
// tests), so it goes through JSON once more. false: the data is not T.
func decodeData[T any](data any) (T, bool) {
	var v T
	b, err := json.Marshal(data)
	if err != nil {
		return v, false
	}
	if json.Unmarshal(b, &v) != nil {
		return v, false
	}
	return v, true
}

// onEvent applies one event from the daemon's bus.
func (m *Model) onEvent(msg eventMsg) tea.Cmd {
	var cmds []tea.Cmd
	if m.conn != nil {
		cmds = append(cmds, waitEvent(m.conn))
	}
	if c := m.viewOnEvent(msg.e); c != nil {
		cmds = append(cmds, c)
	}
	if msg.e.Type == bus.WorkspaceChanged {
		if w, ok := decodeData[store.Workspace](msg.e.Data); ok && w.ArchivedAt != 0 {
			if l := m.archived[w.ProjectID]; l != nil && !l.loading {
				cmds = append(cmds, m.loadArchived(w.ProjectID, 0, l.sig))
			}
		}
	}
	if msg.e.Type == bus.Resync {
		// The daemon dropped events for us: transcripts may have gaps.
		for id, t := range m.transcripts {
			if t.loaded {
				t.loaded = false
				cmds = append(cmds, m.loadTranscript(id))
			}
		}
	}
	if msg.e.Type == bus.SessionCommandsChanged {
		if v, ok := decodeData[api.SessionCommandsResult](msg.e.Data); ok && v.SessionID != "" {
			m.commands[v.SessionID] = v.Commands
		}
	}
	if msg.e.Type == bus.SessionOptionsChanged {
		if v, ok := decodeData[api.SessionOptionsResult](msg.e.Data); ok && v.SessionID != "" {
			m.options[v.SessionID] = v
		}
	}
	if msg.e.Type == bus.SessionSubagent {
		if a, ok := decodeData[attention.Subagent](msg.e.Data); ok && a.ID != "" {
			m.noteSubagent(msg.e.SessionID, a)
			if f := m.focus; f != nil && f.agent.ID == a.ID && f.sessionID == msg.e.SessionID {
				a.Prompt, a.Report = cmp.Or(a.Prompt, f.agent.Prompt), cmp.Or(a.Report, f.agent.Report)
				f.agent = a
			}
		}
		return tea.Batch(cmds...)
	}
	if msg.e.Type == bus.SessionEvent {
		kind := m.applySessionEvent(msg.e)
		if cmd := m.outlineOnEvent(msg.e, kind); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if cmd := m.toolEvent(msg.e); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if kind == "tool_failed" { // a failed command's card opens by itself while its turn runs
			cmds = append(cmds, m.autoFetch(msg.e.SessionID))
		}
		t := m.turns[msg.e.SessionID]
		if kind == attention.KindTurnEnd && ((t != nil && !t.loading) || m.editLines[msg.e.SessionID] != nil) {
			// The turn's row and its end snapshot (which says whether
			// the folder was shared, and names the turn the edits' line
			// counts come from) land on their own, after the event and
			// with no event of their own: ask after a second, and once
			// more when a slow snapshot will be done.
			sid := msg.e.SessionID
			reload := func(time.Time) tea.Msg { return turnsReloadMsg{sid} }
			cmds = append(cmds, m.after(time.Second, reload), m.after(turnsLate, reload))
		}
		if f := m.focus; f != nil && f.sessionID == msg.e.SessionID && !f.reloading {
			// The subagent's own transcript is the daemon's filter:
			// fetch it again, once per burst of events.
			f.reloading = true
			cmds = append(cmds, m.after(150*time.Millisecond, func(time.Time) tea.Msg { return subReloadMsg{} }))
		}
	} else if cmd := m.outlineOnEvent(msg.e, ""); cmd != nil {
		cmds = append(cmds, cmd)
		if !m.refreshQueue {
			m.refreshQueue = true
			cmds = append(cmds, m.after(150*time.Millisecond, func(time.Time) tea.Msg { return refreshMsg{} }))
		}
	} else if !m.refreshQueue {
		m.refreshQueue = true
		cmds = append(cmds, m.after(150*time.Millisecond, func(time.Time) tea.Msg { return refreshMsg{} }))
	}
	return tea.Batch(cmds...)
}

// updateSession handles what was loaded for one session: history, turns,
// transcripts, subagents, options and commands.
func (m *Model) updateSession(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case historyMsg:
		m.history[msg.key] = msg.hist
		return nil, true

	case turnsMsg:
		// A daemon without the method: no notes (an empty set keeps it
		// from asking again).
		m.turns[msg.sessionID] = &turnFacts{shared: msg.shared}
		return nil, true

	case turnsReloadMsg:
		edits := m.reloadEditLines(msg.sessionID)
		if t := m.turns[msg.sessionID]; t != nil && !t.loading {
			delete(m.turns, msg.sessionID)
			return tea.Batch(edits, m.afterSelection()), true
		}
		return edits, true

	case subagentsMsg:
		m.applySubagents(msg)
		return nil, true

	case subFocusMsg:
		m.applyFocus(msg)
		return nil, true

	case subReloadMsg:
		if m.focus != nil && m.focus.reloading {
			return m.loadFocus(), true
		}
		return nil, true

	case toolOutMsg:
		return m.applyToolOut(msg), true

	case toolOutReloadMsg:
		if o := m.toolOuts[msg.sid][msg.call]; o != nil {
			o.reload = false
			return m.fetchOuts(msg.sid, []string{msg.call}), true
		}
		return nil, true

	case subscribeFailedMsg:
		delete(m.subscribed, msg.id) // the next rebuild subscribes again
		return nil, true

	case transcriptMsg:
		m.applyTranscript(msg)
		auto := m.autoFetch(msg.sessionID)
		if el := m.editLines[msg.sessionID]; el != nil {
			return tea.Batch(auto, m.loadEditLines(msg.sessionID, el.ref)), true
		}
		return auto, true

	case editLinesMsg:
		return m.applyEditLines(msg), true

	case optionsMsg:
		m.options[msg.sessionID] = msg.view
		if msg.open != "" {
			m.picker = newPicker(msg.open, msg.view)
			m.prevView, m.view = m.view, viewOptions
		}
		if msg.flash != "" {
			return flash(msg.flash, false), true
		}
		return nil, true

	case confirmMsg:
		if m.mode != inputNone {
			return flash("confirmation ready – press the key again", false), true
		}
		cmd := m.confirm(msg.label, msg.verb, msg.fn)
		if msg.yesOnly {
			m.onlyY(msg.verb)
		}
		return cmd, true

	case planConfirmMsg:
		if m.mode != inputNone {
			return flash("plan ready – press i again", false), true
		}
		if m.plan != nil {
			m.plan.asked = msg.asked
		}
		cmd := m.confirm(msg.label, msg.verb, msg.fn)
		if msg.yesOnly {
			m.onlyY(msg.verb)
		}
		return cmd, true

	case planDoneMsg:
		if m.view == viewPlan {
			m.planClose()
		}
		return flash(msg.text, msg.err), true

	case questionDoneMsg:
		cmd := flash(msg.text, false)
		if m.view == viewQuestion {
			cmd = tea.Batch(m.questionClose(), cmd)
		}
		return cmd, true

	case rewindTurnsMsg:
		if r := m.rew; r != nil && r.sessionID == msg.sessionID {
			r.turns, r.beforeFirst, r.loaded = msg.turns, msg.beforeFirst, true
			if msg.err != nil {
				r.err = msg.err.Error()
			}
		}
		return nil, true

	case rewoundMsg:
		return m.applyRewound(msg), true

	case outlineMsg:
		return m.applyOutline(msg), true

	case outlineReloadMsg:
		if o := m.outl; o != nil && o.sessionID == msg.sessionID {
			return m.loadOutline(msg.sessionID, false), true
		}
		return nil, true

	case turnPagerMsg:
		m.applyTurnPager(msg)
		return nil, true

	case commandsMsg:
		m.commands[msg.sessionID] = msg.commands
		return nil, true

	case reclaimedMsg:
		delete(m.transcripts, msg.sessionID) // reload incl. the new epoch
		m.flash, m.flashErr, m.flashAt = msg.text, false, time.Now()
		return m.afterSelection(), true
	}
	return nil, false
}

func (m *Model) applySubagents(msg subagentsMsg) {
	if msg.err != nil {
		if m.subs != nil && m.subs.sessionID == msg.sessionID {
			m.subs.err = msg.err.Error()
		}
		return // the pane keeps what the transcript says
	}
	if m.subs != nil && m.subs.sessionID == msg.sessionID {
		m.subs.err = ""
	}
	m.subagents[msg.sessionID] = orderSubagents(msg.list)
}

func (m *Model) applyTranscript(msg transcriptMsg) {
	t := &transcript{entries: msg.entries, loaded: true, lastSeq: msg.lastSeq}
	// Keep live events that arrived while loading.
	if old := m.transcripts[msg.sessionID]; old != nil {
		for _, e := range old.entries {
			if e.Seq > t.lastSeq {
				appendEntry(t, e, "")
			}
		}
	}
	m.transcripts[msg.sessionID] = t
	if msg.options != nil {
		m.options[msg.sessionID] = *msg.options
	}
	if msg.subagents != nil {
		m.subagents[msg.sessionID] = orderSubagents(msg.subagents)
	}
}

// updateWorkspace handles the new-workspace form, terminals, setups,
// details, diffs and drafts.
func (m *Model) updateWorkspace(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case formConfigMsg:
		return m.applyFormConfig(msg), true

	case formPreviewMsg:
		if m.form != nil && msg.gen == m.formGen {
			m.form.preview, m.form.holder, m.form.taken = msg.lines, msg.holder, msg.taken
			m.form.manyRes = msg.many
		}
		return nil, true

	case formFailedMsg:
		if m.form != nil {
			m.form.submitting = false
			if msg.taken != "" { // another workspace took the name since the dry run
				m.form.taken = msg.taken
				return m.formNote("sulky/" + m.form.name + " is taken by an active workspace: ctrl+r, then tab uses " + msg.taken), true
			}
		}
		return flash(msg.err, true), true

	case formTickMsg:
		if m.form != nil && msg.gen == m.formGen {
			return m.formPreview(), true
		}
		return nil, true

	case startedFormMsg:
		if m.form != nil && m.mode == inputNewForm {
			m.closeForm()
		}
		m.view = viewOverview
		return tea.Batch(flash(msg.text, msg.err), m.fetchSnapshot()), true

	case firstUploadsMsg:
		if m.form != nil && m.mode == inputNewForm {
			m.closeForm()
		}
		m.firstPrompt = &firstPrompt{ref: msg.ref, d: msg.d, text: msg.text}
		m.selectRef = msg.ref
		m.view = viewOverview
		return m.fetchSnapshot(), true

	case createdMsg:
		if m.form != nil && m.mode == inputNewForm {
			m.closeForm()
		}
		m.selectRef = msg.ref
		m.view = viewOverview
		return tea.Batch(flash(msg.text, false), m.fetchSnapshot()), true

	case termsMsg:
		return m.applyTerms(msg), true

	case attachMsg:
		return m.execAttach("ws", "term", msg.ref, msg.name), true

	case commitPreviewMsg:
		if m.mode == inputCommit && m.inputTarget.ref == msg.ref {
			m.composeNote = msg.text
		}
		return nil, true

	case setupStartedMsg:
		delete(m.details, msg.wsID) // the old log is stale
		return flash(msg.text, false), true

	case detailMsg:
		m.details[msg.wsID] = msg.detail
		return nil, true

	case diffMsg:
		var closing tea.Cmd
		if !msg.step {
			closing = m.closeSidePanel() // a new diff starts without History or a Timeline
		}
		m.applyDiff(msg)
		return closing, true

	case draftFailedMsg:
		return m.reopenDraft(msg), true
	}
	return nil, false
}

// updateFlash shows a flash and lets a confirmation fade.
func (m *Model) updateFlash(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case fetchedMsg:
		delete(m.fetching, msg.project)
		return m.updateFlash(flashMsg{msg.text, msg.err})

	case prDoneMsg:
		delete(m.openingPR, msg.ref)
		return m.updateFlash(flashMsg{msg.text, msg.err})

	case arrangeMsg:
		if p := m.pending; p != nil {
			p.inFlight--
			p.until = m.now().Add(3 * time.Second)
			if msg.err != nil && p.inFlight <= 0 {
				m.pending = nil
			}
		}
		if msg.err != nil {
			// The daemon refused: its layout comes back with the next
			// snapshot, and the reason stays on the line.
			m.flash, m.flashErr, m.flashBusy, m.flashAt = msg.err.Error(), true, false, time.Now()
			return m.fetchSnapshot(), true
		}
		if msg.note != "" {
			return flash(msg.note, false), true
		}
		return nil, true

	case flashMsg:
		m.flash, m.flashErr, m.flashBusy, m.flashAt = msg.text, msg.err, false, time.Now()
		if !msg.err {
			// Errors stay until the next key; confirmations fade, so the
			// footer shows the keys again.
			at := m.flashAt
			return m.after(flashTTL, func(time.Time) tea.Msg { return flashExpireMsg{at} }), true
		}
		return nil, true

	case flashExpireMsg:
		if m.flashAt.Equal(msg.at) && !m.flashErr {
			m.flash = ""
		}
		return nil, true
	}
	return nil, false
}

type reconnectMsg struct{}
type reclaimedMsg struct{ sessionID, text string }
type flashExpireMsg struct{ at time.Time }
type setupStartedMsg struct{ wsID, text string }
type createdMsg struct{ ref, text string }

// flashTTL is how long a confirmation stays in place of the footer keys.
const flashTTL = 5 * time.Second

// decisionWords names an approval decision (the option kinds of ACP) in
// plain words.
var decisionWords = map[string]string{
	"allow_once": "allowed once", "allow_always": "always allowed",
	"reject_once": "denied", "reject_always": "always denied", "cancelled": "cancelled",
}

// decisionText turns "allow_once: Run npm test" into "allowed once: Run npm test".
func decisionText(s string) string {
	kind, rest, ok := strings.Cut(s, ": ")
	if w, known := decisionWords[kind]; ok && known {
		return w + ": " + rest
	}
	return s
}

// probeMsg lets tests read the rendered view from inside the program loop.
type probeMsg struct{ ch chan string }
type execDoneMsg struct{ err error }

// applySessionEvent adds a live event to its loaded transcript and
// returns the kind of the entry it added ("" none).
func (m *Model) applySessionEvent(e api.Event) (kind string) {
	t := m.transcripts[e.SessionID]
	if t == nil {
		return
	}
	var d supervisor.SessionEventData
	b, _ := json.Marshal(e.Data)
	_ = json.Unmarshal(b, &d)
	if d.Seq <= t.lastSeq && t.loaded {
		return
	}
	if d.Kind == attention.KindPlan {
		return applyPlanEvent(t, d)
	}
	entry := attention.Entry{Seq: d.Seq, TS: d.TS, Kind: d.Kind, ToolCallID: d.ToolCallID, Parent: d.Parent, Subagent: d.Subagent, Spawns: d.Spawns, ToolKind: d.ToolKind, Files: d.Files, ToolStatus: d.ToolStatus, Sulky: d.Sulky}
	if (d.Spawned != "" || d.Spawns != "") && d.Kind == attention.KindToolUpdate {
		for i := len(t.entries) - 1; i >= 0; i-- {
			if t.entries[i].Kind == attention.KindSubagent && t.entries[i].ToolCallID == d.ToolCallID {
				t.entries[i].Text = cmp.Or(d.Spawned, t.entries[i].Text)    // the task's description came later
				t.entries[i].Spawns = cmp.Or(d.Spawns, t.entries[i].Spawns) // so did the subagent it started
				break
			}
		}
	}
	switch d.Kind {
	case attention.KindMessage, attention.KindThought:
		entry.Text = d.Text
	case attention.KindPrompt:
		if d.Method != "session/prompt" {
			return
		}
		entry.Text, entry.Attachments, entry.From = d.Summary, d.Attachments, d.From
	case attention.KindToolUpdate:
		if len(d.Files) > 0 && d.ToolCallID != "" {
			for i := len(t.entries) - 1; i >= 0; i-- {
				if t.entries[i].ToolCallID == d.ToolCallID && t.entries[i].Kind != attention.EntryToolFailed {
					t.entries[i].Files = append(t.entries[i].Files, d.Files...) // what the edit named, for the turn's end
					break
				}
			}
		}
		if d.ToolTitle != "" && d.ToolCallID != "" {
			for i := len(t.entries) - 1; i >= 0; i-- {
				if t.entries[i].ToolCallID == d.ToolCallID && t.entries[i].Kind == attention.KindToolCall {
					t.entries[i].Text = d.ToolTitle // the call's latest title, as the daemon's transcript has it
					break
				}
			}
		}
		if d.ToolStatus != "" && d.ToolCallID != "" {
			for i := len(t.entries) - 1; i >= 0; i-- {
				if t.entries[i].ToolCallID == d.ToolCallID && t.entries[i].Kind == attention.KindToolCall {
					t.entries[i].ToolStatus = d.ToolStatus // a call in flight ends
					break
				}
			}
		}
		applyCommandFacts(t, d)
		if d.Sulky != nil && d.ToolCallID != "" {
			for i := len(t.entries) - 1; i >= 0; i-- {
				if t.entries[i].ToolCallID == d.ToolCallID && t.entries[i].Kind == attention.KindToolCall {
					// sulky's tools are worded by their state and answer.
					t.entries[i].Sulky, t.entries[i].ToolStatus = d.Sulky, cmp.Or(d.ToolStatus, t.entries[i].ToolStatus)
					break
				}
			}
		}
		if !strings.HasPrefix(d.Summary, "failed") {
			return
		}
		entry.Kind, entry.Text = "tool_failed", d.Summary
	case attention.KindSubagent:
		entry.Text = cmp.Or(d.Spawned, d.Summary)
	case attention.KindToolCall, attention.KindPermission, attention.KindDecision, attention.KindTurnEnd, attention.KindError, attention.KindSystem:
		entry.Text, entry.DecidedBy, entry.Rule = d.Summary, d.DecidedBy, d.Rule
		if d.Kind == attention.KindToolCall {
			entry.Command, entry.Cwd, entry.ExitCode, entry.StartedTS, entry.EndedTS = d.Command, d.Cwd, d.ExitCode, d.StartedTS, d.EndedTS
		}
		if d.Kind == attention.KindPermission || d.Kind == attention.KindDecision {
			// An MCP call is worded from its name and arguments, as in a
			// loaded transcript.
			entry.Text, entry.MCP = cmp.Or(d.Text, d.Summary), d.MCP
		}
	default:
		return
	}
	appendEntry(t, entry, d.MessageID)
	return entry.Kind
}

// applyPlanEvent puts a plan event's markdown on the plan entry of its turn
// (the last plan entry from seq d.Turn on), else adds one, as the daemon's
// transcript has one plan entry per turn. The event shares its seq with the
// request that carried the plan, which follows: it does not move lastSeq,
// so that request is still taken. Another plan event of the plan frames
// (no text, the checklist) adds nothing.
func applyPlanEvent(t *transcript, d supervisor.SessionEventData) string {
	if d.Text == "" {
		return ""
	}
	if d.Turn > 0 {
		for i := len(t.entries) - 1; i >= 0 && t.entries[i].Seq >= d.Turn; i-- {
			if t.entries[i].Kind == attention.KindPlan {
				t.entries[i].Text = d.Text
				return attention.KindPlan
			}
		}
	}
	if t.open != nil {
		delete(t.open, "")
	}
	t.entries = append(t.entries, attention.Entry{Seq: d.Seq, TS: d.TS, Kind: attention.KindPlan, Text: d.Text})
	return attention.KindPlan
}

// appendEntry adds a live entry; a message or thought chunk (msgID: the
// messageId it names, if any) goes on its speaker's open text, as the
// daemon's transcript joins it.
func appendEntry(t *transcript, e attention.Entry, msgID string) {
	if e.Seq > t.lastSeq {
		t.lastSeq = e.Seq
	}
	text := e.Kind == attention.KindMessage || e.Kind == attention.KindThought
	if text {
		if n := len(t.entries); n > 0 && t.entries[n-1].Kind == e.Kind && t.entries[n-1].Subagent == e.Subagent {
			joinText(t, &t.entries[n-1], e.Text)
			return
		}
		if o, ok := t.open[e.Subagent]; ok && msgID != "" && msgID == o.msgID {
			for i := len(t.entries) - 1; i >= 0 && t.entries[i].Seq >= o.seq; i-- {
				if t.entries[i].Seq == o.seq && t.entries[i].Kind == e.Kind {
					joinText(t, &t.entries[i], e.Text)
					return
				}
			}
		}
	}
	if t.open == nil {
		t.open = map[string]openText{}
	}
	if text {
		t.open[e.Subagent] = openText{seq: e.Seq, msgID: msgID}
	} else {
		delete(t.open, e.Subagent)
	}
	t.entries = append(t.entries, e)
	if len(t.entries) > 1000 {
		drop := len(t.entries) - 1000
		for _, old := range t.entries[:drop] {
			delete(t.builds, old.Seq)
		}
		t.entries = t.entries[drop:]
	}
}

// joinText adds a chunk to a message or thought entry. The entry's text is
// kept in a builder (by its seq) so a streaming message joins in constant
// time per chunk instead of copying its whole text every time: the builder
// grows amortised, and the entry's text aliases its buffer, which is never
// written again once the message is closed (a new builder per message, no
// Reset). Readers see the same text as before, one string per chunk.
func joinText(t *transcript, e *attention.Entry, chunk string) {
	b := t.builds[e.Seq]
	// A builder whose text is no longer the entry's (the entry was
	// rewritten) starts over from the entry's text; the comparison of the
	// builder's own string ends at the pointer.
	if b == nil || b.String() != e.Text {
		b = &strings.Builder{}
		b.Grow(len(e.Text) + len(chunk))
		b.WriteString(e.Text)
		if t.builds == nil {
			t.builds = map[int64]*strings.Builder{}
		}
		t.builds[e.Seq] = b
	}
	b.WriteString(chunk)
	e.Text = b.String()
}

// waiting is what the TUI's inbox lists of the whole one: what waits,
// with the agents' pull request proposals; snoozed entries and pull
// requests ready to merge stay out.
func waiting(entries []api.InboxEntry) []api.InboxEntry {
	var out []api.InboxEntry
	for _, e := range entries {
		if e.Snoozed == nil && (e.Review == nil || e.Review.Kind != api.ReviewPRReady) {
			out = append(out, e)
		}
	}
	return out
}

// isProposal is an entry that asks for a look, not for an answer: an
// agent's pull request proposal or its proposal of a new workspace. They
// stand in Review, and Needs you does not count them.
func isProposal(e api.InboxEntry) bool {
	return e.Review != nil && (e.Review.Kind == api.ReviewPRProposed || e.Review.Kind == api.ReviewWorkspaceProposed)
}

// needsYouCount is how many inbox entries wait for the person to answer.
func (m *Model) needsYouCount() int {
	return len(m.inbox) - m.reviewCount()
}

// reviewCount is how many proposals wait in Review.
func (m *Model) reviewCount() int {
	n := 0
	for _, e := range m.inbox {
		if isProposal(e) {
			n++
		}
	}
	return n
}

// proposalOf is the agent's pull request proposal for a workspace, if one
// waits.
func (m *Model) proposalOf(ref string) *api.InboxEntry {
	for i, e := range m.inbox {
		if e.Workspace == ref && e.Review != nil && e.Review.Kind == api.ReviewPRProposed {
			return &m.inbox[i]
		}
	}
	return nil
}

// rebuild recomputes the rows, keeping the selection: Needs you, Review,
// then Projects with a line per project and, unless it is folded, its
// workspaces.
func (m *Model) rebuild() {
	m.pruneMarks()
	items := m.rebuildRows()
	if m.rebuildSelection(items) {
		return // it opened a folded project and rebuilt
	}
	m.rebuildBoardFocus()
}

// rebuildRows builds the sidebar's rows: what needs you, the proposals in
// Review, then the projects.
func (m *Model) rebuildRows() []item {
	rows := map[string]api.BoardRow{}
	for _, r := range m.status.Rows {
		rows[r.Workspace.Ref()] = r
	}
	var items []item
	planners := m.plannerGroups(rows)
	var review []item
	for i := range m.inbox {
		if isProposal(m.inbox[i]) {
			review = append(review, m.inboxItem(i, rows))
			continue
		}
		if g := planners.of(i); g != nil {
			if g.index[0] != i {
				continue // it stands under the group's line
			}
			items = append(items, m.plannerItems(g, rows)...)
			continue
		}
		items = append(items, m.inboxItem(i, rows))
	}
	items = append(items, review...)
	tree, nested := treeRows(m.status.Rows)
	byProject := map[string][]api.BoardRow{}
	for _, r := range tree {
		if r.Workspace.Kind == store.KindMain && r.Session == nil {
			continue // a main nothing ran in is no row: the project line is the folder
		}
		byProject[r.Project.ID] = append(byProject[r.Project.ID], r)
	}
	project := func(p api.ProjectSummary, group string) {
		from := len(items)
		items = append(items, item{section: "board", header: true, ref: "#" + p.ID, projectID: p.ID, project: p.Name, summary: p})
		if !m.folded[p.ID] {
			for _, r := range byProject[p.ID] {
				it := m.boardItem(r)
				it.nested = nested[it.ref]
				items = append(items, it)
			}
		}
		items = append(items, m.archivedItems(p.ID, p.Name)...)
		for i := from; i < len(items); i++ {
			items[i].group = group
		}
	}
	ungrouped, groups := m.sidebar()
	for _, p := range ungrouped {
		project(p, "")
	}
	for _, g := range groups {
		items = append(items, item{section: "board", header: true, groupHead: true, ref: "##" + g.name, group: g.name})
		if m.folded[groupFoldKey(g.name)] {
			continue
		}
		for _, p := range g.projects {
			project(p, g.name)
		}
	}
	return items
}

// inboxItem is the row of m.inbox[i] in Needs you, or in Review for a
// proposal.
func (m *Model) inboxItem(i int, rows map[string]api.BoardRow) item {
	e := m.inbox[i]
	r := rows[e.Workspace]
	it := item{section: "inbox", ref: e.Workspace, projectID: e.ProjectID, project: e.ProjectName, wsID: r.Workspace.ID, session: r.Session, approvals: e.Approvals, ws: r.Workspace, conflicts: m.status.Conflicts[e.Workspace], terminals: r.Terminals, setup: e.State == attention.SetupFailed, since: e.Since, entryID: e.ID}
	if it.ws.Name == "" { // a row the status does not have (yet)
		_, it.ws.Name, _ = strings.Cut(e.Workspace, "/")
		it.ws.Name = cmp.Or(it.ws.Name, "main")
	}
	if e.Review != nil && e.Review.Kind == api.ReviewPRProposed {
		it.section, it.proposal, it.setup, it.failure = "review", e.Review, false, failureOf(&m.inbox[i])
	}
	if e.Review != nil && e.Review.Kind == api.ReviewWorkspaceProposed {
		it.section, it.wsProposal, it.setup = "review", e.Review, false
	}
	return it
}

// rebuildSelection restores the selection on the new rows; true: it rebuilt.
func (m *Model) rebuildSelection(items []item) bool {
	var prev, prevRef, prevSection, prevProject, prevGroup, prevPlanner, prevEntry string
	if m.sel >= 0 && m.sel < len(m.items) {
		p := m.items[m.sel]
		prev, prevRef, prevSection, prevProject, prevGroup = p.key(), p.ref, p.section, p.projectID, p.group
		prevPlanner, prevEntry = p.planner, p.key()
		if p.plannerHead {
			prevEntry = ""
		}
	}
	m.items = items
	m.sel = -1
	for i, it := range items {
		if it.key() == prev {
			m.sel = i
		}
	}
	if m.selectRef != "" {
		for i, it := range items {
			if it.section == "board" && it.ref == m.selectRef {
				m.sel, m.selectRef = i, ""
			}
		}
		for _, r := range m.status.Rows {
			if id := r.Project.ID; m.selectRef != "" && r.Workspace.Ref() == m.selectRef && (m.folded[id] || m.folded[groupFoldKey(m.groupOfProject(id))]) {
				m.unfoldProject(id) // folded away: open its project and its group
				m.rebuild()
				return true
			}
		}
	}
	if m.selectArch != "" {
		if i, ok := m.archivedItem(m.selectArch); ok {
			m.sel, m.selectArch = i, ""
		}
	}
	if m.sel < 0 && prevPlanner != "" && prevEntry != "" && slices.ContainsFunc(m.inbox, func(e api.InboxEntry) bool { return "inbox|"+cmp.Or(e.ID, e.Workspace) == prevEntry }) {
		// Folded away: its group's line keeps the selection.
		for i, it := range items {
			if it.plannerHead && it.planner == prevPlanner {
				m.sel = i
			}
		}
	}
	if m.sel < 0 && (prevSection == "inbox" || prevSection == "review") {
		// The selected entry left the inbox (answered, reclaimed, handed
		// off, decided by a policy): stay with the workspace, so the next
		// key never acts on an entry that slid under the cursor.
		for i, it := range items {
			if it.section == "board" && it.ref == prevRef && !it.header {
				m.sel = i
			}
		}
	}
	if m.sel < 0 && prevProject != "" {
		// Folded away: the project's line keeps the selection.
		for i, it := range items {
			if it.header && it.projectID == prevProject {
				m.sel = i
			}
		}
	}
	if m.sel < 0 && prevGroup != "" {
		// Its group folded: the group's header keeps the selection.
		for i, it := range items {
			if it.groupHead && it.group == prevGroup {
				m.sel = i
			}
		}
	}
	if m.sel < 0 {
		m.sel = m.firstSelectable(0, 1)
	}
	if m.sel < 0 && len(items) > 0 {
		m.sel = 0 // every project folded, nothing waits: a project's line
	}
	if m.sel >= 0 && m.sel < len(items) && !items[m.sel].header {
		m.kept = items[m.sel].key()
	}
	return false
}

// rebuildBoardFocus keeps the Board's focused pane on its workspace.
func (m *Model) rebuildBoardFocus() {
	// The Board's focus follows its workspace across re-sorts: boardSelRef
	// names the pane the person focused, so a snapshot that re-orders the
	// panes keeps boardSel on that workspace instead of sliding to another.
	its := m.boardItems()
	if m.boardSelRef != "" {
		if i := slices.IndexFunc(its, func(it item) bool { return it.ref == m.boardSelRef }); i >= 0 && i < 4 {
			m.boardSel = i
		}
	}
	if n := min(len(its), 4); m.boardSel >= n {
		m.boardSel = max(0, n-1)
	}
	// When the focused workspace fell away or off the shown panes, the
	// clamp above moved boardSel; the ref follows the pane now focused.
	if m.boardSelRef != "" && len(its) > 0 && m.boardSel < len(its) && its[m.boardSel].ref != m.boardSelRef {
		m.boardSelRef = its[m.boardSel].ref
	}
}

// treeRows puts each workspace an agent started directly under the
// workspace that started it, one level deep, as the app's tree does; the
// board's order holds among the siblings and everywhere else. nested
// marks the rows under a planner. A started workspace whose planner is not
// listed (archived) stays where it is, with its ↳ line.
func treeRows(rows []api.BoardRow) (out []api.BoardRow, nested map[string]bool) {
	byRef := map[string]api.BoardRow{}
	for _, r := range rows {
		byRef[r.Workspace.Ref()] = r
	}
	parent := func(r api.BoardRow) string {
		p := r.Workspace.SpawnedByWorkspace
		up, ok := byRef[p]
		if p == "" || p == r.Workspace.Ref() || !ok || up.Project.ID != r.Project.ID {
			return ""
		}
		if g := up.Workspace.SpawnedByWorkspace; g != "" && g != p {
			if _, listed := byRef[g]; listed {
				return "" // one level only: the planner is nested itself
			}
		}
		return p
	}
	under := map[string][]api.BoardRow{}
	for _, r := range rows {
		if p := parent(r); p != "" {
			under[p] = append(under[p], r)
		}
	}
	nested = map[string]bool{}
	for _, r := range rows {
		if parent(r) != "" {
			continue
		}
		out = append(out, r)
		for _, c := range under[r.Workspace.Ref()] {
			out = append(out, c)
			nested[c.Workspace.Ref()] = true
		}
	}
	return out, nested
}

// boardItem is a workspace row of Projects.
func (m *Model) boardItem(r api.BoardRow) item {
	return item{section: "board", ref: r.Workspace.Ref(), projectID: r.Project.ID, project: r.Project.Name, wsID: r.Workspace.ID, session: r.Session, approvals: r.Approvals, ws: r.Workspace, conflicts: m.status.Conflicts[r.Workspace.Ref()], terminals: r.Terminals}
}

// selectProject selects a project's line.
func (m *Model) selectProject(id string) {
	for i, it := range m.items {
		if it.header && it.projectID == id {
			m.sel = i
			return
		}
	}
}

func (m *Model) firstSelectable(from, dir int) int {
	for i := from; i >= 0 && i < len(m.items); i += dir {
		if !m.items[i].header || m.items[i].plannerHead {
			return i
		}
	}
	return -1
}

// selectedAny is the selected row, a project's line included.
func (m *Model) selectedAny() (item, bool) {
	v := m.view
	if v == viewHelp { // what help stands over
		v = m.helpFrom
	}
	if v == viewOverview || ((v == viewDiff || v == viewOptions || v == viewPlan) && m.prevView == viewOverview) {
		if m.sel >= 0 && m.sel < len(m.items) {
			return m.items[m.sel], true
		}
		return item{}, false
	}
	return m.selected()
}

// selected returns the workspace the actions apply to.
func (m *Model) selected() (item, bool) {
	v := m.view
	if v == viewHelp {
		v = m.helpFrom
	}
	if v == viewBoard || ((v == viewDiff || v == viewPlan) && m.prevView == viewBoard) {
		its := m.boardItems()
		if m.boardSel >= 0 && m.boardSel < len(its) {
			return its[m.boardSel], true
		}
		return item{}, false
	}
	if m.sel >= 0 && m.sel < len(m.items) && !m.items[m.sel].header {
		return m.items[m.sel], true
	}
	return item{}, false
}

// boardItems are the Board's workspaces: the scope's, or every
// project's in the order of Projects; active sessions first (by urgency,
// as the inbox orders them), at most 4 shown side by side.
func (m *Model) boardItems() []item {
	var its []item
	if m.scope == "" {
		for _, r := range m.status.Rows {
			its = append(its, m.boardItem(r))
		}
	} else {
		its = m.projectItems(m.scope)
	}
	rank := func(it item) int {
		if rowState(it) == attention.SetupFailed {
			return attention.Priority[attention.SetupFailed]
		}
		if it.session == nil {
			return 100
		}
		r := attention.Priority[it.session.State]
		if it.session.EndedAt != 0 && !attention.InInbox(it.session.State) {
			r += 20
		}
		return r
	}
	sort.SliceStable(its, func(i, j int) bool { return rank(its[i]) < rank(its[j]) })
	return its
}

func (m *Model) afterSelection() tea.Cmd {
	var cmds []tea.Cmd
	var its []item
	if m.view == viewGit || m.view == viewActivity {
		return nil // they load their own
	}
	if m.view == viewBoard {
		for i, it := range m.boardItems() {
			if i < 4 {
				its = append(its, it)
			}
		}
	} else if it, ok := m.selected(); ok {
		its = append(its, it)
		m.kept = it.key()
	}
	for _, it := range its {
		if it.archived {
			cmds = append(cmds, m.loadArchPane(it.wsID, false), m.archivedRowsMore(it))
		}
		if it.session != nil && !it.setup {
			cmds = append(cmds, m.loadTranscript(it.session.ID), m.loadTurns(it), m.loadEditLines(it.session.ID, it.ref))
		}
		cmds = append(cmds, m.loadHistory(it), m.loadCommandsOnce(it.session))
		if it.ws.State == store.WSError && m.details[it.wsID] == nil {
			cmds = append(cmds, m.loadDetail(it))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) move(dir int) {
	if m.view == viewBoard {
		its := m.boardItems()
		n := min(len(its), 4)
		if n > 0 {
			m.boardSel = (m.boardSel + dir + n) % n
			m.boardSelRef = its[m.boardSel].ref
		}
		return
	}
	if i := m.sel + dir; i >= 0 && i < len(m.items) {
		m.sel = i
	}
}

func (m *Model) updateKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if m.view == viewHelp {
		return m.helpKey(key)
	}
	if m.view == viewQuestion && !(key == "?" && m.qf != nil && !m.qf.editing) {
		return m.questionKey(k) // typing takes ? too
	}
	switch key {
	case "ctrl+c":
		return m, tea.Quit
	case "?": // from every view: help puts that view's keys first
		m.helpFrom, m.view, m.helpScroll = m.view, viewHelp, 0
		return m, nil
	}
	switch m.view {
	case viewOptions:
		return m.pickerKey(key)
	case viewTerminals:
		return m.termsKey(key)
	case viewSubagents:
		return m.subsKey(key)
	case viewSubagent:
		return m.focusKey(key)
	case viewRewind:
		return m.rewindKey(key)
	case viewOutline:
		return m.outlineKey(key)
	case viewTasks:
		return m.tasksKey(key)
	case viewPlan:
		return m.planKey(k)
	case viewPrune:
		return m.pruneKey(k)
	case viewGit, viewActivity:
		if cmd, ok := m.viewKey(key); ok {
			return m, cmd
		}
		return m, m.frameKey(key)
	}
	if mdl, cmd, handled := m.diffViewKey(k); handled {
		return mdl, cmd
	}

	if mdl, cmd, handled := m.frameViewKey(k); handled {
		return mdl, cmd
	}
	return m.sessionKey(key)
}

// diffViewKey handles the diff view's keys; false: not its view.
func (m *Model) diffViewKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.view != viewDiff {
		return m, nil, false
	}
	key := k.String()
	if m.hist != nil {
		if cmd, ok := m.historyKey(key); ok {
			return m, cmd, true
		}
	}
	if m.tl != nil {
		if cmd, ok := m.timelineKey(key); ok {
			return m, cmd, true
		}
	}
	if key != "]" && key != "[" && key != "h" && key != "l" {
		m.diffCur = -1 // scrolling: the file at the top line counts
	}
	switch key {
	case "q", "esc", "d":
		closing := m.closeSidePanel()
		m.view = m.prevView
		return m, closing, true
	case "h":
		return m, m.openHistory(), true
	case "l":
		return m, m.openTimeline(), true
	case "j", "down":
		m.diffScroll++
	case "k", "up":
		m.diffScroll--
	case "pgdown", "space", "f":
		m.diffScroll += m.height - 4
	case "pgup", "b":
		m.diffScroll -= m.height - 4
	case "g":
		m.diffScroll = 0
	case "G":
		m.diffScroll = len(m.diffLines)
	case "]", "[":
		m.jumpFile(map[string]int{"]": 1, "[": -1}[key])
		if m.hist != nil {
			return m, m.histFollowFile(), true
		}
		if m.tl != nil {
			return m, m.tlFollowFile(), true
		}
	case "t", "T":
		return m, m.stepRail(map[string]int{"t": 1, "T": -1}[key]), true
	}
	m.diffScroll = clamp(m.diffScroll, 0, max(0, len(m.diffLines)-(m.height-4)))
	return m, nil, true
}

// frameViewKey handles the keys every view but the diff shares (the
// Overview's and the Board's, and the frame keys a session falls back
// to); false: the session's own keys take it.
func (m *Model) frameViewKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := k.String()
	if m.walk != nil && (m.view == viewOverview || m.view == viewBoard) {
		if cmd, ok := m.walkKey(key); ok {
			return m, cmd, true
		}
	}
	if m.view == viewOverview {
		// D with archives marked purges them, whatever is selected.
		if key == "D" && len(m.markedArchives()) > 0 {
			return m, m.confirmPurgeMarked(), true
		}
		if it, ok := m.selectedAny(); ok && (it.archived || it.archHead) {
			if cmd, done := m.archivedKey(key, it); done {
				return m, cmd, true
			}
		}
	}
	if (key == "left" || key == "right" || key == "h" || key == "l") && m.plannerKey(key) {
		return m, m.afterSelection(), true
	}
	switch key {
	case "q":
		if m.view == viewOverview {
			return m, tea.Quit, true
		}
		return m, m.frameKey(key), true
	case "esc":
		if m.view == viewOverview && len(m.marks) > 0 {
			m.clearMarks()
			return m, nil, true
		}
		return m, m.frameKey(key), true
	case "M":
		return m, m.markKey(), true
	case "w":
		if m.view == viewOverview && len(m.marks) > 0 {
			return m, m.archiveMarked(), true
		}
	case "1", "2", "3", "4", "[", "]":
		return m, m.frameKey(key), true
	case "j", "down", "l", "right":
		m.move(1)
		return m, m.afterSelection(), true
	case "k", "up", "h", "left":
		m.move(-1)
		return m, m.afterSelection(), true
	case "tab":
		if m.view == viewOverview {
			m.jumpSection()
			return m, m.afterSelection(), true
		}
	case "space":
		if m.view == viewOverview {
			if m.plannerKey(key) {
				return m, m.afterSelection(), true
			}
			if it, ok := m.selectedAny(); ok && it.groupHead {
				return m, m.foldGroup(it.group), true
			} else if ok && it.section == "board" {
				m.folded[it.projectID] = !m.folded[it.projectID]
				if m.folded[it.projectID] {
					m.selectProject(it.projectID)
				}
				m.rebuild()
				return m, m.afterSelection(), true
			}
		}
		return m, nil, true
	case "J", "K":
		if m.view == viewOverview {
			return m, m.moveKey(map[string]int{"J": 1, "K": -1}[key]), true
		}
		return m, nil, true
	case "G":
		if m.view == viewOverview {
			return m, m.groupKey(), true
		}
		return m, nil, true
	case "W":
		if m.view == viewOverview {
			return m, m.openPrune(), true
		}
		return m, nil, true
	case "n":
		return m, m.nextWaiting(), true
	case "N":
		if ids := m.markedProjects(); m.view == viewOverview && len(ids) > 0 {
			return m, m.openFormMany(ids), true
		}
		project := ""
		if it, ok := m.selectedAny(); ok {
			project = it.projectID
		}
		return m, m.openForm(project), true
	case "enter":
		if m.view == viewOverview {
			if it, ok := m.selectedAny(); ok && it.plannerHead {
				m.setPlannerOpen(it.planner, !m.plannerOpen[plannerFoldKey(it.planner)])
				return m, m.afterSelection(), true
			}
			if it, ok := m.selectedAny(); ok && it.groupHead {
				return m, m.foldGroup(it.group), true
			} else if ok {
				prevScope := m.scope
				m.scope = it.projectID
				its := m.boardItems()
				i := slices.IndexFunc(its, func(d item) bool { return d.ref == it.ref })
				if i > 3 {
					// The Board shows the four most urgent; this one is
					// not among them: stay in the Inbox and say why.
					m.scope = prevScope
					return m, flash(wsTitle(it.ws)+" is not among the 4 most urgent – open it from the list", true), true
				}
				if i < 0 {
					i = 0 // a project's line or an archived row: the Board opens on its first pane
				}
				m.boardSel = i
				if i < len(its) {
					m.boardSelRef = its[i].ref
				}
				m.view = viewBoard
				return m, m.afterSelection(), true
			}
		}
		return m, nil, true
	case "g":
		return m, m.frameKey(key), true
	case "m":
		if m.view == viewOverview {
			if it, ok := m.selectedAny(); ok && it.header && !it.groupHead && !it.plannerHead {
				return m, m.openProjectForm(it.projectID), true
			}
		}
	}
	return m, nil, false
}

// helpKey scrolls help that is taller than the terminal; any other key,
// and any key when help fits, closes it.
func (m *Model) helpKey(key string) (tea.Model, tea.Cmd) {
	lines, rows := m.helpPage()
	last := max(0, len(lines)-rows)
	if last == 0 {
		m.view = m.helpFrom
		return m, nil
	}
	switch key {
	case "j", "down":
		m.helpScroll++
	case "k", "up":
		m.helpScroll--
	case "pgdown", "space", "f":
		m.helpScroll += rows
	case "pgup", "b":
		m.helpScroll -= rows
	case "g":
		m.helpScroll = 0
	case "G":
		m.helpScroll = last
	default:
		m.view = m.helpFrom
		return m, nil
	}
	m.helpScroll = clamp(m.helpScroll, 0, last)
	return m, nil
}

// sessionKey handles actions on the selected workspace/session.
func (m *Model) sessionKey(key string) (tea.Model, tea.Cmd) {
	if g, ok := m.selectedAny(); ok && g.groupHead && m.view == viewOverview && key == "e" {
		return m, m.renameGroupKey(g)
	}
	it, ok := m.selected()
	if !ok {
		return m, nil
	}
	if it.archived || it.archHead {
		switch key {
		case "y", "Y", "a", "A", "x", "m", "p", "Z", "e", "v", "z", "T", "L", "c", "shift+tab", "s", "H", "C", "P", "b", "u", "t", "r", "o", "w", "i", "I":
			return m, flash("archived – read only: "+hints(scopeArchived, "d", "R", "D"), true)
		}
		return m, nil
	}
	if key == "Y" {
		return m, m.startAllKey(it)
	}
	if key == "y" || key == "m" || key == "x" {
		if p, ok := m.plannerProposal(it, key); ok {
			it = p // the planner's row in Projects: its oldest proposal
		}
		if it.wsProposal != nil {
			return m, m.wsProposalKey(key, it)
		}
	}
	switch key {
	case "y":
		return m, flash("no workspace proposal here – y starts one selected in Review or on its planner's row", true)
	case "a", "A", "x":
		return m, m.decideKey(key, it)
	case "i":
		return m, m.planOpen(it)
	case "I":
		return m, m.argsOpen(it)
	case "O":
		return m, m.walkStart(it)
	case "m", "p", "Z", "e", "v", "z", "T", "L", "c", "shift+tab", "s", "H", "R":
		return m, m.agentKey(key, it)
	case "C", "P", "b", "u", "t", "r", "o", "d", "w":
		return m, m.workspaceKey(key, it)
	}
	return m, nil
}

// decideKey answers the item's first approval (a, A, x), or declines its
// proposal (x without an approval).
func (m *Model) decideKey(key string, it item) tea.Cmd {
	if p := m.proposalOf(it.ref); key == "x" && len(it.approvals) == 0 && p != nil {
		// Declining a proposal: an optional reason goes to the agent.
		if m.openingPR[it.ref] {
			return m.refuseWhileOpening(it.ref)
		}
		it.entryID, it.proposal = p.ID, p.Review
		return m.startInput(inputDecline, it, "decline – reason for the agent (optional): ")
	}
	if len(it.approvals) == 0 {
		return flash("no pending approval here", true)
	}
	if _, ok := questionOf(it); ok {
		switch key {
		case "a":
			return m.questionOpen(it)
		case "x":
			return m.questionSkip(it)
		}
		return flash("a question has no always – a answers it", true)
	}
	a := it.approvals[0]
	decision := map[string]string{"a": "allow_once", "A": "allow_always", "x": "reject_once"}[key]
	what := a.Title
	if c, ok := mcpCallOf(a); ok {
		what = c.Subject
	}
	text := decisionText(decision+": "+what) + " (" + wsTitle(it.ws) + ")"
	var decide func(confirm bool) tea.Cmd
	decide = func(confirm bool) tea.Cmd {
		return func() tea.Msg {
			err := m.call(api.MApprovalDecide, api.ApprovalDecideParams{ID: a.ID, Decision: decision, Confirm: confirm}, nil)
			if why, ok := isConfirm(err); ok && !confirm {
				// Leaving plan mode for auto: ask, then send again.
				return confirmMsg{label: why + " – go ahead?", verb: "go ahead", fn: func() tea.Cmd { return decide(true) }, yesOnly: true}
			}
			if err != nil {
				return flashMsg{err.Error(), true}
			}
			return flashMsg{text, false}
		}
	}
	return decide(false)
}

// agentKey handles the keys that act on the item's agent.
func (m *Model) agentKey(key string, it item) tea.Cmd {
	sess := it.session
	active := sess != nil && sess.EndedAt == 0
	switch key {
	case "m":
		if !active || sess.State == attention.External {
			return flash("the agent's options need a running agent – p starts it", true)
		}
		return m.loadOptions(sess.ID, it.ref)
	case "p":
		switch {
		case sess != nil && sess.State == attention.External:
			return flash("handed off to your terminal – R reclaims it first", true)
		case active:
			return m.startInput(inputPrompt, it, "")
		case it.ws.State == store.WSError && !startFailed(it.ws):
			return flash("the setup failed – u runs it again, then p writes", true)
		case it.ws.StartPending:
			return flash(pendingWords(wsTitle(it.ws)), true)
		}
		return m.startInput(inputStart, it, "")
	case "Z":
		switch {
		case sess != nil && sess.State == attention.External:
			return flash("handed off to your terminal – R reclaims it first", true)
		case !active:
			return flash("Z needs a running agent – p starts it", true)
		case busy(sess):
			return flash("Z waits until the turn ends", true)
		}
		return m.compact(sess, wsTitle(it.ws))
	case "e":
		cmd := m.startInput(inputRename, it, "rename "+wsTitle(it.ws)+" (empty: the agent's title): ")
		m.input.SetValue(it.ws.Title)
		m.input.CursorEnd()
		return cmd
	case "v":
		return m.openSubagents(it)
	case "z":
		return m.openRewind(it)
	case "T":
		return m.openOutline(it)
	case "L":
		return m.openTasks(it)
	case "c":
		if !active {
			return nil
		}
		return m.action("cancel sent", api.MSessionCancel, api.Target{Session: sess.ID})
	case "shift+tab":
		if !active || sess.State == attention.External {
			return flash("the stop needs a running agent – p starts it", true)
		}
		v, have := m.options[sess.ID]
		return m.cycleStop(sess.ID, it.ref, v, have)
	case "s":
		if sess == nil {
			return nil
		}
		title := wsTitle(it.ws)
		label, done := "stop the agent in "+title+"?", "stopped the agent in "+title
		if !active {
			label, done = "dismiss the ended run in "+title+"?", "dismissed the run in "+title
		}
		verb := "stop"
		if !active {
			verb = "dismiss"
		}
		return m.confirm(label, verb, func() tea.Cmd {
			return m.action(done, api.MSessionStop, api.Target{Session: sess.ID})
		})
	case "H":
		if sess == nil {
			return nil
		}
		return m.confirm("hand off "+wsTitle(it.ws)+" to the terminal (waits for the turn)?", "hand off", func() tea.Cmd {
			return func() tea.Msg {
				var res supervisor.HandoffResult
				if err := m.call(api.MSessionHandoff, api.Target{Session: sess.ID}, &res); err != nil {
					return flashMsg{err.Error(), true}
				}
				if res.ResumeHint == "" {
					return flashMsg{"handed off " + wsTitle(it.ws), false}
				}
				if res.Note != "" {
					return flashMsg{"handed off – " + res.ResumeHint + " – " + res.Note, true}
				}
				return flashMsg{"handed off – " + res.ResumeHint, false}
			}
		})
	case "R":
		if sess == nil || active {
			return flash("nothing to reclaim", true)
		}
		return func() tea.Msg {
			var res supervisor.ReclaimResult
			if err := m.call(api.MSessionReclaim, api.Target{Session: sess.ID}, &res); err != nil {
				return flashMsg{err.Error(), true}
			}
			return reclaimedMsg{sess.ID, "reclaimed " + wsTitle(it.ws)}
		}
	}
	return nil
}

// workspaceKey handles the keys that act on the item's workspace.
func (m *Model) workspaceKey(key string, it item) tea.Cmd {
	switch key {
	case "C":
		if !it.ws.HasGit() {
			return flash(wsTitle(it.ws)+" has no git repo: nothing to commit", true)
		}
		return tea.Batch(m.startInput(inputCommit, it, ""), m.commitPreview(it.ref))
	case "P":
		return m.pushKey(it)
	case "b":
		return m.sendBackKey(it)
	case "u":
		ref, wsID := it.ref, it.wsID
		done := "setup started again in " + wsTitle(it.ws)
		if startFailed(it.ws) { // workspace.setup only starts the held prompt again
			done = "starting the agent again in " + wsTitle(it.ws)
		}
		return func() tea.Msg {
			if err := m.call(api.MWorkspaceSetup, api.WorkspaceRef{Workspace: ref}, nil); err != nil {
				return flashMsg{err.Error(), true}
			}
			return setupStartedMsg{wsID, done}
		}
	case "t":
		return m.openTerminals(it)
	case "r":
		return m.execAttach("ws", "run", it.ref)
	case "o":
		if m.remote() {
			return m.openThere(it.ref, openWhat(it.ws))
		}
		if !m.editorAvailable() {
			return flash("no editor found – set [editor] in config.toml", true)
		}
		ref, title := it.ref, wsTitle(it.ws)
		// The daemon is asked first for the editor's name (the flash names
		// it) and for the "no editor" answer; `sulky ws open` then asks
		// again and runs the argv it gets, so how an editor is started
		// stays in the CLI and the daemon, never here.
		return func() tea.Msg {
			var res api.WorkspaceOpenResult
			if err := m.call(api.MWorkspaceOpen, api.WorkspaceRef{Workspace: ref}, &res); err != nil {
				return flashMsg{err.Error(), true}
			}
			if res.Msg != nil && len(res.Argv) == 0 {
				return flashMsg{cmp.Or(res.Note, "no editor found – set [editor] in config.toml"), true}
			}
			if m.exec == nil {
				return flashMsg{res.Target, false}
			}
			if err := m.exec("ws", "open", ref).Run(); err != nil {
				return flashMsg{err.Error(), true}
			}
			return flashMsg{"opened " + title + " in " + cmp.Or(res.Editor, "VS Code"), false}
		}
	case "d":
		return m.diffKey(it)
	case "w":
		return m.archiveKey(it)
	}
	return nil
}

// pushKey asks before pushing the workspace and opening its pull requests
// (the proposed one, when the agent proposed one).
func (m *Model) pushKey(it item) tea.Cmd {
	if !it.ws.HasGit() {
		return flash(wsTitle(it.ws)+" has no git repo: nothing to push", true)
	}
	ref, title := it.ref, wsTitle(it.ws)
	if m.openingPR[ref] {
		return m.refuseWhileOpening(ref)
	}
	var names []string
	for _, r := range it.ws.Repos {
		names = append(names, strings.TrimPrefix(r.RepoID, it.projectID+"/"))
	}
	label := "push " + title + " and open pull requests?"
	running := "pushing " + title + "…"
	if len(names) > 0 {
		label = "push " + strings.Join(names, ", ") + " of " + title + " and open pull requests?"
	}
	if p := m.proposalOf(ref); p != nil {
		// The daemon takes the proposal's title, body and draft flag.
		draft := ""
		if p.Review.Draft {
			draft = " as a draft"
		}
		label = "open the proposed pull request “" + trunc(p.Review.Title, 50) + "”" + draft + " (push " + cmp.Or(strings.Join(names, ", "), title) + ")?"
		running = "opening pull request “" + trunc(p.Review.Title, 50) + "”…"
	}
	cmd := m.confirm(label, "push", func() tea.Cmd {
		// The push and the forge call take seconds: the status line says
		// so until the answer comes, and P or x meanwhile only say so too.
		if m.openingPR == nil {
			m.openingPR = map[string]bool{}
		}
		m.openingPR[ref] = true
		m.flash, m.flashErr, m.flashBusy, m.flashAt = running, false, true, time.Now()
		return func() tea.Msg {
			var res api.WorkspacePRResult
			err := m.call(api.MWorkspacePR, api.WorkspacePRParams{Workspace: ref}, &res)
			var parts []string
			for _, p := range res.PRs {
				if p.URL != "" {
					parts = append(parts, p.URL)
				} else if p.Skipped != "" {
					parts = append(parts, strings.TrimPrefix(p.Repo, it.projectID+"/")+": "+p.Skipped)
				}
			}
			if err != nil {
				if len(parts) == 0 {
					return prDoneMsg{ref, err.Error(), true}
				}
				parts = append(parts, err.Error())
			}
			return prDoneMsg{ref, "PR: " + strings.Join(parts, "  "), err != nil}
		}
	})
	m.onlyY("push")
	return cmd
}

// prDoneMsg is workspace.pr's answer, worded for the status line.
type prDoneMsg struct {
	ref, text string
	err       bool
}

// refuseWhileOpening answers P or x on a workspace whose pull request is
// being opened. Nothing failed, so the line is dim, not red.
func (m *Model) refuseWhileOpening(ref string) tea.Cmd {
	what := "pushing"
	if m.proposalOf(ref) != nil {
		what = "opening"
	}
	m.flash, m.flashErr, m.flashBusy, m.flashAt = "already "+what+"…", false, true, time.Now()
	return nil
}

// turnNames tells a hunk's turns apart: the current run's are numbered in
// their order by the seq that ended each ("turn 3"); a turn of another run
// of the workspace is only "earlier run", since seqs count per session.
type turnNames struct {
	session string
	number  map[int64]int
}

// cleanUp is the Git view's w: a worktree workspace whose work landed is
// archived and the branch sulky made for it deleted, after a confirm (w in
// the Inbox and the Board archives any workspace: archiveKey). Like archive it
// stops an agent first; the daemon decides again under its Landed rule and
// refuses what would lose work, an open approval and a handed-off session.
func (m *Model) cleanUp(it item) tea.Cmd {
	title := wsTitle(it.ws)
	switch {
	case it.ws.Kind != store.KindWorktree:
		return flash(title+" works in the project folder: nothing to clean up", true)
	case !wsLanded(it.ws):
		return flash(title+" has work that has not landed – w cleans up once it has", true)
	}
	var branches []string
	for _, r := range it.ws.Repos {
		if r.IsWorktree && r.Branch != "" && r.CreatedBranch {
			branches = append(branches, r.Branch)
		}
	}
	label := "clean up " + title + " (" + landedText(it.ws) + "): archive it"
	if len(branches) > 0 {
		label += " and delete " + strings.Join(branches, ", ")
	}
	if agentLive(it) {
		label += ", stopping its agent"
	}
	ref := it.ref
	cmd := m.confirm(label+"?", "clean up", func() tea.Cmd {
		return func() tea.Msg {
			var res api.WorkspaceArchiveResult
			if err := m.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: ref, DeleteBranch: true, Stop: true}, &res); err != nil {
				return flashMsg{"not cleaned up: " + err.Error(), true}
			}
			text := "cleaned up " + title
			if res.Stopped != "" {
				text += " · agent stopped"
			}
			switch {
			case res.Teardown == "ok":
				text += " · teardown ok"
			case res.Teardown != "":
				text += " · teardown " + res.Teardown
			}
			return flashMsg{text, strings.HasPrefix(res.Teardown, "failed") || res.Teardown == "timed out"}
		}
	})
	m.onlyY("clean up")
	return cmd
}

// jumpFile scrolls the diff to the start of the next or previous file.
func (m *Model) jumpFile(dir int) {
	if len(m.diffFiles) == 0 {
		return
	}
	next := clamp(m.currentFile()+dir, 0, len(m.diffFiles)-1)
	m.diffCur, m.diffScroll = next, m.diffFiles[next].line
}

// currentFile is the file the diff view is on.
func (m *Model) currentFile() int {
	if m.diffCur >= 0 {
		return m.diffCur
	}
	return m.diffFileAt(m.diffScroll)
}

// diffFileAt is the file shown at diff line i (-1 above the first file).
func (m *Model) diffFileAt(i int) int {
	cur := -1
	for j, f := range m.diffFiles {
		if f.line <= i {
			cur = j
		}
	}
	return cur
}

func (m *Model) execAttach(args ...string) tea.Cmd {
	if m.exec == nil {
		return flash("terminal attach not available", true)
	}
	return tea.ExecProcess(m.exec(args...), func(err error) tea.Msg { return execDoneMsg{err} })
}

func flash(text string, isErr bool) tea.Cmd {
	return func() tea.Msg { return flashMsg{text, isErr} }
}

func (m *Model) jumpSection() {
	if m.sel < 0 || m.sel >= len(m.items) {
		return
	}
	cur := m.items[m.sel].section
	line := -1 // a project's line, when every project is folded
	for i := range m.items {
		j := (m.sel + i) % len(m.items)
		if m.items[j].section == cur {
			continue
		}
		if !m.items[j].header || m.items[j].plannerHead {
			m.sel = j
			return
		}
		if line < 0 {
			line = j
		}
	}
	if line >= 0 {
		m.sel = line
	}
}

// nextWaiting selects the next inbox entry (wrapping), also from the detail
// view. It reaches every entry of a folded planner's group: it opens the
// group and selects that entry.
func (m *Model) nextWaiting() tea.Cmd {
	type stop struct {
		at    int    // the row, or the folded group's line
		entry string // "": the row itself
	}
	var stops []stop
	for i, it := range m.items {
		switch {
		case it.section != "inbox":
		case !it.plannerHead:
			stops = append(stops, stop{at: i})
		case !m.plannerOpen[plannerFoldKey(it.planner)]:
			for _, k := range it.kids {
				stops = append(stops, stop{i, k.key})
			}
		}
	}
	if len(stops) == 0 {
		return flash("inbox empty – nothing waits for you", false)
	}
	next := stops[0]
	if m.view == viewOverview {
		onFolded := m.sel >= 0 && m.sel < len(m.items) && m.items[m.sel].plannerHead
		for _, s := range stops {
			if s.at > m.sel || (onFolded && s.at == m.sel) {
				next = s
				break
			}
		}
	}
	m.sel = next.at
	if next.entry != "" {
		m.setPlannerOpen(m.items[next.at].planner, true)
		if i := slices.IndexFunc(m.items, func(it item) bool { return it.key() == next.entry }); i >= 0 {
			m.sel = i
		}
	}
	m.view = viewOverview
	return m.afterSelection()
}

func (m *Model) startInput(mode inputMode, it item, prompt string) tea.Cmd {
	m.mode, m.inputTarget = mode, it
	m.composeNote = ""
	m.clearAttachments()
	m.attaching = false
	if m.composing() {
		m.composeLabel = composeLabel(mode, it)
		m.ta.Reset()
		m.resizeComposer()
		if mode == inputPrompt && it.session != nil {
			return tea.Batch(m.ta.Focus(), m.loadCommands(it.session.ID))
		}
		return m.ta.Focus()
	}
	m.input.Prompt = prompt
	m.input.SetWidth(max(10, m.width-lipgloss.Width(prompt)-2)) // prompt, text and cursor fit the line
	m.input.SetValue("")
	return m.input.Focus()
}

// composing reports whether the open input is the multi-line composer.
func (m *Model) composing() bool {
	return m.mode == inputPrompt || m.mode == inputStart || m.mode == inputCommit
}

func newComposer() textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = "┃ "
	ta.CharLimit = 20000
	st := textarea.DefaultStyles(darkBackground)
	st.Focused.CursorLine = st.Focused.Text
	st.Focused.Prompt = sAccent
	st.Cursor.Color = lipgloss.NoColor{} // reverse video in the text's colour
	ta.SetStyles(st)
	// Enter sends; a new line needs alt+enter (or ctrl+j), because many
	// terminals send the same code for enter and shift+enter. Where the
	// terminal tells them apart (kitty keyboard protocol or
	// modifyOtherKeys, which Bubble Tea v2 turns on), shift+enter is a new
	// line too.
	ta.KeyMap.InsertNewline = keymap.NewBinding(keymap.WithKeys("alt+enter", "ctrl+j", "shift+enter"))
	ta.SetHeight(1)
	return ta
}

// newInput is a one-line input with a plain prompt and text, focused or
// not, and its cursor in reverse video.
func newInput() textinput.Model {
	ti := textinput.New()
	st := textinput.DefaultStyles(darkBackground)
	st.Focused.Prompt, st.Focused.Text = lipgloss.NewStyle(), lipgloss.NewStyle()
	st.Blurred = st.Focused
	st.Cursor.Color = lipgloss.NoColor{}
	ti.SetStyles(st)
	return ti
}

type commitPreviewMsg struct{ ref, text string }

// commitPreview asks the daemon what a commit of ref would do, for the
// line above the commit composer.
func (m *Model) commitPreview(ref string) tea.Cmd {
	return func() tea.Msg {
		var res api.WorkspaceCommitResult
		if err := m.call(api.MWorkspaceCommitCheck, api.WorkspaceCommitParams{Workspace: ref}, &res); err != nil {
			return commitPreviewMsg{ref, "preview failed: " + err.Error()}
		}
		return commitPreviewMsg{ref, previewText(res)}
	}
}

// previewText: "4 files · leaves out .env · Assisted-by: …".
func previewText(res api.WorkspaceCommitResult) string {
	files := 0
	var left []string
	for _, c := range res.Commits {
		files += len(c.Files)
		left = append(left, c.Excluded...)
	}
	parts := []string{plural(files, "file")}
	if files == 0 {
		parts[0] = "nothing to commit"
	}
	if len(left) > 0 {
		parts = append(parts, "leaves out "+strings.Join(left, " ")+" (copy_files)")
	}
	parts = append(parts, res.Trailers...)
	return strings.Join(parts, " · ")
}

func composeLabel(mode inputMode, it item) string {
	title := wsTitle(it.ws)
	switch mode {
	case inputStart:
		if s := it.session; s != nil && s.EndedAt != 0 && s.State == attention.Error {
			return "write to " + title + " – brings the agent back"
		}
		return "write to " + title + " – starts the agent (@opencode … picks another)"
	case inputCommit:
		return "commit " + title + "  (first line is the subject)"
	}
	if it.session != nil && it.session.State == attention.AwaitingInput {
		return "answer → " + title
	}
	return "message → " + title
}

// composerMaxLines caps the composer; longer text scrolls inside it.
const composerMaxLines = 6

// resizeComposer grows the composer with its text, one to six lines.
func (m *Model) resizeComposer() {
	w := max(10, m.width-2)
	m.ta.SetWidth(w)
	lines := 0
	for _, l := range strings.Split(m.ta.Value(), "\n") {
		lines += max(1, (lipgloss.Width(l)+w-1)/w)
	}
	m.ta.SetHeight(clamp(lines, 1, composerMaxLines))
}

// confirmFootOf is the one foot line under every question: the keys that
// answer it and what they do, in one of two forms so the person never has
// to guess whether enter is enough. Only y confirms what cannot be undone
// or what lets the agent act without asking.
func confirmFootOf(verb string, yesOnly bool) string {
	if yesOnly {
		return sBold.Render("y "+verb) + sDim.Render("   esc cancel · enter does not confirm")
	}
	return sBold.Render("y/enter "+verb) + sDim.Render("   esc cancel")
}

// confirm asks a question in the footer; verb is what y (and enter) do,
// worded for the foot line.
func (m *Model) confirm(text, verb string, fn func() tea.Cmd) tea.Cmd {
	m.mode, m.confirmText, m.confirmFn, m.confirmLines = inputConfirm, text, fn, nil
	m.confirmYesOnly, m.confirmAlt, m.confirmAltText, m.confirmFoot = false, nil, "", confirmFootOf(verb, false)
	return nil
}

// confirmBlock asks with lines above the question (w's dry run); fn nil:
// a refusal, which any key closes and which has no foot.
func (m *Model) confirmBlock(lines []string, question, verb string, fn func() tea.Cmd) tea.Cmd {
	m.mode, m.confirmText, m.confirmFn, m.confirmLines = inputConfirm, question, fn, lines
	m.confirmYesOnly, m.confirmAlt, m.confirmAltText, m.confirmFoot = false, nil, "", ""
	if fn != nil {
		m.confirmFoot = confirmFootOf(verb, false)
	}
	return nil
}

// onlyY turns the question just asked into a y-only one: enter cancels and
// the foot says so.
func (m *Model) onlyY(verb string) {
	m.confirmYesOnly = true
	m.confirmFoot = confirmFootOf(verb, true)
}

type commandsMsg struct {
	sessionID string
	commands  []acp.Command
}

// loadCommands fetches a session's slash commands for completion; a session
// that is not running has none, which is no error worth showing.
func (m *Model) loadCommands(sessionID string) tea.Cmd {
	return func() tea.Msg {
		var v api.SessionCommandsResult
		if err := m.call(api.MSessionCommands, api.Target{Session: sessionID}, &v); err != nil {
			return nil
		}
		return commandsMsg{sessionID, v.Commands}
	}
}

// hasCommand reports whether the agent offers the slash command name.
func hasCommand(cmds []acp.Command, name string) bool {
	return slices.ContainsFunc(cmds, func(c acp.Command) bool { return c.Name == name })
}

// canCompact: Z would send /compact now: the agent runs, no turn does and
// it offers the command (as far as the commands are known).
func (m *Model) canCompact(s *store.Session) bool {
	return s != nil && s.EndedAt == 0 && s.State != attention.External && !busy(s) && hasCommand(m.commands[s.ID], "compact")
}

// compact is Z: the harness's /compact, sent as the composer sends a
// prompt. Compaction deletes nothing, so there is no confirm. Commands
// not known yet are asked first.
func (m *Model) compact(s *store.Session, title string) tea.Cmd {
	id := s.ID
	cmds, known := m.commands[id]
	return func() tea.Msg {
		if !known {
			var v api.SessionCommandsResult
			if err := m.call(api.MSessionCommands, api.Target{Session: id}, &v); err == nil {
				cmds = v.Commands
			}
		}
		if !hasCommand(cmds, "compact") {
			return flashMsg{"this agent offers no /compact", true}
		}
		if err := m.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: id}, Text: "/compact", AfterTurn: true}, nil); err != nil {
			return flashMsg{err.Error(), true}
		}
		return flashMsg{"compacting the context in " + title, false}
	}
}

// loadCommandsOnce asks a live session's commands the first time its row
// is shown, so the footer knows whether Z works.
func (m *Model) loadCommandsOnce(s *store.Session) tea.Cmd {
	if s == nil || s.EndedAt != 0 || s.State == attention.External {
		return nil
	}
	if _, known := m.commands[s.ID]; known || m.commandsAsked[s.ID] {
		return nil
	}
	m.commandsAsked[s.ID] = true
	return m.loadCommands(s.ID)
}

// suggestions: the commands matching a composer text that is "/" plus the
// start of a name, at most six.
func (m *Model) suggestions() []acp.Command {
	if m.mode != inputPrompt || m.inputTarget.session == nil {
		return nil
	}
	text := m.ta.Value()
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	var out []acp.Command
	for _, c := range m.commands[m.inputTarget.session.ID] {
		if strings.HasPrefix(c.Name, text[1:]) {
			out = append(out, c)
			if len(out) == 6 {
				break
			}
		}
	}
	return out
}

// attachable: the composer sends prompts that may carry files.
func (m *Model) attachable() bool { return m.mode == inputPrompt || m.mode == inputStart }

// cleanPath undoes how a terminal pastes a file dragged into it: quotes
// around it, or backslashes before spaces and other special characters
// (macOS screenshot names have spaces).
func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		return p[1 : len(p)-1]
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '\\' && i+1 < len(p) {
			i++
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

// apiAttachments turns the composer's paths into attachments for a daemon
// on this machine, which reads the files itself.
func apiAttachments(paths []string) []api.Attachment {
	var out []api.Attachment
	for _, p := range paths {
		out = append(out, api.Attachment{Path: localPath(p)})
	}
	return out
}

// localPath resolves a path as typed in the composer: ~ and relative
// paths are resolved here, where the person typed them.
func localPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, rest)
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return p
}

func (m *Model) closeInput() {
	m.mode = inputNone
	m.flash = "" // it spoke to the input; what comes next brings its own
	m.attaching = false
	m.input.Blur()
	m.ta.Blur()
}

// paste puts pasted text into the field that has the focus. Bubble Tea v2
// sends a paste as its own message, not as keys; outside a field, or at a
// confirmation, it does nothing.
func (m *Model) paste(p tea.PasteMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case m.mode == inputNone || m.mode == inputConfirm || m.sendHold != nil || (m.mode == inputRestore && (m.restore == nil || m.restore.editing == "")):
	case m.attaching || (m.mode != inputNewForm && !m.composing()):
		m.input, cmd = m.input.Update(p)
	case m.mode == inputNewForm && m.form.naming:
		cmd = m.nameEdited(branchName(m.form.name + p.Content))
	case m.mode == inputNewForm && m.form.picking:
		m.form.filter, cmd = m.form.filter.Update(p)
		m.form.bsel = min(m.form.bsel, max(0, len(m.form.visibleBranches())-1))
	default:
		m.ta.SetHeight(composerMaxLines) // as for a key: see updateInput
		m.ta, cmd = m.ta.Update(p)
		m.resizeComposer()
		if m.mode == inputNewForm {
			cmd = tea.Batch(cmd, m.formEdited())
		}
	}
	return m, cmd
}

func (m *Model) updateInput(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.mode == inputConfirm {
		m.mode = inputNone
		fn := m.confirmFn
		yesOnly, alt := m.confirmYesOnly, m.confirmAlt
		m.confirmLines, m.confirmYesOnly, m.confirmAlt, m.confirmAltText, m.confirmFoot = nil, false, nil, "", ""
		if fn == nil { // a refusal: read, closed
			return m, nil
		}
		if k.String() == "F" && alt != nil {
			return m, alt()
		}
		if k.String() == "y" || !yesOnly && k.String() == "enter" {
			return m, fn()
		}
		return m, flash("cancelled", false)
	}
	if m.mode == inputRestore {
		return m.restoreKey(k)
	}
	if m.mode == inputNewForm && !m.attaching {
		return m.formKey(k)
	}
	if m.attaching {
		switch k.String() {
		case "esc":
			m.attaching = false
			return m, m.ta.Focus()
		case "enter":
			var up tea.Cmd
			if p := cleanPath(m.input.Value()); p != "" {
				m.attachments = append(m.attachments, p)
				up = m.planAttachments()
			}
			m.attaching = false
			if m.mode == inputNewForm {
				m.focusForm()
				return m, up
			}
			return m, tea.Batch(up, m.ta.Focus())
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return m, cmd
	}
	if m.sendHold != nil { // the message waits for its uploads: only esc takes it back
		if k.String() == "esc" {
			return m, m.releaseHold()
		}
		return m, nil
	}
	switch k.String() {
	case "ctrl+o":
		if m.attachable() {
			m.attaching = true
			m.ta.Blur()
			m.input.Prompt = "attach file: "
			m.input.SetWidth(max(10, m.width-16))
			m.input.SetValue("")
			return m, m.input.Focus()
		}
	case "ctrl+x":
		if m.attachable() && len(m.attachments) > 0 {
			if m.remote() { // a file at a time: each has its own upload
				return m, m.removeLastFile()
			}
			m.attachments = nil
			return m, nil
		}
	case "tab":
		if s := m.suggestions(); len(s) > 0 {
			m.ta.SetValue("/" + s[0].Name + " ")
			m.ta.CursorEnd()
			return m, nil
		}
	case "esc":
		cmd := m.discardAttachments() // stops what uploads, deletes what committed
		m.closeInput()
		return m, cmd
	case "enter":
		if m.attachable() && m.remote() {
			retry := m.retryFailedUploads()
			if m.pendingUploads() > 0 { // sends when the last upload commits
				m.holdSend()
				return m, retry
			}
		}
		mode, it := m.mode, m.inputTarget
		paths, plan := m.attachments, m.attPlan
		var text string
		if m.composing() {
			text = strings.TrimSpace(m.ta.Value())
		} else {
			text = strings.TrimSpace(m.input.Value())
		}
		m.closeInput()
		return m, m.submit(mode, it, draft{text: text, paths: paths, plan: plan})
	}
	var cmd tea.Cmd
	if m.composing() {
		// Full height while the key is applied: a text area that is
		// still one line high scrolls on a new line and keeps the first
		// line out of view after it grows.
		m.ta.SetHeight(composerMaxLines)
		m.ta, cmd = m.ta.Update(k)
		m.resizeComposer()
		return m, cmd
	}
	m.input, cmd = m.input.Update(k)
	return m, cmd
}

// submit runs what the input was opened for.
func (m *Model) submit(mode inputMode, it item, d draft) tea.Cmd {
	text := d.text
	switch mode {
	case inputPrompt, inputStart:
		if text == "" && len(d.paths) == 0 {
			return nil
		}
		if cur, ok := m.itemByRef(it.ref); ok {
			it = cur // the agent may have started, ended or crashed meanwhile
		}
		return m.send(it, d)
	case inputRename:
		ref := it.ref
		return func() tea.Msg {
			var w store.Workspace
			if err := m.call(api.MWorkspaceRename, api.WorkspaceRenameParams{Workspace: ref, Title: text}, &w); err != nil {
				return flashMsg{err.Error(), true}
			}
			if text == "" {
				return flashMsg{"the title follows the agent's again: " + wsTitle(w), false}
			}
			return flashMsg{"renamed to " + wsTitle(w), false}
		}
	case inputGroupNew, inputGroupRename:
		return m.submitGroup(mode, it, text)
	case inputTermNew, inputTermRename:
		return m.submitTerm(mode, text)
	case inputCommit:
		if text == "" {
			return nil
		}
		ref := it.ref
		return func() tea.Msg {
			var res api.WorkspaceCommitResult
			if err := m.call(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: ref, Message: text}, &res); err != nil {
				return draftFailedMsg{ref: ref, mode: inputCommit, d: d, err: err.Error()}
			}
			var parts []string
			for _, c := range res.Commits {
				name := strings.TrimPrefix(c.Repo, it.projectID+"/")
				if c.Commit != "" {
					parts = append(parts, fmt.Sprintf("%s %s (%d files)", name, c.Commit, len(c.Files)))
				} else {
					parts = append(parts, name+": "+c.Skipped)
				}
			}
			return flashMsg{"committed: " + strings.Join(parts, ", "), false}
		}
	case inputPlanReason:
		return m.planReasonSent(it, text)
	case inputDecline:
		entry, title := it.entryID, cmp.Or(it.proposal, it.wsProposal).Title
		if it.wsProposal != nil && it.wsProposal.PlannerArchived {
			text = "" // no agent of the archived planner runs to hear it
		}
		return func() tea.Msg {
			if err := m.call(api.MInboxAcknowledge, api.InboxEntryParams{Entry: entry, Reason: text}, nil); err != nil {
				return flashMsg{err.Error(), true}
			}
			if text != "" {
				return flashMsg{"declined “" + trunc(title, 40) + "” – the agent gets your reason after its turn", false}
			}
			return flashMsg{"declined “" + trunc(title, 40) + "”", false}
		}
	}
	return nil
}

// draft is what the composer held when it was sent: it comes back if the
// send fails, so nothing typed is lost.
type draft struct {
	text  string
	paths []string    // attachments as typed
	plan  []remoteAtt // for a remote daemon: how they go, with the uploads that committed
}

// draftFailedMsg reopens the composer for ref with the draft and says why
// it did not go out.
type draftFailedMsg struct {
	ref  string
	mode inputMode // inputCommit, else the agent's state decides
	d    draft
	err  string
}

// busy reports whether a session is in a turn: a prompt then waits for
// its end.
func busy(s *store.Session) bool {
	switch s.State {
	case attention.Running, attention.Starting, attention.NeedsApproval, attention.Stalled:
		return true
	}
	return false
}

// send writes to a workspace's agent: a prompt to a live one (after the
// running turn, if one runs); to a crashed one it brings it back first, to
// an idle one it starts a new run (@opencode … picks another harness). A
// handed-off one stays locked; a first prompt held for the setup is not
// replaced.
func (m *Model) send(it item, d draft) tea.Cmd {
	s, title, ref := it.session, wsTitle(it.ws), it.ref
	atts, text := m.sendAttachments(d)
	failed := func(err string) tea.Msg { return draftFailedMsg{ref: ref, d: d, err: err} }
	switch {
	case s != nil && s.EndedAt == 0 && s.State != attention.External:
		id, ok := s.ID, "sent to "+title
		if busy(s) {
			ok = "queued for after the turn in " + title
		}
		return func() tea.Msg {
			if err := m.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: id}, Text: text, Attachments: atts, AfterTurn: true}, nil); err != nil {
				return failed(err.Error())
			}
			return flashMsg{ok, false}
		}
	case s != nil && s.State == attention.External:
		return func() tea.Msg { return failed("handed off to your terminal – R reclaims it first") }
	case it.ws.StartPending:
		return func() tea.Msg { return failed(pendingWords(title)) }
	case s != nil && s.State == attention.Error:
		id := s.ID
		return func() tea.Msg {
			var res supervisor.ReclaimResult
			if err := m.call(api.MSessionReclaim, api.Target{Session: id}, &res); err != nil {
				return failed("bringing the agent back: " + err.Error())
			}
			// The agent may still be loading its conversation: the
			// daemon holds the prompt until it can take it.
			if err := m.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: id}, Text: text, Attachments: atts, AfterTurn: true}, nil); err != nil {
				return failed("brought the agent back, but the prompt failed: " + err.Error())
			}
			return reclaimedMsg{id, "brought the agent back in " + title + " and sent your prompt"}
		}
	}
	harnessName, prompt := parseHarnessPrefix(text)
	setup := it.ws.State == store.WSSettingUp
	return func() tea.Msg {
		var s store.Session
		if err := m.call(api.MSessionStart, api.SessionStartParams{Workspace: ref, Harness: harnessName, Prompt: prompt, Attachments: atts, AfterSetup: setup}, &s); err != nil {
			return failed(err.Error())
		}
		msg := "started " + agentName(cmp.Or(s.Harness, harnessName)) + " in " + title
		if s.ID == "" {
			msg = "the agent starts in " + title + " once its setup is done"
		}
		if len(s.Warnings) > 0 {
			return flashMsg{msg + " – ! " + s.Warnings[0], true}
		}
		return flashMsg{msg, false}
	}
}

// pendingWords: a first prompt (from N) waits for the setup to end.
func pendingWords(title string) string {
	return "the first prompt of " + title + " waits for its setup – p writes once the agent runs"
}

// reopenDraft opens the composer again with a draft that did not go out.
func (m *Model) reopenDraft(msg draftFailedMsg) tea.Cmd {
	errFlash := flash(msg.err, true)
	if m.mode != inputNone {
		return errFlash // something else is open: say why, keep it
	}
	it, ok := m.itemByRef(msg.ref)
	if !ok {
		return errFlash
	}
	mode := msg.mode
	if mode == inputNone {
		mode = inputStart
		if it.session != nil && it.session.EndedAt == 0 {
			mode = inputPrompt
		}
	}
	cmd := m.startInput(mode, it, "")
	m.ta.SetValue(msg.d.text)
	m.ta.CursorEnd()
	m.attachments, m.attPlan = msg.d.paths, msg.d.plan // what uploaded stays uploaded
	up := m.planAttachments()
	m.resizeComposer()
	return tea.Batch(cmd, up, errFlash)
}

// itemByRef is the workspace ref as it stands now.
func (m *Model) itemByRef(ref string) (item, bool) {
	for _, it := range m.items {
		if it.ref == ref && !it.header && it.section == "board" {
			return it, true
		}
	}
	for _, r := range m.status.Rows {
		if r.Workspace.Ref() == ref {
			return m.boardItem(r), true
		}
	}
	return item{}, false
}

// ---- the stop ring (shift+tab) ----

// stopOrder is the ring: Plan · Ask · Edits · Auto.
var stopOrder = []string{"plan", "ask", "edits", "auto"}

// nextStop is the stop shift+tab moves to from the session's: the next
// one in the ring its harness offers, wrapping from Auto to Plan. Unlike
// the app's ⇧⇥ it does not skip a locked one (edits, auto in a project
// that asks): the daemon then wants a confirmation, and the TUI asks.
func nextStop(v api.SessionOptionsResult) (attention.Stop, bool) {
	var ring []attention.Stop
	for _, id := range stopOrder {
		for _, s := range v.Stops {
			if s.ID == id && s.Available {
				ring = append(ring, s)
			}
		}
	}
	start := -1
	for i, s := range ring {
		if s.ID == v.Stop {
			start = i
		}
	}
	for step := 1; step <= len(ring); step++ {
		if s := ring[(start+step+len(ring))%len(ring)]; s.ID != v.Stop {
			return s, true
		}
	}
	return attention.Stop{}, false
}

// cycleStop moves the session to the next stop (session.configure
// {stop}); a stop that answers requests itself in a project that asks
// needs the person's yes first. v is the session's options if loaded.
func (m *Model) cycleStop(sessionID, ref string, v api.SessionOptionsResult, have bool) tea.Cmd {
	return func() tea.Msg {
		if !have {
			if err := m.call(api.MSessionOptions, api.Target{Session: sessionID}, &v); err != nil {
				return flashMsg{err.Error(), true}
			}
		}
		next, ok := nextStop(v)
		if !ok {
			return flashMsg{"this agent has no other stop", true}
		}
		var send func(confirm bool) tea.Cmd
		send = func(confirm bool) tea.Cmd {
			return func() tea.Msg {
				var res api.SessionConfigureResult
				err := m.call(api.MSessionConfigure, api.SessionConfigureParams{Target: api.Target{Session: sessionID}, Stop: next.ID, Confirm: confirm}, &res)
				if why, ok := isConfirm(err); ok && !confirm {
					return confirmMsg{label: why + " – switch to " + next.Name + "?", verb: "switch", fn: func() tea.Cmd { return send(true) }, yesOnly: true}
				}
				if err != nil {
					return flashMsg{err.Error(), true}
				}
				text := ref + ": stop " + next.Name
				if len(res.Warnings) > 0 {
					text += " – " + strings.Join(res.Warnings, "; ")
				}
				return optionsMsg{sessionID: sessionID, view: res.Options, flash: text}
			}
		}
		return send(false)()
	}
}

// stopWord is a session's stop for rows: its name unless Ask (or none).
func stopWord(stop string) string {
	if stop == "" || stop == "ask" {
		return ""
	}
	return attention.StopNames[stop]
}

// trunc shortens s to n runes with an ellipsis.
func trunc(s string, n int) string {
	r := []rune(oneLine(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

// ---- helpers ----

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ago: "40s", "3m", "5h", "2d" before now (zero: the wall clock).
func ago(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// resets says when a rate limit ends: "resets in 23m (14:20)"; empty
// without a time.
func resets(unix int64, now time.Time) string {
	if unix == 0 {
		return ""
	}
	at := time.Unix(unix, 0)
	d := at.Sub(now)
	var in string
	switch {
	case d <= 0:
		return "should have reset at " + at.Format("15:04")
	case d < time.Minute:
		in = fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		in = fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		in = fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return "resets " + at.Format("Jan 2 15:04")
	}
	return "resets in " + in + " (" + at.Format("15:04") + ")"
}

// queued notes a prompt held back until the limit resets.
func queued(at int64) string {
	if at == 0 {
		return ""
	}
	return " · prompt queued for " + time.Unix(at, 0).Format("15:04")
}

// SelfExec returns an ExecFunc that runs this binary with arguments.
func SelfExec() ExecFunc {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return func(args ...string) *exec.Cmd { return exec.Command(exe, args...) }
}

// parseHarnessPrefix splits "@opencode fix the bug" into ("opencode", "fix the bug").
func parseHarnessPrefix(text string) (harness, prompt string) {
	if !strings.HasPrefix(text, "@") {
		return "", text
	}
	name, rest, _ := strings.Cut(text[1:], " ")
	return name, strings.TrimSpace(rest)
}

// applyCommandFacts puts the command facts of a live tool event (command,
// folder, exit status, times: cumulative, so where set they replace) on the
// entry of its call.
func applyCommandFacts(t *transcript, d supervisor.SessionEventData) {
	if d.Command == "" || d.ToolCallID == "" {
		return
	}
	for i := len(t.entries) - 1; i >= 0; i-- {
		if t.entries[i].ToolCallID == d.ToolCallID && t.entries[i].Kind == attention.KindToolCall {
			en := &t.entries[i]
			en.Command, en.Cwd, en.ExitCode = d.Command, d.Cwd, d.ExitCode
			en.StartedTS = cmp.Or(d.StartedTS, en.StartedTS)
			en.EndedTS = cmp.Or(d.EndedTS, en.EndedTS)
			return
		}
	}
}
