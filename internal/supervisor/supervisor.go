// Package supervisor starts shims, attaches to them, speaks ACP through them
// and turns the frame stream into state (via attention.Fold), index rows and
// bus events. It also recovers sessions after a daemon restart.
package supervisor

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"math"
	"net"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/service"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// Version is reported to agents as clientInfo.version.
var Version = "dev"

// Waits on a shim, each bounded so that no session can hold the daemon.
const (
	// shimWriteTimeout is the longest one write to a shim may take before
	// the daemon drops the connection and reattaches.
	shimWriteTimeout = 10 * time.Second
	// launchAttachTimeout is how long a new shim has to accept the first
	// attach; recoverAttachTimeout is the same for a session found at
	// startup, of which many are recovered at once.
	launchAttachTimeout  = 10 * time.Second
	recoverAttachTimeout = 2 * time.Second
	// abandonWait and dismissWait are how long the daemon waits for a read
	// loop to finish after it closed the connection of a session it gave up
	// or dismisses.
	abandonWait = 5 * time.Second
	dismissWait = 5 * time.Second
	// staleShimIO bounds the dial and the write when the daemon asks
	// whether a shim socket is still answered; staleShimPolls times
	// staleShimPoll is how long such a shim has to exit after being told.
	staleShimIO    = time.Second
	staleShimPolls = 30
	staleShimPoll  = 100 * time.Millisecond
)

type Supervisor struct {
	Layout      paths.Layout
	Store       *store.Store
	Bus         *bus.Bus
	Config      func() *config.Config
	ShimCommand []string // e.g. [<exe>, "shim"]; the session id is appended
	Environ     func() []string
	Log         *slog.Logger

	// Keychain holds API keys: the daemon passes its key store (nil: the
	// system keychain, for tools that run a supervisor without a daemon).
	Keychain harness.Keychain

	// HandshakeTimeout bounds initialize+session/new (npx may download).
	HandshakeTimeout time.Duration

	// BeforePrompt runs before a prompt goes out, while nothing else can
	// be sent to the session: the agent has not seen it yet, so the
	// working tree is still as the person left it. OnTurnEnd runs in the
	// session's read loop when a turn ends live (not when one is replayed),
	// so it must return quickly. The daemon takes its snapshots there.
	BeforePrompt func(wsID, sessionID string)
	OnTurnEnd    func(wsID, sessionID string, seq int64)
	// OnFilesSeen runs in the read loop, after the rows are stored, when a
	// read or edit tool call completed live: the daemon notes what the
	// files hold now. It must return quickly.
	OnFilesSeen func(wsID, sessionID string, seq int64)
	// OnWriter runs in the read loop when a tool call that can change
	// files starts or ends live (attention.Result.Writer), for the calls
	// already open when the session goes live (Late), and to forget a
	// session's open calls that will not end (Drop). It must return
	// quickly. The daemon tells which files an execute call wrote.
	OnWriter func(wsID, sessionID string, e WriterEvent)

	// Terminal reads a workspace terminal for an attachment (nil: none
	// can be attached).
	Terminal func(id string) (TerminalOutput, error)

	// GitHooks is the directory of sulky's git hooks (WriteGitHooks);
	// a harness's git runs them where its project wants trailers ("":
	// none, the repository's own hooks run as they are).
	GitHooks string

	// SystemEnds are the shutdowns and logouts the system recorded
	// (service.SystemEnds), read once before Recover: a session that ended
	// with one of them is stopped, not in error (systemend.go).
	SystemEnds []service.SystemEnd

	// ReplayIdle is how long the replay of an attach may read nothing
	// before the shim counts as gone (0: 30 s). ReplayPace slows every
	// replayed envelope down by that much: tests show a long replay that
	// moves on is waited for.
	ReplayIdle, ReplayPace time.Duration

	bootID  string
	stop    chan struct{}
	mu      sync.Mutex
	live    map[string]*liveSession
	wsLocks map[string]chan struct{} // serialise session lifecycle and archive per workspace
	// recovering: open sessions Recover has not reattached (or finalised)
	// yet; the API already serves while it runs.
	recovering map[string]bool
	closed     bool
	wg         sync.WaitGroup
}

// Init prepares internal state; call before use.
func (s *Supervisor) Init() {
	s.bootID = ids.New()[:6]
	s.live = map[string]*liveSession{}
	if s.Environ == nil {
		s.Environ = os.Environ
	}
	if s.Log == nil {
		s.Log = slog.Default()
	}
	if s.HandshakeTimeout == 0 {
		s.HandshakeTimeout = 3 * time.Minute
	}
	s.stop = make(chan struct{})
	go s.stallLoop(s.stop)
}

type liveSession struct {
	sup       *Supervisor
	id        string
	projectID string
	wsID      string
	harness   string // the harness's name in config

	conn net.Conn
	acp  *acp.Conn

	// Messages to the shim go through a queue and their own goroutine, so
	// the read loop (which answers agent requests) never waits on a write.
	outMu   sync.Mutex
	out     [][]byte
	outWake chan struct{}
	writing bool // writeLoop holds a batch it has not written yet (outMu)

	mu    sync.Mutex
	state *attention.State
	// cmds is what the frames say about the commands of execute calls,
	// folded by the read loop alone (replayed from the log on reattach,
	// like state) for the live events' command facts.
	cmds       *attention.CommandFacts
	live       bool
	liveCh     chan struct{}
	done       chan struct{}
	stalled    bool  // overlay: running but silent for longer than stalled_after
	stallSince int64 // unix ms of the last event before the silence
	handoff    bool  // harness is being terminated for a handoff
	abandoned  bool  // dropped on purpose: no reattach, no finalising on disconnect
	// prompting: a session/prompt is on its way to the shim and not yet
	// folded, so a second one (the person and a held prompt at once) is
	// refused like one during a turn.
	prompting bool
	// stopping: StopIf decided to stop the session and its terminate is
	// not queued yet; a prompt then would reach the agent before it.
	stopping bool

	// indexed is the seq up to which the store held the session's index
	// rows when it was attached (session.last_event_seq): the replay folds
	// those envelopes again but does not write their rows again.
	indexed int64
	// infoNoted, optionsNoted: a replay inside what the store had folded a
	// change of the session's info or options, written once from the fold
	// when the replay ends (writeNoted): the row and the Assisted-by file
	// hold a later state than any the replay passes. Read loop only.
	infoNoted, optionsNoted bool
	// batch is what the read loop folded and has not written yet.
	batch *storeBatch
	// envelopes counts what the read loop read: a replay that moves on is
	// alive, however long it takes (waitReplay).
	envelopes atomic.Int64
}

// status returns the effective state (fold state plus overlays). Caller holds l.mu.
func (l *liveSession) status() (string, int64) {
	st, since := l.state.Status, l.state.Since
	if l.stalled && st == attention.Running {
		return attention.Stalled, l.stallSince
	}
	if l.handoff && l.state.Ended {
		return attention.External, since
	}
	return st, since
}

// Send implements acp.Transport through the shim.
// MCP tokens in session/new, load, resume and fork are left out of the log, and
// sulky's marks for the log alone (acp.LogOnly) out of what the agent gets
// (shims of protocol 2 and later; older ones log the frame as the agent
// gets it: no tokens' secrecy, no marks).
func (l *liveSession) Send(frame []byte) error {
	m := shim.ClientMsg{Op: "send", Frame: frame}
	if logged, ok := acp.RedactSecrets(frame); ok {
		m.Logged = logged
	} else if agent, ok := acp.LogOnly(frame); ok {
		m.Frame, m.Logged = agent, frame
	}
	return l.sendMsg(m)
}

// sendMsg queues m for the shim. It is encoded without HTML escaping:
// the shim decodes a frame the same either way, passes it to the harness
// as JSON and logs it through eventlog.Append, which escapes as before,
// so events.jsonl is the same for shims of every version.
func (l *liveSession) sendMsg(m shim.ClientMsg) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil { // ends the line with '\n'
		return err
	}
	b := buf.Bytes()
	select {
	case <-l.done:
		return errors.New("connection to the shim is closed")
	default:
	}
	l.outMu.Lock()
	l.out = append(l.out, b)
	l.outMu.Unlock()
	select {
	case l.outWake <- struct{}{}:
	default:
	}
	return nil
}

// writeLoop writes queued messages in order. A write that fails or times
// out closes the connection: a half-written line must never be followed by
// another message. The read loop then ends and the session reattaches.
func (l *liveSession) writeLoop() {
	for {
		l.outMu.Lock()
		batch := l.out
		l.out = nil
		l.writing = len(batch) > 0
		l.outMu.Unlock()
		for _, b := range batch {
			_ = l.conn.SetWriteDeadline(time.Now().Add(shimWriteTimeout))
			if _, err := l.conn.Write(b); err != nil {
				l.sup.Log.Warn("write to shim failed; reconnecting", "session", l.id, "err", err)
				l.conn.Close()
				return
			}
		}
		if len(batch) > 0 {
			continue
		}
		select {
		case <-l.outWake:
		case <-l.done:
			return
		}
	}
}

// drain waits, until the deadline, for the messages queued so far to be
// written: at shutdown, so a close told to a shim whose harness exited
// reaches it instead of leaving it to linger.
func (l *liveSession) drain(until time.Time) {
	for time.Now().Before(until) {
		l.outMu.Lock()
		idle := len(l.out) == 0 && !l.writing
		l.outMu.Unlock()
		if idle {
			return
		}
		select {
		case <-l.done:
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// ---- start ----

// StartRequest describes a new session.
type StartRequest struct {
	Workspace store.Workspace
	Harness   string // empty: project default
	Model     string // empty: project default
	Mode      string // empty: project default
	Effort    string // empty: project default
	// Stop is the stop to start in (plan, ask, edits, auto). A stop sets
	// the mode, so Mode is ignored with one. The project's stop (and mode)
	// apply only when the request names neither a stop nor a mode.
	Stop   string
	Prompt string // optional first prompt
	// Attachments go with the first prompt (see promptBlocks).
	Attachments []attention.Attachment
	// From is the agent that sends the first prompt (nil: the person).
	From *attention.EntryFrom
}

// Start launches a shim + harness for a workspace and performs the ACP
// handshake. It returns once the session is ready (or the first prompt sent).
func (s *Supervisor) Start(ctx context.Context, req StartRequest) (store.Session, error) {
	ws := req.Workspace
	// Attachments are read before anything starts: a mistyped path must not
	// leave a session behind.
	atts, err := prepareAttachments(req.Attachments, s.attachEnv(ws))
	if err != nil {
		return store.Session{}, err
	}
	unlock, err := s.LockWorkspace(ctx, ws.ID)
	if err != nil {
		return store.Session{}, err
	}
	defer unlock()
	ws, err = s.Store.Workspace(ws.ID)
	if err != nil {
		return store.Session{}, err
	}
	if prev, err := s.Store.LatestSession(ws.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.Session{}, fmt.Errorf("workspace %s: latest session: %w", ws.Ref(), err) // unknown: it may run
	} else if err == nil && prev.EndedAt == 0 {
		return store.Session{}, fmt.Errorf("workspace %s already has an active session (%s, %s)", ws.Ref(), prev.ID, prev.State)
	}
	cfg := s.Config()
	proj, ok := cfg.Project[ws.ProjectID]
	if !ok {
		return store.Session{}, fmt.Errorf("project %q not in config", ws.ProjectID)
	}
	hname := cmp.Or(req.Harness, proj.Harness)
	// The project's model/mode are meant for its default harness; with
	// another harness only explicit request values apply.
	// An explicit mode or stop overrides both of the project's.
	model, mode, effort, stop := req.Model, req.Mode, req.Effort, req.Stop
	if hname == proj.Harness {
		model, effort = cmp.Or(model, proj.Model), cmp.Or(effort, proj.Effort)
		if mode == "" && stop == "" {
			mode, stop = proj.Mode, proj.Stop
		}
	}
	p, err := s.plan(ws, hname, model, mode, effort, stop)
	if err != nil {
		return store.Session{}, err
	}
	warnings := p.warnings

	id := ids.New()
	sess := store.Session{
		ID: id, WorkspaceID: ws.ID, Harness: hname, HarnessVersion: harness.Version(p.h), Model: p.model, Mode: p.mode, Effort: p.effort,
		AuthMode: p.h.Auth, Driver: "sulky", State: attention.Starting,
	}
	if err := s.Store.CreateSession(sess); err != nil {
		return sess, err
	}
	l, envWarnings, err := s.launch(id, p)
	warnings = append(warnings, envWarnings...)
	if err != nil {
		return sess, err
	}

	first := req.Prompt != "" || len(atts) > 0
	if first {
		l.markFirstPrompt(true)
	}
	hctx, cancel := context.WithTimeout(ctx, s.HandshakeTimeout)
	defer cancel()
	hsWarnings, err := s.handshake(hctx, l, ws, p)
	warnings = append(warnings, hsWarnings...)
	if err != nil {
		_ = l.sendMsg(shim.ClientMsg{Op: "terminate"})
		return sess, fmt.Errorf("handshake: %w", err)
	}
	l.recordStartWarnings(warnings)
	if first {
		// The session runs; a first prompt the agent cannot take (e.g. an
		// image for an agent without images) is a warning, so the person
		// can send it again without starting over.
		if err := s.promptPrepared(l, req.Prompt, atts, req.From, true); err != nil {
			note := "first prompt not sent: " + err.Error()
			l.recordStartWarnings([]string{note})
			l.markFirstPrompt(false)
			warnings = append(warnings, note)
		}
	}
	s.Bus.Publish(bus.Event{Type: bus.SessionStarted, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: id})
	out, err := s.Store.Session(id)
	out.Warnings = mergeWarnings(out.Warnings, warnings)
	return out, err
}

// recordStartWarnings uses the shim as the writer of the session's log.
func (l *liveSession) recordStartWarnings(warnings []string) {
	if len(warnings) == 0 {
		return
	}
	l.mu.Lock()
	protocol := l.state.ShimProtocol
	l.mu.Unlock()
	if protocol >= 3 && l.sendMsg(shim.ClientMsg{Op: "start_warnings", Warnings: warnings}) == nil {
		return
	}
	l.publishStartWarnings(warnings)
}

// markFirstPrompt has the shim log that a first prompt follows the
// handshake (follows) or no longer does, so the fold keeps the session
// starting until the prompt goes out instead of showing it waiting for a
// moment. It goes out before the handshake's requests, so the log has it
// before the agent's answer. Shims before protocol 4 cannot log it: their
// sessions wait for input between handshake and prompt, as they always did.
func (l *liveSession) markFirstPrompt(follows bool) {
	l.mu.Lock()
	protocol := l.state.ShimProtocol
	l.mu.Unlock()
	if protocol < 4 {
		return
	}
	op := "prompt_dropped"
	if follows {
		op = "prompt_follows"
	}
	_ = l.sendMsg(shim.ClientMsg{Op: op})
}

func (l *liveSession) publishStartWarnings(warnings []string) {
	for _, w := range warnings {
		l.sup.Log.Warn(w, "session", l.id)
		l.sup.Bus.Publish(bus.Event{Type: bus.Warning, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id, Data: w})
	}
}

func mergeWarnings(saved, recent []string) []string {
	for _, warning := range recent {
		if !slices.Contains(saved, warning) {
			saved = append(saved, warning)
		}
	}
	return saved
}

// CheckStart runs the preparation of a start in workspace w (of the
// project the new workspace will be in) without starting anything: an
// unknown or missing harness, or a missing API key, fails here. The
// workspace's own state does not count, since the start it checks is
// for a workspace that does not exist yet.
func (s *Supervisor) CheckStart(w store.Workspace, harnessName, model, effort string) error {
	w.State, w.StateMessage = store.WSReady, nil
	w.Repos = nil // no instruction check: its findings are warnings only
	_, err := s.plan(w, harnessName, model, "", effort, "")
	return err
}

// launchPlan is what starting a harness for a workspace needs. It is worked
// out completely before a session row is created or reopened, so a missing
// key or harness leaves no half-started session behind. Start and Reclaim
// share it, so a reclaimed session runs like a started one.
type launchPlan struct {
	ws          store.Workspace
	proj        config.Project
	hname       string
	h           config.Harness
	model, mode string
	effort      string
	stop        string            // set after session/new; then mode is empty
	env         map[string]string // ask_env and the API key, on top of the whitelist
	warnings    []string
}

func (s *Supervisor) plan(ws store.Workspace, hname, model, mode, effort, stop string) (launchPlan, error) {
	p := launchPlan{ws: ws, hname: hname, model: model, mode: mode, effort: effort, stop: stop, env: map[string]string{}}
	if ws.ArchivedAt != 0 {
		return p, fmt.Errorf("workspace %s is archived – restore it first", ws.Ref())
	}
	switch ws.State {
	case store.WSSettingUp:
		return p, fmt.Errorf("workspace %s is still running its setup script (sulky ws term %s setup)", ws.Ref(), ws.Ref())
	case store.WSError:
		// A held start that was refused leaves the setup done: a start by
		// hand may go ahead (and ends the error when it works).
		if ws.StateMessage == nil || ws.StateMessage.ID != msg.StartFailed {
			return p, fmt.Errorf("workspace %s: %s – fix it and run `sulky ws setup %s`", ws.Ref(), ws.StateDetail, ws.Ref())
		}
	}
	cfg := s.Config()
	proj, ok := cfg.Project[ws.ProjectID]
	if !ok {
		return p, fmt.Errorf("project %q not in config", ws.ProjectID)
	}
	p.proj = proj
	h, ok := cfg.Harness[hname]
	if !ok {
		return p, fmt.Errorf("unknown harness %q", hname)
	}
	p.h = h
	if _, err := harness.Executable(h); err != nil {
		return p, fmt.Errorf("harness %s: %w", hname, err)
	}
	if proj.Approvals == "ask" {
		if p.mode == "" {
			p.mode = h.AskMode
		}
		// A start never leaves the asking modes of a guarded project (the
		// person confirms that with session.configure on the running
		// session, not with a mode passed at start or set in config).
		if config.ModeGuarded(proj, h) && !h.Asks(p.mode) {
			p.warnings = append(p.warnings, fmt.Sprintf("mode %q does not ask, and project %s has approvals = \"ask\" – started in %q", p.mode, ws.ProjectID, h.AskMode))
			p.mode = h.AskMode
		}
		env, err := h.AskEnvFor(s.mcpNames(p))
		if err != nil {
			p.warnings = append(p.warnings, "harness "+hname+": "+err.Error()+" – MCP tools run without asking")
		}
		maps.Copy(p.env, env)
		if h.AskMode == "" && len(h.AskEnv) == 0 {
			p.warnings = append(p.warnings, "approvals = \"ask\" but harness "+hname+" has no ask_mode/ask_env – it decides on its own")
		}
		if w := config.MCPWarning(proj, h, hname); w != "" {
			p.warnings = append(p.warnings, w)
		}
	}
	if w := SulkyNameWarning(proj); w != "" {
		p.warnings = append(p.warnings, w)
	}
	if h.Auth == "api_key" {
		key, err := harness.APIKey(s.keychain(), hname)
		if err != nil {
			return p, err
		}
		if h.KeyEnv == "" {
			return p, fmt.Errorf("harness %s: auth = \"api_key\" needs key_env (e.g. ANTHROPIC_API_KEY)", hname)
		}
		p.env[h.KeyEnv] = key
	}
	s.planStop(&p)
	p.warnings = append(p.warnings, harness.ModelWarnings(hname, h, p.model)...)
	repoDirs := map[string]string{}
	for _, r := range ws.Repos {
		repoDirs[r.RepoID] = r.Path
	}
	for _, f := range harness.CheckInstructions(repoDirs) {
		if f.Level == "warn" {
			p.warnings = append(p.warnings, f.Repo+": "+f.Message)
		}
	}
	return p, nil
}

// LockWorkspace serialises session lifecycle changes and archiving so a
// harness cannot start while its worktree is being removed.
func (s *Supervisor) LockWorkspace(ctx context.Context, wsID string) (func(), error) {
	s.mu.Lock()
	if s.wsLocks == nil {
		s.wsLocks = map[string]chan struct{}{}
	}
	lock := s.wsLocks[wsID]
	if lock == nil {
		lock = make(chan struct{}, 1)
		s.wsLocks[wsID] = lock
	}
	s.mu.Unlock()
	select {
	case lock <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-lock
			return nil, err
		}
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Supervisor) keychain() harness.Keychain {
	if s.Keychain != nil {
		return s.Keychain
	}
	return keystore.SystemKeychain(runtime.GOOS)
}

// launch writes the spec, starts the shim with an explicit environment and
// attaches to it.
// The environment is fixed here, before session/new: a harness with
// mcp_config_env gets sulky's MCP server in it, in start, reclaim and fork.
func (s *Supervisor) launch(id string, p launchPlan) (*liveSession, []string, error) {
	ws, h := p.ws, p.h
	extra := map[string]string{
		"SULKY_HOME":       s.Layout.Home,
		"SULKY_SESSION_ID": id,
	}
	for _, kv := range workspace.Env(ws, s.Config().Daemon.PortBlock) { // PORT etc. for the agent's tools
		k, v, _ := strings.Cut(kv, "=")
		extra[k] = v
	}
	maps.Copy(extra, p.env)
	env, warns := harness.BuildEnv(h, s.Environ(), extra)
	if srv, ok := s.sulkyServer(p, id); ok && h.MCPConfigEnv != "" {
		var w string
		if env, w = withMCPConfig(env, h.MCPConfigEnv, srv, s.Config().WaitMax(h)+config.WaitMargin); w != "" {
			warns = append(warns, w)
		}
	}
	// The agent's own git commit names the session and its turn (the
	// hooks add the trailers), where the project wants trailers at all.
	// Only the harness gets this: terminals and scripts build their own
	// environment.
	if s.GitHooks != "" && p.proj.TrailerEnabled() {
		var err error
		if env, err = withGitHooks(env, s.GitHooks, s.Layout.TurnFile(id), s.Layout.AssistedFile(id)); err != nil {
			warns = append(warns, err.Error())
		}
		s.keepAssisted(id)
	}
	if err := os.MkdirAll(s.Layout.SessionDir(id), 0o700); err != nil {
		s.failSession(id, "session dir: "+err.Error())
		return nil, warns, err
	}
	dir := ws.Path
	if h.ProcessDir == config.ProcessDirSession {
		dir = s.Layout.SessionDir(id)
	}
	spec, _ := json.Marshal(shim.Spec{Command: h.Command, CWD: dir})
	if err := os.WriteFile(s.Layout.Spec(id), spec, 0o600); err != nil {
		s.failSession(id, "spec: "+err.Error())
		return nil, warns, err
	}
	if err := s.spawnShim(id, env); err != nil {
		s.failSession(id, "spawn shim: "+err.Error())
		return nil, warns, err
	}
	l, err := s.attachWait(id, ws, launchAttachTimeout)
	if err != nil {
		s.failSession(id, "attach: "+err.Error())
		return nil, warns, err
	}
	return l, warns, nil
}

func (s *Supervisor) spawnShim(id string, env []string) error {
	argv := append(slices.Clone(s.ShimCommand), id)
	return shim.Spawn(argv, env, s.Layout.ShimLog(id))
}

func (s *Supervisor) initialize(ctx context.Context, l *liveSession) (acp.InitializeResult, error) {
	var ini acp.InitializeResult
	err := l.acp.Call(ctx, acp.MethodInitialize, acp.InitializeParams{
		ProtocolVersion:    acp.ProtocolVersion,
		ClientCapabilities: acp.SulkyClientCapabilities(),
		ClientInfo:         &acp.Implementation{Name: "sulky", Version: Version},
	}, &ini)
	if err != nil {
		return ini, fmt.Errorf("initialize: %w", err)
	}
	return ini, nil
}

func (s *Supervisor) handshake(ctx context.Context, l *liveSession, ws store.Workspace, p launchPlan) ([]string, error) {
	if _, err := s.initialize(ctx, l); err != nil {
		return nil, err
	}
	var ns acp.NewSessionResult
	if err := l.acp.Call(ctx, acp.MethodSessionNew, acp.NewSessionParams{CWD: ws.Path, MCPServers: s.mcpServers(p, l.id)}, &ns); err != nil {
		return nil, fmt.Errorf("session/new: %w", err)
	}
	return s.setup(ctx, l, ns.SessionID, ns, p, nil), nil
}

// setup brings a session the agent just opened (new, load or fork) to its
// stop, mode, effort and model, with a model the account can use: the
// answer's list of usable models, else known (a fork: the source's; Codex
// answers session/fork without the list).
func (s *Supervisor) setup(ctx context.Context, l *liveSession, sessionID string, opened acp.NewSessionResult, p launchPlan, known []string) []string {
	usable := acp.UsableModels(opened.Models)
	if usable == nil {
		usable = known
	}
	model, note := usableModel(opened.ConfigOptions, usable, p.model)
	mode, warnings := s.startStop(ctx, l, sessionID, opened.ConfigOptions, p)
	if note != "" {
		warnings = append(warnings, note)
	}
	return append(warnings, s.configure(ctx, l, sessionID, opened.ConfigOptions, model, mode, p.effort)...)
}

// usableModel is the model to ask for: requested, unless the account
// cannot use it or, with none requested, cannot use the one the agent
// starts on, by usable (acp.UsableModels). Codex starts on the model of
// ~/.codex/config.toml and offers
// it even when the account cannot use it; the turn then fails
// (docs/spikes/codex.md, "Model errors"). Then the first model the agent
// lists as usable takes its place, with a note saying so. A requested
// model the agent does not offer at all is left to configure's warning.
func usableModel(opts []acp.ConfigOption, usable []string, requested string) (model, note string) {
	for _, o := range opts {
		if o.Category != "model" {
			continue
		}
		ok := acp.Usable(o, usable)
		if ok == nil {
			return requested, ""
		}
		cur, values := o.Value(), optionValues(&o)
		if requested != "" && (ok(requested) || !slices.Contains(values, requested)) {
			return requested, ""
		}
		if requested == "" && (cur == "" || ok(cur)) {
			return "", ""
		}
		whose := fmt.Sprintf("the agent's default model %q", cur)
		if requested != "" {
			whose = fmt.Sprintf("model %q", requested)
			if ok(cur) {
				return "", fmt.Sprintf("%s is not available to this account – keeping %s", whose, cur)
			}
		}
		for _, u := range usable {
			if slices.Contains(values, u) {
				return u, fmt.Sprintf("%s is not available to this account – using %s", whose, u)
			}
		}
		return requested, ""
	}
	return requested, ""
}

// configure selects mode, effort and model among the options the agent
// offers, model last because one option can move another; the options in
// effect reach the store through the fold. An option the first list lacks
// waits for the model's answer when a model change is still to come: Codex
// lists its effort only once the model is one the account can use.
func (s *Supervisor) configure(ctx context.Context, l *liveSession, sessionID string, opts []acp.ConfigOption, model, mode, effort string) []string {
	type want struct{ category, value string }
	var warnings []string
	var deferred []want
	list := opts
	hasModel := model != "" && findOption(opts, "model") != nil
	for _, w := range []want{{"mode", mode}, {attention.CategoryEffort, effort}, {"model", model}} {
		if w.value == "" {
			continue
		}
		if w.category != "model" && hasModel && findOption(opts, w.category) == nil {
			deferred = append(deferred, w)
			continue
		}
		next, warning := s.setOption(ctx, l, sessionID, list, w.category, w.value)
		if warning != "" {
			warnings = append(warnings, warning)
		}
		if w.category == "model" && next != nil {
			list = next
		}
	}
	for _, w := range deferred {
		if _, warning := s.setOption(ctx, l, sessionID, list, w.category, w.value); warning != "" {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

// findOption returns the option of a category, the last one listed.
func findOption(opts []acp.ConfigOption, category string) *acp.ConfigOption {
	var opt *acp.ConfigOption
	for i := range opts {
		if opts[i].Category == category {
			opt = &opts[i]
		}
	}
	return opt
}

// setOption sets the option of a category to value if the list offers it,
// and returns the complete list the agent answered with (nil if it gave
// none) and a warning if the option is missing, does not offer the value
// or the agent refused.
func (s *Supervisor) setOption(ctx context.Context, l *liveSession, sessionID string, opts []acp.ConfigOption, category, value string) ([]acp.ConfigOption, string) {
	opt := findOption(opts, category)
	if opt == nil {
		return nil, fmt.Sprintf("agent offers no %s option – %q ignored", attention.OptionKind(category), value)
	}
	if values := optionValues(opt); len(values) > 0 && !slices.Contains(values, value) {
		return nil, fmt.Sprintf("%s %q not offered by the agent (available: %s) – keeping %s", attention.OptionKind(category), value, strings.Join(values, ", "), strings.Trim(string(opt.CurrentValue), `"`))
	}
	var res acp.SetConfigOptionResult
	if err := l.acp.Call(ctx, acp.MethodSetConfigOption, acp.SetConfigOptionParams{SessionID: sessionID, ConfigID: opt.ID, Value: value}, &res); err != nil {
		return nil, fmt.Sprintf("setting %s %q failed: %v", attention.OptionKind(category), value, err)
	}
	return res.ConfigOptions, ""
}

// modelChoice returns the model value in effect after the handshake and
// its display name as the agent lists it ("Opus 5.5"). A provider prefix
// ("someprovider/Qwen 3.6") is dropped from the name so internal provider
// names do not end up in commit trailers.
func modelChoice(opts []acp.ConfigOption, requested string) (value, name string) {
	for i := range opts {
		o := &opts[i]
		if o.Category != "model" {
			continue
		}
		value = requested
		if value == "" || !slices.Contains(optionValues(o), value) {
			_ = json.Unmarshal(o.CurrentValue, &value)
		}
		var entries []struct {
			Value       string `json:"value"`
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(o.Options, &entries)
		for _, e := range entries {
			if e.Value != value {
				continue
			}
			name = e.Name
			if e.Value == "default" && e.Description != "" { // "Default (recommended)" → the model behind it
				name = e.Description
			}
		}
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = strings.TrimSpace(name[i+1:])
		}
		return value, name
	}
	return "", ""
}

func optionIDs(opts []acp.PermissionOption) string {
	ids := make([]string, 0, len(opts))
	for _, o := range opts {
		ids = append(ids, o.OptionID)
	}
	return strings.Join(ids, ", ")
}

// optionValues lists the selectable values of a select option.
func optionValues(o *acp.ConfigOption) []string {
	var opts []struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(o.Options, &opts) != nil {
		return nil
	}
	out := make([]string, 0, len(opts))
	for _, x := range opts {
		out = append(out, x.Value)
	}
	return out
}

// SulkyMCP is the name of sulky's own MCP server in a session.
const SulkyMCP = attention.SulkyServer

// mcpServers are the project's MCP servers for session/new (or load,
// fork) and sulky's own (sulkyServer), unless the harness takes that
// through its environment (mcp_config_env, put there by launch).
func (s *Supervisor) mcpServers(p launchPlan, sessionID string) []acp.MCPServer {
	out := MCPServers(p.proj.MCP)
	if srv, ok := s.sulkyServer(p, sessionID); ok && p.h.MCPConfigEnv == "" {
		out = append(out, srv)
	}
	return out
}

// mcpNames are the names of the MCP servers a session gets, the
// project's and sulky's own, for the rules of ask_mcp_env.
func (s *Supervisor) mcpNames(p launchPlan) []string {
	var out []string
	for _, m := range p.proj.MCP {
		out = append(out, m.Name)
	}
	if _, ok := s.sulkyServer(p, ""); ok {
		out = append(out, SulkyMCP)
	}
	return out
}

// sulkyServer is sulky's own MCP server (`sulky mcp`) for a session:
// commit, pull_request and pr_status for the agent, so it goes through
// sulky instead of git, gh or glab, and read_terminal. A workspace
// without a git repo gets it with --no-git, without the git tools: its
// terminals and the orchestration tools need no git. A harness that runs
// MCP tools without asking does not get commit in a project that asks
// before changes: there it would commit unasked. ok is false where the
// session gets none (sulky_tools = false, or the project names its own
// "sulky").
func (s *Supervisor) sulkyServer(p launchPlan, sessionID string) (acp.MCPServer, bool) {
	if !p.proj.SulkyToolsEnabled() || len(s.ShimCommand) == 0 ||
		slices.ContainsFunc(p.proj.MCP, func(m config.MCP) bool { return m.Name == SulkyMCP }) {
		return acp.MCPServer{}, false
	}
	args := []string{"mcp", "--session", sessionID}
	if !p.ws.HasGit() {
		args = append(args, "--no-git")
	}
	if p.proj.Approvals == "ask" && p.h.SkipsMCP() {
		args = append(args, "--no-commit")
	}
	if Orchestrates(p.proj, p.ws) {
		// No older sulky mcp sees --max-wait: the harness starts the
		// binary this daemon runs from.
		args = append(args, "--orchestrate", "--max-wait", strconv.Itoa(s.Config().WaitMax(p.h)))
	}
	return acp.MCPServer{Name: SulkyMCP, Command: s.ShimCommand[0], Args: args,
		Env: []acp.EnvVariable{{Name: "SULKY_HOME", Value: s.Layout.Home}}}, true
}

// SulkyNameWarning is the warning for a project whose own MCP server is
// named like sulky's while sulky's tools are on ("" if none). Without it
// the session silently lacks sulky's tools, and attention reads the
// project server's calls as sulky's.
func SulkyNameWarning(p config.Project) string {
	if !p.SulkyToolsEnabled() ||
		!slices.ContainsFunc(p.MCP, func(m config.MCP) bool { return m.Name == SulkyMCP }) {
		return ""
	}
	return fmt.Sprintf("project MCP server %q has sulky's name – sulky's own tools (read_terminal, commit, …) are off in this session and calls to %q may be misread as sulky's; rename the project's server to fix this", SulkyMCP, SulkyMCP)
}

// withMCPConfig puts srv into the Codex config JSON in env's variable
// name ({"mcp_servers": {<name>: {command, args, env,
// tool_timeout_sec}}}), merged into what the harness's env already sets
// there; a value that is not a JSON object is replaced, and an entry
// already named like srv is overwritten (sulky's is needed), each with a
// warning.
func withMCPConfig(env []string, name string, srv acp.MCPServer, timeout int) ([]string, string) {
	cfg := map[string]any{}
	warning := ""
	i := slices.IndexFunc(env, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
	if i >= 0 {
		if v := strings.TrimPrefix(env[i], name+"="); strings.TrimSpace(v) != "" && (json.Unmarshal([]byte(v), &cfg) != nil || cfg == nil) {
			cfg, warning = map[string]any{}, fmt.Sprintf("harness env %s is not a JSON object – replaced by sulky's MCP server", name)
		}
	}
	servers, _ := cfg["mcp_servers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	senv := map[string]string{}
	for _, e := range srv.Env {
		senv[e.Name] = e.Value
	}
	if _, clash := servers[srv.Name]; clash {
		warning = fmt.Sprintf("harness env %s already defines an MCP server %q – replaced by sulky's own; rename yours to keep it", name, srv.Name)
	}
	servers[srv.Name] = map[string]any{"command": srv.Command, "args": srv.Args, "env": senv, "tool_timeout_sec": timeout}
	cfg["mcp_servers"] = servers
	b, _ := json.Marshal(cfg)
	kv := name + "=" + string(b)
	if i >= 0 {
		env = slices.Clone(env)
		env[i] = kv
		return env, warning
	}
	env = append(env, kv)
	sort.Strings(env)
	return env, warning
}

// Orchestrates reports whether sessions in workspace w of project p get
// sulky's orchestration tools (start_workspace, send_prompt, wait, …):
// one level only, so never in a workspace an agent started.
func Orchestrates(p config.Project, w store.Workspace) bool {
	return w.SpawnedBy == "" && p.AgentWorkspacesOrDefault() != config.AgentWorkspacesOff && p.SulkyToolsEnabled()
}

// MCPServers converts project MCP config to ACP form.
func MCPServers(in []config.MCP) []acp.MCPServer {
	out := []acp.MCPServer{}
	for _, m := range in {
		srv := acp.MCPServer{Name: m.Name, Type: m.Type, URL: m.URL}
		if m.Type == "" && len(m.Command) > 0 {
			srv.Command = m.Command[0]
			srv.Args = m.Command[1:]
		}
		for _, k := range slices.Sorted(maps.Keys(m.Env)) {
			srv.Env = append(srv.Env, acp.EnvVariable{Name: k, Value: m.Env[k]})
		}
		for _, k := range slices.Sorted(maps.Keys(m.Headers)) {
			srv.Headers = append(srv.Headers, acp.HTTPHeader{Name: k, Value: m.Headers[k]})
		}
		out = append(out, srv)
	}
	return out
}

// ---- attach & read loop ----

func (s *Supervisor) attachWait(id string, ws store.Workspace, wait time.Duration) (*liveSession, error) {
	deadline := time.Now().Add(wait)
	for {
		l, err := s.attach(id, ws)
		if err == nil {
			if err := l.waitReplay(cmp.Or(s.ReplayIdle, defaultReplayIdle)); err != nil {
				// Do not leave a half-attached session behind that keeps
				// writing state while the caller reports a failure.
				s.abandon(l)
				return nil, err
			}
			return l, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *Supervisor) attach(id string, ws store.Workspace) (*liveSession, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("supervisor closed")
	}
	if l, ok := s.live[id]; ok {
		select {
		case <-l.done: // its connection is gone; onDisconnect is still busy with it
			delete(s.live, id)
		default:
			s.mu.Unlock()
			return l, nil
		}
	}
	s.mu.Unlock()

	sess, err := s.Store.Session(id)
	if err != nil {
		return nil, err
	}
	conn, err := net.Dial("unix", s.Layout.ShimSocket(id))
	if err != nil {
		return nil, err
	}
	l := &liveSession{
		sup: s, id: id, projectID: ws.ProjectID, wsID: ws.ID, harness: sess.Harness, conn: conn,
		state: attention.New(id, sess.CreatedAt), cmds: attention.NewCommandFacts(), liveCh: make(chan struct{}), done: make(chan struct{}),
		outWake: make(chan struct{}, 1), indexed: sess.LastEventSeq,
	}
	l.batch = newStoreBatch(l)
	go l.writeLoop()
	// Request ids must be unique within one event log, also across
	// reattaches and daemon restarts: prefix = boot id + per-attach nonce.
	l.acp = acp.NewConn(l, s.bootID+"."+ids.New()[:4])
	l.acp.OnRequest = func(m *acp.Message) bool {
		if m.Method != acp.MethodRequestPermission && m.Method != acp.MethodElicitationCreate {
			return false
		}
		l.mu.Lock()
		a := l.state.Approvals[m.IDKey()]
		_, decline := l.state.Declines[m.IDKey()]
		l.mu.Unlock()
		if decline {
			// a question sulky cannot show (attention.State.Declines):
			// cancel, as the person never saw it (decline would say they
			// refused; docs/spikes/claude-code.md "MCP servers' elicitations")
			_ = l.acp.Respond(m.ID, acp.ElicitationResult{Action: acp.ElicitCancel})
		} else if a != nil {
			s.applyPolicy(l, a)
		}
		return true
	}
	l.acp.OnUnmatchedResponse = func(*acp.Message) {}
	_ = l.sendMsg(shim.ClientMsg{Op: "hello", FromSeq: 1, Protocol: shim.Protocol})
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		conn.Close()
		close(l.done) // no read loop will: stops the write loop
		return nil, errors.New("supervisor closed")
	}
	s.live[id] = l
	s.wg.Add(1) // under s.mu, so Close (which sets closed under s.mu) waits for it
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		l.readLoop()
		s.onDisconnect(l)
	}()
	return l, nil
}

func (l *liveSession) readLoop() {
	defer close(l.done)
	defer l.acp.Close()
	sc := bufio.NewScanner(l.conn)
	// The shim forwards harness frames up to shim.MaxFrame wrapped in a
	// JSON envelope, and Go's encoder escapes < > & inside the frame, so a
	// line can grow up to ~6x. The scanner must hold the whole envelope or
	// sc.Scan fails with bufio.ErrTooLong and the daemon reattaches forever.
	sc.Buffer(make([]byte, 0, 1<<20), shim.MaxFrame*6+4096)
	b := l.batch
	defer b.close()
	for sc.Scan() {
		l.envelopes.Add(1)
		var m shim.ServerMsg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			l.sup.Log.Error("bad shim message", "session", l.id, "err", err)
			continue
		}
		if m.Type == "live" {
			l.writeNoted()
			b.mu.Lock()
			b.flushLocked(true)
			b.mu.Unlock()
			l.goLive()
			continue
		}
		if m.Env == nil {
			continue
		}
		env := *m.Env
		if p := l.sup.ReplayPace; p > 0 && !l.isLive() {
			time.Sleep(p)
		}
		b.mu.Lock() // from the fold until the envelope is in the batch
		l.mu.Lock()
		keptPlan := l.state.LastPlan
		// The MCP calls asked about: the decision event of one names it,
		// and the fold forgets the request it answers.
		var openMCP map[string]string
		for _, a := range l.state.Approvals {
			if a.MCP != "" {
				if openMCP == nil {
					openMCP = map[string]string{}
				}
				openMCP[a.ID] = a.MCP // Result.Closed names the approval's id
			}
		}
		res := l.state.Fold(env)
		var decidedMCP string
		for id := range res.Closed {
			decidedMCP = cmp.Or(decidedMCP, openMCP[id])
		}
		var plan *PlanEntryEvent
		if p := l.state.LastPlan; res.PlanChanged && p != keptPlan {
			plan = &PlanEntryEvent{Text: p.Markdown, Turn: p.Turn} // other text than the kept plan
		}
		if l.state.PromptOpen() || l.state.Ended {
			l.prompting = false // folded (or it never will be)
		}
		if l.stalled && env.Seq == l.state.LastSeq {
			l.stalled = false // any event ends a stall
			res.StatusChanged = true
		}
		isLive := l.live
		l.mu.Unlock()
		var cmd *attention.CommandInfo
		for _, id := range l.cmds.Add(env, res) {
			if info, ok := l.cmds.Info(id); ok && id == res.ToolCallID {
				cmd = &info
			}
		}
		l.collect(&b.apply, env, res)
		if !isLive {
			b.replayed()
			b.mu.Unlock()
			continue
		}
		exited := false
		if env.Dir == eventlog.DirSys {
			sys, ok := eventlog.ParseSys(env.Frame)
			exited = ok && sys.Event == eventlog.SysHarnessExit
		}
		if exited {
			// Queued before the store shows the session ended: whoever
			// sees that and stops the daemon then still lets the shim go.
			_ = l.sendMsg(shim.ClientMsg{Op: "close"})
		}
		// Written before anyone hears of it, unless nobody reads it from
		// the store (deferrable): then with the next flush.
		b.added(env, res)
		b.mu.Unlock()
		l.publish(env, res, plan, decidedMCP, cmd)
		if len(res.FilesSeen) > 0 && l.sup.OnFilesSeen != nil {
			l.sup.OnFilesSeen(l.wsID, l.id, env.Seq)
		}
		if res.Writer != nil {
			l.writer(WriterEvent{Call: *res.Writer, Subagent: res.Subagent, Seq: env.Seq, TS: env.TS})
		}
		if res.Turn != nil {
			// the agent's own calls end with its turn; a subagent's may run on
			l.writer(WriterEvent{Seq: env.Seq, TS: env.TS, Drop: DropAgent})
		}
		if res.Turn != nil && l.sup.OnTurnEnd != nil {
			l.sup.OnTurnEnd(l.wsID, l.id, env.Seq)
		}
		if exited {
			l.writer(WriterEvent{Seq: env.Seq, TS: env.TS, Drop: DropAll})
		}
		if env.Dir == eventlog.DirIn {
			// The message the fold decoded: the fold and the handlers
			// only read it.
			if msg, err := attention.FrameOf(env, res).Message(); err == nil {
				l.acp.Dispatch(msg)
			}
		}
	}
	if err := sc.Err(); err != nil {
		l.sup.Log.Error("shim stream read failed", "session", l.id, "err", err)
	}
}

// isLive reports whether the replay is over.
func (l *liveSession) isLive() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.live
}

// defaultReplayIdle is how long a replay may read nothing before the shim
// counts as gone (Supervisor.ReplayIdle).
const defaultReplayIdle = 30 * time.Second

// waitReplay waits until the session is live. A replay is given as long
// as it moves on: a long log, a slow disk or a busy machine is not a dead
// shim, and taking it for one would end a running session. Only a
// replay that reads nothing for idle, or a connection that closes, fails.
func (l *liveSession) waitReplay(idle time.Duration) error {
	tick := time.NewTicker(min(idle/4, time.Second))
	defer tick.Stop()
	seen, since := l.envelopes.Load(), time.Now()
	for {
		select {
		case <-l.liveCh:
			return nil
		case <-l.done:
			return errors.New("shim closed connection during replay")
		case now := <-tick.C:
			if n := l.envelopes.Load(); n != seen {
				seen, since = n, now
			} else if now.Sub(since) >= idle {
				return fmt.Errorf("timeout waiting for replay: nothing read for %s", idle)
			}
		}
	}
}

// WriterEvent is what OnWriter gets: a tool call that can change files
// starting or ending (Call, with the subagent whose call it is, and the
// envelope's seq and time); Late: open already when the session went live,
// so its start was not seen; Drop: forget the session's open calls (the
// agent's own when its turn ended, all when the harness is gone).
type WriterEvent struct {
	Call     attention.WriterCall
	Subagent string
	Seq, TS  int64
	Late     bool
	Drop     string
}

// The Drop of a WriterEvent.
const (
	DropAgent = "agent"
	DropAll   = "all"
)

// writer hands e to OnWriter.
func (l *liveSession) writer(e WriterEvent) {
	if l.sup.OnWriter != nil {
		l.sup.OnWriter(l.wsID, l.id, e)
	}
}

// goLive is called once replay is complete.
func (l *liveSession) goLive() {
	l.mu.Lock()
	if l.live {
		l.mu.Unlock()
		return
	}
	l.live = true
	writers := l.state.OpenWriters()
	l.mu.Unlock()
	now := time.Now().UnixMilli()
	for _, c := range writers {
		// started while nobody listened: what it wrote cannot be told,
		// but it may still write while others run
		l.writer(WriterEvent{Call: attention.WriterCall{ID: c.ID, Kind: c.Kind, Start: true}, TS: now, Late: true})
	}
	l.mu.Lock()
	l.prompting = false // a prompt lost with the old connection is not on its way
	unanswered := make([]json.RawMessage, 0, len(l.state.Unanswered))
	for _, id := range l.state.Unanswered {
		unanswered = append(unanswered, id)
	}
	declines := make([]json.RawMessage, 0, len(l.state.Declines))
	for _, id := range l.state.Declines {
		declines = append(declines, id)
	}
	var open []*attention.OpenApproval
	for _, a := range l.state.Approvals {
		open = append(open, a)
	}
	st := l.snapshot()
	ended := l.state.Ended
	waits := len(l.state.Waits()) > 0
	lost := l.state.FirstPromptLost()
	l.mu.Unlock()
	close(l.liveCh)
	if lost {
		// The daemon that was to send the first prompt ended after the
		// handshake: the session waits for the person's.
		_ = l.sendMsg(shim.ClientMsg{Op: "prompt_dropped"})
	}
	if ended {
		// The harness exited before we attached. The read loop tells the
		// shim only on a live harness_exit; without this the shim would
		// linger (shim.Linger) and hold the caller's first request until
		// then. close is in protocol 1, and the shim acts on it only once its
		// own harness has exited, so it can never end a running process.
		_ = l.sendMsg(shim.ClientMsg{Op: "close"})
	}
	for _, a := range open {
		l.sup.applyPolicy(l, a)
	}
	// Agent requests we don't support that arrived while nobody listened.
	for _, id := range unanswered {
		_ = l.acp.RespondError(id, acp.CodeMethodNotFound, "method not supported by client")
	}
	for _, id := range declines {
		_ = l.acp.Respond(id, acp.ElicitationResult{Action: acp.ElicitCancel})
	}
	l.sup.Bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id, Data: st})
	if waits {
		// a wait found in the log again (a daemon restart): its workspaces
		// leave the inbox
		l.sup.Bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id})
	}
}

// Wait is a pending call of sulky's wait by the agent of a live session:
// the session, its workspace and what the call waits for.
type Wait struct {
	SessionID   string
	WorkspaceID string
	Cover       attention.WaitCover
}

// Waits returns the pending calls of sulky's wait of the live sessions,
// as their folds know them (attention.State.Waits): from the log, so a
// daemon restart finds them again once a session is reattached.
func (s *Supervisor) Waits() []Wait {
	s.mu.Lock()
	live := make([]*liveSession, 0, len(s.live))
	for _, l := range s.live {
		live = append(live, l)
	}
	s.mu.Unlock()
	var out []Wait
	for _, l := range live {
		l.mu.Lock()
		if l.live && !l.handoff {
			for _, c := range l.state.Waits() {
				out = append(out, Wait{SessionID: l.id, WorkspaceID: l.wsID, Cover: c})
			}
		}
		l.mu.Unlock()
	}
	return out
}

func (l *liveSession) collect(b *store.Apply, env eventlog.Envelope, res attention.Result) {
	if env.Seq > l.indexed { // the rows up to it are in the store (INSERT OR IGNORE would keep them)
		b.Events = append(b.Events, store.Event{
			SessionID: l.id, Seq: env.Seq, TS: env.TS, Direction: env.Dir,
			Method: res.Index.Method, Kind: res.Index.Kind, Summary: res.Index.Summary,
		})
	}
	if a := res.Opened; a != nil {
		b.Opened = append(b.Opened, toStoreApproval(l.id, a))
	}
	for _, p := range res.FilesSeen {
		b.FilesSeen = append(b.FilesSeen, store.FileSeen{Seq: env.Seq, TS: env.TS, Path: p, Kind: res.SeenKind, Subagent: res.Subagent})
	}
	if rl := res.RateLimit; rl != nil {
		b.PlanWindows = append(b.PlanWindows, planWindows(rl, env.TS)...)
	}
	for id, d := range res.Closed {
		b.Closed[id] = d
	}
	for id, words := range res.Answers {
		if b.Answers == nil {
			b.Answers = map[string]string{}
		}
		b.Answers[id] = words
	}
	if !res.InfoChanged && !res.OptionsChanged {
		return
	}
	l.mu.Lock()
	ahead := l.live || env.Seq > l.indexed
	l.mu.Unlock()
	if !ahead {
		// an earlier state than the row's: an agent commit meanwhile
		// would name a model the session left
		l.infoNoted = l.infoNoted || res.InfoChanged
		l.optionsNoted = l.optionsNoted || res.OptionsChanged
		return
	}
	if res.InfoChanged {
		l.writeInfo()
	}
	if res.OptionsChanged {
		l.writeOptions()
	}
}

// writeNoted writes what a replay inside the store's state noted, from
// the fold's state now: once, when the replay ends.
func (l *liveSession) writeNoted() {
	if l.infoNoted {
		l.writeInfo()
	}
	if l.optionsNoted {
		l.writeOptions()
	}
	l.infoNoted, l.optionsNoted = false, false
}

// writeInfo writes the fold's session info to the row.
func (l *liveSession) writeInfo() {
	l.mu.Lock()
	info := store.SessionInfo{ACPSessionID: l.state.ACPSessionID, PID: l.state.PID, ShimVersion: l.state.ShimVersion}
	if l.state.AdapterName != "" {
		info.AdapterVersion = l.state.AdapterName + "@" + l.state.AdapterVersion
	}
	l.mu.Unlock()
	if info.ACPSessionID != "" {
		if sess, err := l.sup.Store.Session(l.id); err == nil {
			if ws, err := l.sup.Store.Workspace(sess.WorkspaceID); err == nil {
				info.ResumeHint = harness.ResumeHint(l.sup.Config().Harness[sess.Harness], ws.Path, info.ACPSessionID)
			}
		}
	}
	if err := l.sup.Store.SetSessionInfo(l.id, info); err != nil {
		l.sup.Log.Error("set session info", "session", l.id, "err", err)
	}
}

// writeOptions writes the fold's options and stop to the row and the
// Assisted-by file.
func (l *liveSession) writeOptions() {
	l.mu.Lock()
	model, name := modelChoice(l.state.Options, "")
	mode, _ := l.state.Option("mode")
	effort, _ := l.state.Option(attention.CategoryEffort)
	l.mu.Unlock()
	if err := l.sup.Store.SetSessionOptions(l.id, model, name, mode.Value(), effort.Value()); err != nil {
		l.sup.Log.Error("set session options", "session", l.id, "err", err)
	}
	l.sup.keepAssisted(l.id)
	if err := l.sup.Store.SetSessionStop(l.id, l.stop()); err != nil {
		l.sup.Log.Error("set session stop", "session", l.id, "err", err)
	}
}

func toStoreApproval(sessionID string, a *attention.OpenApproval) store.Approval {
	opts, _ := json.Marshal(a.Options)
	return store.Approval{
		ID: a.ID, SessionID: sessionID, RequestSeq: a.RequestSeq, RPCID: string(a.RPCID), RequestedAt: a.TS,
		ToolKind: a.ToolKind, Title: a.Title, Detail: a.Detail, Options: string(opts), Subagent: a.Subagent, MCP: a.MCP,
		Question: a.Question,
	}
}

// SessionReport is published with session.report: what the agent reported
// about the session (see store.Session).
type SessionReport struct {
	SessionID    string  `json:"session_id"`
	ContextUsed  int64   `json:"context_used,omitempty"`
	ContextSize  int64   `json:"context_size,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	CostCurrency string  `json:"cost_currency,omitempty"`
	Title        string  `json:"title,omitempty"`
	// CompactedAt: when the agent last compacted, as it reported (unix ms).
	CompactedAt int64 `json:"compacted_at,omitempty"`
}

// SessionPlan is published with session.plan: the agent's plan as it now
// stands (see store.Session.Plan); empty once the agent cleared it.
// PlanMarkdown is its markdown plan (store.Session.PlanMarkdown), LastPlan
// the newest one even after it was cleared.
type SessionPlan struct {
	SessionID    string            `json:"session_id"`
	Plan         []store.PlanEntry `json:"plan"`
	PlanMarkdown string            `json:"plan_markdown,omitempty"`
	// LastPlan is the newest markdown plan (store.Session.LastPlan).
	LastPlan *store.LastPlan `json:"last_plan,omitempty"`
}

// storePlan converts the fold's plan for the store and clients.
func storePlan(p []acp.PlanEntry) []store.PlanEntry {
	if len(p) == 0 {
		return nil
	}
	out := make([]store.PlanEntry, len(p))
	for i, e := range p {
		out[i] = store.PlanEntry(e)
	}
	return out
}

// storeLastPlan converts the fold's last plan for the store and clients.
func storeLastPlan(p *attention.LastPlan) *store.LastPlan {
	if p == nil {
		return nil
	}
	out := &store.LastPlan{Markdown: p.Markdown, Path: p.Path, At: p.At, Turn: p.Turn}
	if d := p.Decided; d != nil {
		out.Decided = &store.PlanDecision{Kind: d.Kind, Name: d.Name, At: d.At}
	}
	return out
}

// StateSnapshot is published with session.state_changed, and with
// session.turn when a turn starts or ends without a state change.
type StateSnapshot struct {
	State     string `json:"state"`
	Since     int64  `json:"since"`
	Summary   string `json:"summary,omitempty"`
	LastError string `json:"last_error,omitempty"`
	Ended     bool   `json:"ended,omitempty"`
	// The running or last turn, see store.Session.
	TurnStartedAt int64 `json:"turn_started_at,omitempty"`
	TurnTools     int   `json:"turn_tools,omitempty"`
	TurnFiles     int   `json:"turn_files,omitempty"`
}

func (l *liveSession) snapshot() StateSnapshot {
	st, since := l.status()
	return StateSnapshot{State: st, Since: since, Summary: l.state.Summary, LastError: l.state.LastError, Ended: l.state.Ended,
		TurnStartedAt: l.state.TurnStartedAt, TurnTools: l.state.TurnTools, TurnFiles: l.state.TurnFiles}
}

func (l *liveSession) progress() *store.SessionProgress {
	st, since := l.status()
	p := &store.SessionProgress{
		State: st, StateSince: since, LastEventSeq: l.state.LastSeq,
		LastSummary: l.state.Summary, LastError: l.state.LastError, LastErrorMessage: l.state.LastErrorMessage, ExitCode: l.state.ExitCode,
		Ended: l.state.Ended, PID: l.state.PID, RateLimitResetsAt: l.state.RateLimitResetsAt,
		ContextUsed: l.state.ContextUsed, ContextSize: l.state.ContextSize, Title: l.state.Title, CompactedAt: l.state.CompactedAt,
		TurnStartedAt: l.state.TurnStartedAt, TurnTools: l.state.TurnTools, TurnFiles: l.state.TurnFiles,
		Plan: storePlan(l.state.Plan), PlanMarkdown: l.state.PlanMarkdown, LastPlan: storeLastPlan(l.state.LastPlan), Warnings: slices.Clone(l.state.Warnings),
	}
	if c := l.state.Cost; c != nil {
		p.Cost, p.CostCurrency = c.Amount, c.Currency
	}
	return p
}

// SessionEventData is the payload of bus.SessionEvent.
type SessionEventData struct {
	Seq     int64  `json:"seq"`
	TS      int64  `json:"ts"`
	Dir     string `json:"dir"`
	Method  string `json:"method,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Text is the full chunk text of a message or thought, the markdown of
	// a plan event, and the transcript entry's text of a permission event
	// (attention.PermissionText: the title and, on the next line, what it
	// asks to run) when that is more than its Summary.
	Text string `json:"text,omitempty"`
	// Turn is, on a plan event (Kind plan with Text), the turn the plan came
	// in (attention.LastPlan.Turn, the seq that began it): a client puts the
	// text on the plan entry of that turn (its last plan entry from seq Turn
	// on) when it has one, else adds an entry. Its Seq is shared with the
	// permission event of the request that carried the plan, which follows.
	Turn int64 `json:"turn,omitempty"`
	// MessageID is the messageId a message or thought chunk names, if
	// any: a client joins the chunks of one message that others' entries
	// (a running subagent's) come between.
	MessageID string `json:"message_id,omitempty"`
	// The tool call the entry is about and the subagent start it comes
	// from (see attention.Entry); Spawned: a subagent's task description,
	// for the subagent entry of ToolCallID (it may come after the start).
	ToolCallID string `json:"tool_call_id,omitempty"`
	Parent     string `json:"parent,omitempty"`
	// Subagent is the subagent the entry comes from, Spawns the subagent a
	// subagent entry starts (see attention.Entry); a subagent's status
	// comes with session.subagent.
	Subagent string `json:"subagent,omitempty"`
	Spawns   string `json:"spawns,omitempty"`
	ToolKind string `json:"tool_kind,omitempty"`
	// ToolStatus is the status this frame reports for the tool call
	// (pending, in_progress, completed, failed), see attention.Entry.
	ToolStatus string `json:"tool_status,omitempty"`
	// ToolTitle is the title a tool update gives its call: a client puts
	// it as the text of the tool_call entry of ToolCallID (Claude names a
	// command only after opening its call as "Terminal").
	ToolTitle string `json:"tool_title,omitempty"`
	Spawned   string `json:"spawned,omitempty"`
	// Attachments names the files and images sent with a prompt.
	Attachments []string `json:"attachments,omitempty"`
	// From is the agent that sent a prompt (see attention.Entry.From; nil:
	// the person, or a shim of protocol 1, which logs no origin).
	From *attention.EntryFrom `json:"from,omitempty"`
	// Files are the files this tool call frame names (see
	// attention.Entry.Files); a client adds them to the entry of ToolCallID.
	Files []acp.Location `json:"files,omitempty"`
	// Sulky is what is known of a call of sulky's own MCP tools after
	// this frame (see attention.Entry.Sulky); a client puts it on the
	// entry of ToolCallID.
	Sulky *attention.SulkyCall `json:"sulky,omitempty"`
	// DecidedBy and Rule of a decision the harness's own reviewer made
	// (attention.DecidedByReviewer, its risk level); a person's or a
	// rule's decision comes without them (session.transcript has them).
	DecidedBy string `json:"decided_by,omitempty"`
	Rule      string `json:"rule,omitempty"`
	// MCP is the "server.tool" of an MCP tool call on its permission event
	// and on the decision event that answers it (see attention.Entry.MCP).
	MCP string `json:"mcp,omitempty"`
	// Command and the fields after it are what is known of the command of
	// an execute call after this frame (see attention.Entry.Command): a
	// client puts them, where set, on the entry of ToolCallID. They come
	// with every tool call and update of the call, so a permission answer
	// that moves its start is carried by the call's next update.
	Command   string `json:"command,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	StartedTS int64  `json:"started_ts,omitempty"`
	EndedTS   int64  `json:"ended_ts,omitempty"`
}

// PlanEntryEvent is the plan a frame brought that differs from the kept one
// (attention.LastPlan): the transcript's plan entry (attention.KindPlan).
type PlanEntryEvent struct {
	Text string
	Turn int64
}

// decidedMCP is the MCP call (OpenApproval.MCP) of the request the frame
// answered, if it was one.
func (l *liveSession) publish(env eventlog.Envelope, res attention.Result, plan *PlanEntryEvent, decidedMCP string, cmd *attention.CommandInfo) {
	if env.Dir == eventlog.DirSys {
		if sys, ok := eventlog.ParseSys(env.Frame); ok && sys.Event == eventlog.SysStartWarnings {
			l.publishStartWarnings(sys.Warnings)
		}
	}
	base := bus.Event{ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id}
	ev := SessionEventData{Seq: env.Seq, TS: env.TS, Dir: env.Dir, Method: res.Index.Method, Kind: res.Index.Kind, Summary: res.Index.Summary,
		ToolCallID: res.ToolCallID, Parent: res.Parent, Subagent: res.Subagent, Spawns: res.Spawns, ToolKind: res.ToolKind, ToolStatus: res.ToolStatus,
		ToolTitle: res.ToolTitle, Spawned: res.Spawned, Attachments: res.Attachments, From: res.From, Sulky: res.Sulky}
	if cmd != nil {
		ev.Command, ev.Cwd, ev.ExitCode, ev.StartedTS, ev.EndedTS = cmd.Command, cmd.Cwd, cmd.ExitCode, cmd.StartedTS, cmd.EndedTS
	}
	if res.Reviewer {
		ev.DecidedBy, ev.Rule = attention.DecidedByReviewer, res.ReviewerRisk
	}
	switch f := attention.FrameOf(env, res); res.Index.Kind {
	case attention.KindMessage, attention.KindThought:
		ev.Text, ev.MessageID = f.Chunk()
	case attention.KindToolCall, attention.KindToolUpdate, attention.KindSubagent, attention.KindPermission:
		ev.Files = f.Files()
	case attention.KindDecision:
		ev.MCP = decidedMCP
	}
	if res.Index.Kind == attention.KindPermission && res.Opened != nil {
		if text := attention.PermissionText(res.Index.Summary, res.Opened); text != res.Index.Summary {
			ev.Text = text
		}
		ev.MCP = res.Opened.MCP
	}
	if plan != nil {
		// The transcript's plan entry: a client puts the text on the plan
		// entry of the turn, or adds one (SessionEventData.Turn). A plan
		// update is that event itself; the request that carried a plan
		// comes after it, as in the transcript.
		if res.Index.Kind == attention.KindPlan {
			ev.Text, ev.Turn = plan.Text, plan.Turn
		} else {
			pe := base
			pe.Type, pe.Data = bus.SessionEvent, SessionEventData{Seq: env.Seq, TS: env.TS, Dir: env.Dir, Kind: attention.KindPlan, Text: plan.Text, Turn: plan.Turn}
			l.sup.Bus.Publish(pe)
		}
	}
	e := base
	e.Type, e.Data = bus.SessionEvent, ev
	l.sup.Bus.Publish(e)
	l.mu.Lock()
	snap := l.snapshot()
	l.mu.Unlock()
	if res.StatusChanged {
		e := base
		e.Type, e.Data = bus.SessionStateChanged, snap
		l.sup.Bus.Publish(e)
	}
	if res.SummaryChange {
		e := base
		e.Type, e.Data = bus.SessionSummary, snap.Summary
		l.sup.Bus.Publish(e)
	}
	if res.TurnChanged && !res.StatusChanged {
		e := base
		e.Type, e.Data = bus.SessionTurn, snap
		l.sup.Bus.Publish(e)
	}
	if res.Opened != nil {
		e := base
		e.Type, e.Data = bus.ApprovalOpened, toStoreApproval(l.id, res.Opened)
		l.sup.Bus.Publish(e)
	}
	if res.WaitsChanged {
		// The workspaces a wait of the agent's covers leave the inbox or
		// come back (Supervisor.Waits).
		e := base
		e.Type = bus.InboxChanged
		l.sup.Bus.Publish(e)
	}
	for _, a := range res.Agents {
		a.Prompt, a.Report, a.Paths = "", "", nil // session.subagents has them
		e := base
		e.Type, e.Data = bus.SessionSubagent, a
		l.sup.Bus.Publish(e)
	}
	if res.OptionsChanged {
		v := l.sup.view(l)
		if len(v.Options) > 0 {
			e := base
			e.Type, e.Data = bus.SessionOptionsChanged, v
			l.sup.Bus.Publish(e)
			if v.ApprovalsOff {
				e := base
				e.Type, e.Data = bus.Warning, "approvals are off: the agent's mode does not ask before edits and commands"
				l.sup.Bus.Publish(e)
			}
		}
	}
	for id, d := range res.Closed {
		e := base
		e.Type, e.Data = bus.ApprovalDecided, map[string]string{"id": id, "decision": d}
		l.sup.Bus.Publish(e)
	}
	if res.ReportChanged {
		l.mu.Lock()
		v := SessionReport{SessionID: l.id, ContextUsed: l.state.ContextUsed, ContextSize: l.state.ContextSize, Title: l.state.Title, CompactedAt: l.state.CompactedAt}
		if c := l.state.Cost; c != nil {
			v.Cost, v.CostCurrency = c.Amount, c.Currency
		}
		l.mu.Unlock()
		e := base
		e.Type, e.Data = bus.SessionReport, v
		l.sup.Bus.Publish(e)
	}
	if res.PlanChanged {
		l.mu.Lock()
		v := SessionPlan{SessionID: l.id, Plan: storePlan(l.state.Plan), PlanMarkdown: l.state.PlanMarkdown, LastPlan: storeLastPlan(l.state.LastPlan)}
		l.mu.Unlock()
		if v.Plan == nil {
			v.Plan = []store.PlanEntry{}
		}
		e := base
		e.Type, e.Data = bus.SessionPlan, v
		l.sup.Bus.Publish(e)
	}
	if res.CommandsChanged {
		l.mu.Lock()
		v := attention.CommandsView{SessionID: l.id, Commands: append([]acp.Command(nil), l.state.Commands...)}
		l.mu.Unlock()
		e := base
		e.Type, e.Data = bus.SessionCommandsChanged, v
		l.sup.Bus.Publish(e)
	}
}

func (s *Supervisor) onDisconnect(l *liveSession) {
	l.conn.Close()
	l.writer(WriterEvent{TS: time.Now().UnixMilli(), Drop: DropAll}) // a reattach reports what is still open
	s.mu.Lock()
	if s.live[l.id] == l {
		delete(s.live, l.id)
	}
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	l.mu.Lock()
	ended, abandoned := l.state.Ended, l.abandoned
	waits := l.live && len(l.state.Waits()) > 0
	l.mu.Unlock()
	if waits {
		// gone with it: what its wait covered is back in the inbox (until a
		// reattach finds the wait in the log again)
		s.Bus.Publish(bus.Event{Type: bus.InboxChanged, ProjectID: l.projectID, WorkspaceID: l.wsID, SessionID: l.id})
	}
	if ended || abandoned {
		return
	}
	// Shim went away without a harness_exit we saw: try to reattach (e.g.
	// newest-client-wins), otherwise finalise from the log.
	ws, err := s.Store.Workspace(l.wsID)
	if err == nil {
		for i := 0; i < 5; i++ {
			time.Sleep(200 * time.Millisecond)
			if _, err := os.Stat(s.Layout.ShimSocket(l.id)); err != nil {
				break
			}
			if _, err := s.attach(l.id, ws); err == nil {
				return
			}
		}
	}
	s.finalizeFromLog(l.id, reasonShimGone)
}

// abandon drops a live session on purpose (a failed attach, or the old
// connection of a session that is being reclaimed): close it, wait for its
// read loop, and make sure nobody reattaches or finalises on its behalf.
func (s *Supervisor) abandon(l *liveSession) {
	l.mu.Lock()
	l.abandoned = true
	l.mu.Unlock()
	l.conn.Close()
	select {
	case <-l.done:
	case <-time.After(abandonWait):
	}
	s.mu.Lock()
	if s.live[l.id] == l {
		delete(s.live, l.id)
	}
	s.mu.Unlock()
}

// clearOldShim makes sure no shim of an earlier run of session id is in
// the way of a new one. A socket nobody listens on (the shim was killed) is
// removed; a shim that lingers after its harness exited is told to go. A
// shim whose harness still runs is an error: one session never gets two
// harnesses.
func (s *Supervisor) clearOldShim(id string) error {
	sock := s.Layout.ShimSocket(id)
	if _, err := os.Stat(sock); err != nil {
		return nil
	}
	c, err := net.DialTimeout("unix", sock, staleShimIO)
	if err != nil {
		s.Log.Info("removing stale shim socket", "session", id, "err", err)
		if err := os.Remove(sock); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	enc := json.NewEncoder(c)
	_ = c.SetWriteDeadline(time.Now().Add(staleShimIO))
	// FromSeq past the end: nothing to replay, just say goodbye.
	_ = enc.Encode(shim.ClientMsg{Op: "hello", FromSeq: math.MaxInt64, Protocol: shim.Protocol})
	_ = enc.Encode(shim.ClientMsg{Op: "close"})
	go func() { _, _ = io.Copy(io.Discard, c); c.Close() }()
	for range staleShimPolls {
		if _, err := os.Stat(sock); err != nil {
			return nil
		}
		time.Sleep(staleShimPoll)
	}
	c.Close()
	return fmt.Errorf("the previous harness of session %s is still running – stop it first", id)
}

// ---- recovery ----

// RecoverWorkers is how many sessions Recover reattaches at once: each
// replays its log, so many sessions one after the other slow a start.
var RecoverWorkers = 8

// Recover marks every open session as being reattached and returns
// reattach, which reattaches to their shims, several at a time, each under
// its workspace's lock (a start, reclaim or handoff there waits for it).
// Sessions whose shim is gone are finalised from their event log. Until a
// session is done, get and Recovering report it as being reattached. The
// daemon calls Recover before the API serves and reattach after it does:
// marked any later, a client could see an open session as neither live
// nor being reattached, and its stale row as the truth.
func (s *Supervisor) Recover() (reattach func(), err error) {
	open, err := s.Store.OpenSessions()
	if err != nil {
		return nil, err
	}
	var todo []store.Session
	s.mu.Lock()
	s.recovering = map[string]bool{}
	for _, sess := range open {
		if sess.Driver == "sulky" || sess.Driver == "external" {
			todo = append(todo, sess)
			s.recovering[sess.ID] = true
		}
	}
	s.mu.Unlock()
	return func() {
		jobs := make(chan store.Session)
		var wg sync.WaitGroup
		for range min(RecoverWorkers, len(todo)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for sess := range jobs {
					s.recoverOne(sess)
					s.mu.Lock()
					delete(s.recovering, sess.ID)
					s.mu.Unlock()
				}
			}()
		}
		for _, sess := range todo {
			jobs <- sess
		}
		close(jobs)
		wg.Wait()
	}, nil
}

func (s *Supervisor) recoverOne(sess store.Session) {
	unlock, _ := s.LockWorkspace(context.Background(), sess.WorkspaceID)
	defer unlock()
	sess, err := s.Store.Session(sess.ID)
	if err != nil || sess.EndedAt != 0 {
		return
	}
	// A completed handoff records the harness exit before returning a
	// resume command. An open external row is an interrupted handoff.
	if sess.Driver == "external" {
		if err := s.Store.SetDriver(sess.ID, "sulky"); err != nil {
			s.Log.Error("recover interrupted handoff", "session", sess.ID, "err", err)
			return
		}
	}
	ws, err := s.Store.Workspace(sess.WorkspaceID)
	if err != nil {
		s.Log.Error("recover: workspace", "session", sess.ID, "err", err)
		return
	}
	if _, err := os.Stat(s.Layout.ShimSocket(sess.ID)); err == nil {
		if _, err := s.attachWait(sess.ID, ws, recoverAttachTimeout); err == nil {
			s.Log.Info("recovered session", "session", sess.ID, "workspace", ws.Ref())
			return
		} else {
			s.Log.Warn("recover: attach failed", "session", sess.ID, "err", err)
		}
	}
	s.finalizeFromLog(sess.ID, reasonShimNotRunning)
}

// Recovering is the number of sessions Recover has not finished with.
func (s *Supervisor) Recovering() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.recovering)
}

// finalizeFromLog folds the full event log and marks the session ended.
func (s *Supervisor) finalizeFromLog(id, reason string) {
	sess, err := s.Store.Session(id)
	if err != nil {
		return
	}
	st := attention.New(id, sess.CreatedAt)
	batch := store.Apply{SessionID: id, Closed: map[string]string{}}
	l := &liveSession{sup: s, id: id, state: st, indexed: sess.LastEventSeq}
	var lastTS int64
	rerr := eventlog.Read(s.Layout.Events(id), 0, func(e eventlog.Envelope) error {
		lastTS = e.TS
		res := st.Fold(e)
		l.collect(&batch, e, res)
		return nil
	})
	l.writeNoted()
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		// The state below is then only as good as the readable part of the
		// log; say so instead of presenting it as the whole truth.
		s.Log.Error("finalize: event log", "session", id, "err", rerr)
		reason = fmt.Sprintf("%s; event log unreadable: %v", reason, rerr)
		st.LastError = reason
		st.LastErrorMessage = nil
	}
	if !st.Ended {
		st.Ended = true
		st.EndTurn()
		for _, a := range st.Approvals {
			batch.Closed[a.ID] = "cancelled"
		}
		switch lastError, m, withSystem := s.endedWithSystem(lastTS); {
		case st.Status == attention.Stopped:
			if st.LastError == "" {
				st.LastError = reason
			}
		case rerr == nil && st.Status != attention.Error && withSystem:
			// the shim went down with the system before it could log the
			// harness's exit
			st.Status, st.Since = attention.Stopped, lastTS
			st.LastError, st.LastErrorMessage = lastError, m
		default:
			if st.LastError == "" {
				st.LastError = reason
			}
			st.Status = attention.Error
			st.Since = time.Now().UnixMilli()
		}
	} else if rerr == nil && st.Status == attention.Error && st.LastErrorMessage != nil && st.LastErrorMessage.ID == msg.HarnessExited {
		// the shim logged the exit while no daemon watched
		if lastError, m, ok := s.endedWithSystem(st.Since); ok {
			st.Status = attention.Stopped
			st.LastError, st.LastErrorMessage = lastError, m
		}
	}
	batch.Progress = l.progress()
	if err := s.Store.Apply(batch); err != nil {
		s.Log.Error("finalize", "session", id, "err", err)
	}
	ws, _ := s.Store.Workspace(sess.WorkspaceID)
	s.Bus.Publish(bus.Event{Type: bus.SessionStateChanged, ProjectID: ws.ProjectID, WorkspaceID: ws.ID, SessionID: id, Data: l.snapshot()})
}

func (s *Supervisor) failSession(id, reason string) {
	if err := s.Store.Apply(store.Apply{SessionID: id, Progress: &store.SessionProgress{
		State: attention.Error, StateSince: time.Now().UnixMilli(), LastError: reason, Ended: true,
	}}); err != nil {
		s.Log.Error("fail session", "session", id, "err", err)
	}
}

// ---- commands ----

var errNotLive = errors.New("session is not connected (ended or shim gone)")

func (s *Supervisor) get(id string) (*liveSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.live[id]; ok {
		return l, nil
	}
	if s.recovering[id] {
		return nil, errRecovering
	}
	return nil, errNotLive
}

var errRecovering = errors.New("the daemon is reattaching this session after a restart – try again in a moment")

func (s *Supervisor) checkDriver(id string) error {
	sess, err := s.Store.Session(id)
	if err != nil {
		return err
	}
	if sess.Driver != "sulky" {
		return fmt.Errorf("session %s is driven externally (%s) – reclaim it first", id, sess.Driver)
	}
	return nil
}

// Prompt sends a user message to an idle session.
func (s *Supervisor) Prompt(id, text string, atts []attention.Attachment) error {
	return s.PromptFrom(id, text, atts, nil)
}

// PromptFrom is Prompt for a prompt an agent sends through sulky (from;
// nil: the person). The log names the agent, the agent gets the prompt
// alone.
func (s *Supervisor) PromptFrom(id, text string, atts []attention.Attachment, from *attention.EntryFrom) error {
	if err := s.checkDriver(id); err != nil {
		return err
	}
	l, err := s.get(id)
	if err != nil {
		return err
	}
	ws, err := s.Store.Workspace(l.wsID)
	if err != nil {
		return err
	}
	prep, err := prepareAttachments(atts, s.attachEnv(ws))
	if err != nil {
		return err
	}
	return s.promptPrepared(l, text, prep, from, false)
}

// attachEnv is what a workspace's attachments are read against.
func (s *Supervisor) attachEnv(ws store.Workspace) attachEnv {
	return attachEnv{roots: workspaceRoots(ws), wsID: ws.ID, terminal: s.Terminal}
}

// workspaceRoots are the directories whose files count as inside the
// workspace for attachments.
func workspaceRoots(ws store.Workspace) []string {
	roots := []string{ws.Path}
	for _, r := range ws.Repos {
		roots = append(roots, r.Path)
	}
	return roots
}

// promptPrepared sends a prompt. first is Start's first prompt: the session
// is still starting then (markFirstPrompt), which refuses any other.
func (s *Supervisor) promptPrepared(l *liveSession, text string, atts []prepared, from *attention.EntryFrom, first bool) error {
	l.mu.Lock()
	st, acpID, open, caps := l.state.Status, l.state.ACPSessionID, l.state.PromptOpen(), l.state.PromptCaps
	l.mu.Unlock()
	switch {
	case st == attention.Starting && !first, open && (st == attention.Running || st == attention.NeedsApproval):
		// Work the agent does on its own (a background subagent, a run it
		// started after one) does not block a prompt: the agent queues it.
		return &BusyError{ID: l.id, State: st}
	case st == attention.Stopped:
		return fmt.Errorf("session %s is stopped", l.id)
	}
	if acpID == "" {
		return fmt.Errorf("session %s has no ACP session yet", l.id)
	}
	// A fork of an agent that cannot fork: its first prompt carries the
	// transcript (until it went out, also across a restart).
	pre, prePath, hasPre := s.forkTranscript(l.id)
	if hasPre {
		atts = append([]prepared{pre}, atts...)
	}
	blocks, err := promptBlocks(text, atts, caps)
	if err != nil {
		return err
	}
	params := acp.PromptParams{SessionID: acpID, Prompt: blocks, Meta: from.Meta()}
	// The shim drops a frame over shim.MaxFrame (and the connection with
	// it); refuse well before, whatever the text holds.
	if b, _ := json.Marshal(params); len(b) > shim.MaxFrame/2 {
		return fmt.Errorf("the prompt is too large (%d MB)", len(b)>>20)
	}
	l.mu.Lock()
	if l.stopping {
		l.mu.Unlock()
		return fmt.Errorf("session %s is being stopped", l.id)
	}
	if l.handoff {
		// checked under the lock Handoff sets it with: checkDriver read the
		// store before the switch to external
		l.mu.Unlock()
		return fmt.Errorf("session %s is being handed off", l.id)
	}
	if l.prompting || l.state.PromptOpen() {
		l.mu.Unlock()
		return &BusyError{ID: l.id, State: attention.Running}
	}
	l.prompting = true
	l.mu.Unlock()
	if s.BeforePrompt != nil {
		s.BeforePrompt(l.wsID, l.id)
	}
	if _, err = l.acp.Start(acp.MethodSessionPrompt, params); err != nil {
		l.mu.Lock()
		l.prompting = false
		l.mu.Unlock()
	} else if hasPre {
		_ = os.Remove(prePath)
	}
	return err
}

// Busy reports whether a prompt of the session is on its way or its turn
// runs: the store's state shows it only once the fold's batch is written.
func (s *Supervisor) Busy(id string) bool {
	l, err := s.get(id)
	if err != nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.prompting || l.state.PromptOpen()
}

// BusyError refuses a prompt while the session is in a turn (or one is
// on its way): it can be sent again once the turn ends.
type BusyError struct{ ID, State string }

func (e *BusyError) Error() string {
	return fmt.Sprintf("session %s is %s – wait for the turn to end or cancel it", e.ID, e.State)
}

// CheckAttachments checks attachments for a session's workspace as a
// prompt would, without sending anything.
func (s *Supervisor) CheckAttachments(id string, atts []attention.Attachment) error {
	if len(atts) == 0 {
		return nil
	}
	l, err := s.get(id)
	if err != nil {
		return err
	}
	ws, err := s.Store.Workspace(l.wsID)
	if err != nil {
		return err
	}
	_, err = prepareAttachments(atts, s.attachEnv(ws))
	return err
}

// Cancel aborts the current turn and cancels open permission requests.
func (s *Supervisor) Cancel(id string) error {
	if err := s.checkDriver(id); err != nil {
		return err
	}
	l, err := s.get(id)
	if err != nil {
		return err
	}
	return s.cancel(l)
}

func (s *Supervisor) cancel(l *liveSession) error {
	l.mu.Lock()
	acpID := l.state.ACPSessionID
	var open []*attention.OpenApproval
	for _, a := range l.state.Approvals {
		open = append(open, a)
	}
	l.mu.Unlock()
	if acpID != "" {
		if err := l.acp.Notify(acp.MethodSessionCancel, acp.CancelParams{SessionID: acpID}); err != nil {
			return err
		}
	}
	for _, a := range open {
		_ = s.Store.DecideApproval(a.ID, "cancelled", "", "user", nil)
		respondCancelled(l, a)
	}
	return nil
}

// ErrNoSubagent: the session has no subagent of that id.
var ErrNoSubagent = errors.New("no subagent")

// CancelSubagent cancels one subagent of a session: session/cancel with
// its child session, which the harness must offer
// (Subagent.Cancellable; Claude with the child-session protocol). The
// agent's own turn goes on; only the requests of that subagent and of the
// subagents it started are answered cancelled (docs/spikes/claude-code.md).
func (s *Supervisor) CancelSubagent(id, subagent string) error {
	if err := s.checkDriver(id); err != nil {
		return err
	}
	l, err := s.get(id)
	if err != nil {
		return err
	}
	l.mu.Lock()
	a, tree, ok := l.state.SubagentTree(subagent)
	var open []*attention.OpenApproval
	for _, ap := range l.state.Approvals {
		// its own requests and those of the subagents it started, which
		// end with it
		if ok && (a.Session != "" && ap.Session == a.Session || tree[ap.SubagentID]) {
			open = append(open, ap)
		}
	}
	l.mu.Unlock()
	switch {
	case !ok:
		return fmt.Errorf("%w %s in session %s", ErrNoSubagent, subagent, id)
	case a.Ended():
		return fmt.Errorf("subagent %s has ended (%s)", a.ID, a.Status)
	case !a.Cancellable || a.Session == "":
		return fmt.Errorf("the harness offers no way to cancel subagent %s alone – cancel the session's turn instead", a.ID)
	}
	if err := l.acp.Notify(acp.MethodSessionCancel, acp.CancelParams{SessionID: a.Session}); err != nil {
		return err
	}
	for _, ap := range open {
		_ = s.Store.DecideApproval(ap.ID, "cancelled", "", "user", nil)
		respondCancelled(l, ap)
	}
	return nil
}

// Stop cancels the turn and terminates the harness; the shim then exits.
func (s *Supervisor) Stop(id string) error {
	l, err := s.get(id)
	if err != nil {
		if errors.Is(err, errRecovering) {
			return err
		}
		sess, serr := s.Store.Session(id)
		if serr != nil {
			return serr
		}
		if sess.EndedAt == 0 {
			s.finalizeFromLog(id, "stopped while disconnected")
			return nil
		}
		return s.Dismiss(id)
	}
	l.mu.Lock()
	ended := l.state.Ended
	l.mu.Unlock()
	if ended {
		// The harness exited (a crash shows as error) and its shim is on
		// its way out, but the read loop may still write the exit's state.
		// Once it has, the stop dismisses the session like any ended one;
		// a terminate would reach no harness and change nothing.
		_ = l.sendMsg(shim.ClientMsg{Op: "close"}) // stop lingering
		go func() {
			select {
			case <-l.done:
			case <-time.After(dismissWait):
			}
			if err := s.Dismiss(id); err != nil {
				s.Log.Warn("stop of an ended session", "session", id, "err", err)
			}
		}()
		return nil
	}
	_ = s.cancel(l)
	return l.sendMsg(shim.ClientMsg{Op: "terminate"})
}

// StopIf is Stop for a caller that decided from an earlier look at the
// session (the store, read before a slow check): refuse gets the live
// state under the session's lock – the status with its overlays, and busy
// when a prompt is on its way or its turn runs – and the stop goes ahead
// only if it returns nil, else StopIf returns its error. No prompt goes out
// between that look and the stop; one sent meanwhile is refused. A session
// that is not live (or has ended) runs no agent to race: Stop decides.
func (s *Supervisor) StopIf(id string, refuse func(state string, busy bool) error) error {
	l, err := s.get(id)
	if err != nil {
		return s.Stop(id)
	}
	l.mu.Lock()
	if !l.state.Ended {
		st, _ := l.status()
		if err := refuse(st, l.prompting || l.state.PromptOpen()); err != nil {
			l.mu.Unlock()
			return err
		}
		l.stopping = true
	}
	l.mu.Unlock()
	// Once Stop has queued the terminate, a later prompt queues behind it.
	err = s.Stop(id)
	l.mu.Lock()
	l.stopping = false
	l.mu.Unlock()
	return err
}

// Decide answers an open approval. decision: allow_once | allow_always |
// reject_once | reject_always | allow | reject; optionID, if set, picks one
// option by id (an agent may offer two of one kind). Leaving plan mode for
// a mode that does not ask (Claude's allow_always answers to "Approve
// Plan") needs confirm in a guarded project, like session.configure.
func (s *Supervisor) Decide(approvalID, decision, optionID string, confirm bool) (store.Approval, error) {
	a, err := s.Store.Approval(approvalID)
	if err != nil {
		return a, err
	}
	if a.Decision != "" {
		return a, fmt.Errorf("approval %s already decided (%s)", a.ID, a.Decision)
	}
	if a.Question != nil {
		return a, fmt.Errorf("approval %s is a question: answer it (approval.answer)", a.ID)
	}
	if err := s.checkDriver(a.SessionID); err != nil {
		return a, err
	}
	l, err := s.get(a.SessionID)
	if err != nil {
		return a, err
	}
	var opts []acp.PermissionOption
	_ = json.Unmarshal([]byte(a.Options), &opts)
	if a.ToolKind == "switch_mode" && !confirm {
		kind := decision
		for _, o := range opts {
			if o.OptionID == optionID {
				kind = o.Kind
			}
		}
		if _, guarded := s.guard(l.projectID, l.harness); guarded && kind == acp.PermAllowAlways {
			return a, &ConfirmError{Msg: fmt.Sprintf("this answer switches the session to a mode that does not ask, and project %s has approvals = \"ask\" – confirm, or allow once to keep approving", l.projectID)}
		}
	}
	if _, err := s.respondApproval(l, a.ID, json.RawMessage(a.RPCID), opts, decision, optionID, "user", nil); err != nil {
		return a, err
	}
	return s.Store.Approval(a.ID)
}

// Answer answers an open question: action accept with the answers by
// field id (acp.Question.ValidateAnswer checks them), or decline. A stop of
// the turn cancels a question instead (Cancel).
func (s *Supervisor) Answer(approvalID, action string, content map[string]any) (store.Approval, error) {
	a, err := s.Store.Approval(approvalID)
	if err != nil {
		return a, err
	}
	if a.Decision != "" {
		return a, fmt.Errorf("approval %s already decided (%s)", a.ID, a.Decision)
	}
	if a.Question == nil {
		return a, fmt.Errorf("approval %s is a permission request, not a question: decide it (approval.decide)", a.ID)
	}
	res := acp.ElicitationResult{Action: action}
	decision, words := "", ""
	switch action {
	case acp.ElicitAccept:
		if res.Content, err = a.Question.ValidateAnswer(content); err != nil {
			return a, err
		}
		decision, words = attention.DecisionAnswered, a.Question.AnswerText(res.Content)
	case acp.ElicitDecline:
		decision = attention.DecisionDeclined
	default:
		return a, fmt.Errorf("action %q: want accept or decline", action)
	}
	if err := s.checkDriver(a.SessionID); err != nil {
		return a, err
	}
	l, err := s.get(a.SessionID)
	if err != nil {
		return a, err
	}
	raw, _ := json.Marshal(res.Content)
	if res.Content == nil {
		raw = nil
	}
	if err := s.Store.AnswerQuestion(a.ID, decision, words, string(raw), "user"); err != nil {
		return a, err
	}
	if err := l.acp.Respond(json.RawMessage(a.RPCID), res); err != nil {
		_ = s.Store.ReopenApproval(a.ID)
		return a, err
	}
	return s.Store.Approval(a.ID)
}

// Close detaches from all shims without stopping them.
func (s *Supervisor) Close() {
	s.mu.Lock()
	if !s.closed {
		close(s.stop)
	}
	s.closed = true
	ls := make([]*liveSession, 0, len(s.live))
	for _, l := range s.live {
		ls = append(ls, l)
	}
	s.mu.Unlock()
	until := time.Now().Add(time.Second)
	for _, l := range ls {
		l.drain(until)
	}
	for _, l := range ls {
		l.conn.Close()
	}
	s.wg.Wait()
}

// planWindows turns a rate limit report into the windows it describes: the
// one named at the top, then every one in unifiedWindows (with its
// utilization; for the same window it is written last, so it wins).
func planWindows(rl *acp.RateLimit, ts int64) []store.PlanWindow {
	var out []store.PlanWindow
	if rl.Window != "" {
		out = append(out, claudeLimit(store.PlanWindow{Window: rl.Window, Status: rl.Status, Utilization: rl.Utilization, ResetsAt: rl.ResetsAt,
			OverageStatus: rl.OverageStatus, UsingOverage: rl.UsingOverage, Surpassed: rl.Surpassed, TS: ts}))
	}
	names := make([]string, 0, len(rl.UnifiedWindows))
	for n := range rl.UnifiedWindows {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w := rl.UnifiedWindows[n]
		pw := store.PlanWindow{Window: n, Status: cmp.Or(w.Status, rl.Status), Utilization: w.Utilization, ResetsAt: w.ResetsAt, TS: ts}
		if n == rl.Window {
			pw.OverageStatus, pw.UsingOverage, pw.Surpassed = rl.OverageStatus, rl.UsingOverage, rl.Surpassed
			pw.ResetsAt = cmp.Or(pw.ResetsAt, rl.ResetsAt)
		}
		out = append(out, claudeLimit(pw))
	}
	return out
}

// claudeModelWeeks are Claude's weeks of one model: limits of their own
// beside the account's main one, under the window names Claude gives them.
var claudeModelWeeks = map[string][2]string{
	"seven_day_opus":   {"opus", "Opus"},
	"seven_day_sonnet": {"sonnet", "Sonnet"},
}

// claudeLimit names the limit and length of a window Claude reports.
func claudeLimit(w store.PlanWindow) store.PlanWindow {
	if l, ok := claudeModelWeeks[w.Window]; ok {
		w.Limit, w.LimitName = l[0], l[1]
	}
	w.WindowSecs = store.WindowLength(w.Window)
	return w
}
