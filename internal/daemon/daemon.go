// Package daemon wires config, store, workspace manager, supervisor, bus and
// API together.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/hostid"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/notify"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/service"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/workspace"
)

// Version of the daemon binary (set via -ldflags).
var Version = "dev"

type Options struct {
	Layout      paths.Layout
	ShimCommand []string // default: [os.Executable(), "shim"]
	Log         *slog.Logger
	// Ready, if set, is closed once the API socket accepts connections.
	Ready chan struct{}
	// LogFile is the file the daemon's own output goes to (sulky daemon
	// --log), which system.log reads; "" when it writes to its terminal.
	LogFile string
}

type Daemon struct {
	opts  Options
	log   *slog.Logger
	store *store.Store
	bus   *bus.Bus
	ws    *workspace.Manager
	sup   *supervisor.Supervisor
	api   *api.Server
	terms *terminal.Manager

	// conflicts is published, never edited: conflictSnapshot hands the map
	// itself to status, workspace.conflicts and the ConflictsChanged event,
	// which encode it after conflictMu is released. checkGit replaces it
	// whole; anything else that wants to change it must copy it first.
	conflictMu sync.Mutex
	conflicts  map[string][]workspace.Conflict // by workspace ref
	conflictAt int64
	// gitFacts: the last git check per workspace id and repo id (ahead,
	// behind, change size), merged into workspaces the API returns. Its
	// outer map and gitRevisions may be edited in place under conflictMu
	// (and gitCheckMu, which checkGit holds while it reads its own copy):
	// readers take only an inner map out, and checkGit never edits an
	// inner map once published.
	gitFacts     map[string]map[string]store.WorkspaceRepo
	gitRevisions map[string]int64 // by workspace id, published with its Git facts
	gitRevision  int64            // incremented once per completed check
	// The git check itself: one at a time (gitCheckMu); the last diff per
	// workspace id, so a kick re-diffs only its workspace.
	gitCheckMu sync.Mutex
	gitDiffs   map[string][]workspace.RepoDiff
	// gitKick wakes the git loop for the workspaces in gitPending (a turn
	// ended there).
	gitKick    chan struct{}
	gitKickMu  sync.Mutex
	gitPending map[string]bool
	// mergedCache keeps the head commit of merged pull requests by
	// "<workspace>/<repo>#<number>": merged is final, so the forge is
	// asked once.
	mergedCache sync.Map
	// prSeen records what the pull request poll last saw for a pull
	// request (prSeenEntry), by the same key: the auto-archive sweep runs
	// right after the poll, and a pull request the poll saw open or closed
	// moments ago is not merged, so the sweep's mergedHeads does not ask
	// the forge again; what the person asks for always asks live. An
	// answer older than prSeenTTL is asked again.
	prSeen sync.Map
	// originTips and prHeads are what the forge last said, read again on
	// every pull request pass (prLoop), so they are not folded state and
	// not in events.jsonl: originTips by "<workspace>/<repo>" the tip of
	// its base branch (originTip), prHeads by "<workspace>/<repo>#<number>"
	// the head commit of its open pull request. The git check compares
	// them with the local refs (movedFacts); a change kicks it.
	originTips sync.Map
	prHeads    sync.Map
	// compareWant and compareCounts hold the commit counts behind the
	// origin_new and branch_new hints, read from the forge (Forge.Compare)
	// and rebuilt after a restart like the two above: compareWant by
	// "<workspace>/<repo>/<origin|branch>" the comparison the git check
	// needs (compareWant), compareCounts by comparison (compareKey) the
	// answer. A count never changes for the same two commits, so it is
	// read once; counts nobody wants any more are dropped.
	// compareFailed remembers, by the same compareKey, when a comparison
	// failed (too large an answer, commits the forge does not know): it is
	// not asked again for compareFailTTL, not at the end of every pass.
	compareWant   sync.Map
	compareCounts sync.Map
	compareFailed sync.Map
	// forgeReadAt: when each forge account (by keychainAccount) was last
	// read successfully, unix ms, for api.ForgeAccount.CheckedAt.
	forgeReadAt sync.Map
	// remotes keeps the host of each repo path's origin (remoteEntry):
	// status and workspace.list name every repo's forge, and reading the
	// remote is a git process.
	remotes sync.Map
	// actLogs caches the activity log of each repo (activity.go): the
	// Activity tab asks project.activity at least once a second, and the
	// cache spares a git log per repo on each answer.
	actLogs activityLogCache
	// snapMu serialises the snapshots of a workspace (by id), so the
	// chain on its snapshot ref stays in the order they were taken.
	snapMu sync.Map
	// spawnMu serialises workspace.spawn per planner workspace (by id),
	// so two starts at once cannot both pass max_agent_workspaces.
	spawnMu sync.Map
	// prBusy holds the workspaces (by id) whose pull requests are being
	// opened: a second open of the same workspace is refused, not queued.
	prBusy sync.Map
	// snaps counts the snapshots in flight: a stopping daemon waits for
	// their git children (bounded by snapshotWait), which would otherwise
	// go on writing into the repos after it exited. snapGate guards snaps
	// against an Add after the wait began; snapStop refuses new ones.
	snaps    sync.WaitGroup
	snapGate sync.RWMutex
	snapStop bool
	// optionsCache: by harness name, the fold of its newest session
	// (*optionsFold), so harness.list folds only what the log gained.
	optionsCache sync.Map
	// keychainSeen: whether keychain items exist, for keychainTTL, so
	// harness.list does not run /usr/bin/security per harness each time.
	keychainSeen presenceCache
	// keys is where API keys and forge tokens are kept (internal/keystore):
	// the store `[daemon] key_store` names, chosen at each use.
	keys *keystore.Manager
	// probes: the options of harnesses that never ran a session, read by
	// starting them once without a prompt (probe.go).
	probes probes
	// transcripts: per session, the transcript folded so far, so
	// session.transcript reads only what the log gained since.
	transcripts transcriptCache
	// files: the file index per workspace and the hashing of what the
	// agents read (files.go); termSizes: the size each connection asks
	// for per terminal (termsize.go).
	files fileState
	// blobHashes holds the hashes of files being downloaded in chunks.
	blobHashes workspace.HashCache
	termSizes  termSizes
	// shell: the tool calls that can change files, to tell which files an
	// execute call wrote (shellwrites.go).
	shell shellState

	attachMu sync.Mutex
	attached map[*api.Conn]map[string]*attachment // terminal streams per client
	// connHooks: the per-connection clean-up already registered (connOnce).
	connHooks sync.Map
	// logFollows: system.log follows by follow_id (systemlog.go).
	logFollows logFollows

	cfgMu    sync.RWMutex
	cfg      *config.Config
	reloadMu sync.Mutex // one reload at a time: load, sync and swap belong together

	setupMu  sync.Mutex
	setupGen map[string]int // by workspace id: newest setup run

	ctx context.Context // the daemon's run; ends when it stops

	basePath string // PATH the daemon was started with, used without [daemon] path
	// helperDir is the folder of the daemon's binary when it runs from an
	// app bundle (sulky.app/Contents/Helpers), else "": workspace scripts
	// and shells get it on their PATH, so `sulky` works there without the
	// /usr/local/bin link.
	helperDir string

	claimMu sync.Mutex
	claims  map[*api.Conn]bool // connections that show notifications themselves (notify.claim)

	notifier *notify.Notifier // set before the API serves

	queueKick chan struct{} // a prompt was held back: look at the queue
	holdKick  chan struct{} // an inbox hold was set or may have ended
	prKick    chan struct{} // a pull request was opened: ask the forge about it
	// compareKick: a comparison was wanted that no pass has answered yet;
	// prLoop then runs checkCompares alone, without the pull request pass.
	compareKick chan struct{}
	// sweepKick: workspaces may have landed or rested long enough: the
	// auto-archive sweep (autoarchive.go) looks again.
	sweepKick chan struct{}

	limits *limiter // when harnesses were asked for their plan windows (limits.go)

	refs *refWatch // the clients that want a workspace's refs watched (refwatch.go)

	editors editorCache // the editors installed on this machine (editor.go)

	// clones: the project.clone runs in progress (clone.go); cloneTimeout
	// bounds one (0: workspace.CloneTimeout).
	clones       cloneRuns
	cloneTimeout time.Duration
	uploads      *uploads // the files clients are sending to workspaces (uploads.go)

	// archiveGate is SULKY_TEST_ARCHIVE_GATE, for tests only: archive
	// holds between its checks and the agent's stop (archiveHold).
	archiveGate string
}

// Run starts the daemon and blocks until ctx is cancelled. Shims are left
// running on exit.
func Run(ctx context.Context, opts Options) error {
	// SIGHUP is taken first thing: its default action ends the process, and
	// systemd's Restart=on-failure counts that as a clean exit and does not
	// bring the daemon back. A HUP during start-up (a reload right after a
	// restart) waits here and reloads once the daemon runs.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	l := opts.Layout
	if err := l.Ensure(); err != nil {
		return err
	}
	if err := paths.CheckSocket(l.ShimSocket(strings.Repeat("x", ids.Len))); err != nil { // longest shim socket path
		return err
	}
	unlock, err := lock(l.LockFile())
	if err != nil {
		return err
	}
	defer unlock()

	// The machine id and home are read once, starting now: ioreg takes
	// ~30 ms on macOS (up to its 5 s timeout), which overlaps the rest of
	// the start-up instead of delaying it; the first api.version waits for
	// it only if it is still running.
	go hostid.Identity()

	// The system-end read (syslog on macOS, ~22 ms, up to 5 s) starts here
	// and overlaps the rest of the start-up, the project sync above all;
	// its result is waited for only where it is first needed, before
	// SettleSystemEnds below.
	ends := make(chan []service.SystemEnd, 1)
	go func() { ends <- service.SystemEnds(ctx) }()

	if len(opts.ShimCommand) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		opts.ShimCommand = []string{exe, "shim"}
	}
	st, err := store.Open(l.DB())
	if err != nil {
		return err
	}
	defer st.Close()

	d := &Daemon{opts: opts, log: opts.Log, store: st, bus: bus.New(), basePath: os.Getenv("PATH"), gitKick: make(chan struct{}, 1), queueKick: make(chan struct{}, 1),
		holdKick: make(chan struct{}, 1), prKick: make(chan struct{}, 1), compareKick: make(chan struct{}, 1), sweepKick: make(chan struct{}, 1), limits: newLimiter(), refs: newRefWatch(), uploads: newUploads()}
	d.keys = &keystore.Manager{Setting: func() string { return d.config().Daemon.KeyStore }, Dir: keystore.DirFor(l.Home), GOOS: runtime.GOOS}
	d.ws = &workspace.Manager{Layout: l, Store: st}
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		d.helperDir = bundleHelperDir(exe)
	}
	if err := d.reload(); err != nil {
		if d.config() == nil {
			return err // config unreadable
		}
		d.log.Error("project sync", "err", err)
	}
	supervisor.Version = Version
	d.sup = &supervisor.Supervisor{
		Layout: l, Store: st, Bus: d.bus, Config: d.config, ShimCommand: opts.ShimCommand, Log: opts.Log, Keychain: d.keys,
		BeforePrompt: func(wsID, sessionID string) { d.snapshot(wsID, sessionID, store.SnapshotStart, 0) },
		OnTurnEnd: func(wsID, sessionID string, seq int64) {
			d.dropFileIndex(wsID)
			d.snapshotLater(wsID, sessionID, store.SnapshotEnd, seq)
		},
		OnFilesSeen: d.filesSeen,
		OnWriter:    d.onWriter,
		Terminal:    d.terminalOutput,
	}
	d.archiveGate = testhook.Get("SULKY_TEST_ARCHIVE_GATE")
	if t := testhook.Duration("SULKY_TEST_CLONE_TIMEOUT"); t > 0 {
		d.cloneTimeout = t // tests: a clone that hangs ends soon
	}
	// tests: how long an attach's replay may read nothing, and a pause
	// before each replayed envelope, for a replay that outlasts that limit
	for k, v := range map[string]*time.Duration{"SULKY_TEST_REPLAY_IDLE": &d.sup.ReplayIdle, "SULKY_TEST_REPLAY_PACE": &d.sup.ReplayPace} {
		if t := testhook.Duration(k); t > 0 {
			*v = t
		}
	}
	// Without its hooks an agent's own commits name no session; that is
	// all that is lost.
	if err := supervisor.WriteGitHooks(l.GitHooks()); err != nil {
		d.log.Error("git hooks", "dir", l.GitHooks(), "err", err)
	} else {
		d.sup.GitHooks = l.GitHooks()
	}
	nctx, stopNotify := context.WithCancel(ctx)
	defer stopNotify()
	d.ctx = nctx
	d.sup.Init()
	watchSetups := d.initRuntime()
	defer d.terms.Detach() // terminals keep running in their shims

	d.notifier = &notify.Notifier{Store: st, Bus: d.bus, Config: d.config, Log: d.log, Shown: d.claimed, Held: d.heldByWait, App: bundleAppExecutable(d.helperDir), NtfyToken: d.ntfyToken}
	if v := testhook.Duration("SULKY_TEST_NOTIFY_SETTLE"); v > 0 {
		// tests: the fake agent and its policies answer in milliseconds, but
		// a policy-approved permission still must not ping
		d.notifier.Settle = max(v, 300*time.Millisecond)
	}

	// Sessions the Mac took down when it shut down or logged the person
	// out are stopped, not in error: settled before any client or the
	// notifier sees them. Recover applies the same rule to the sessions it
	// finalises. The read started at the beginning of Run; wait for it here.
	d.sup.SystemEnds = <-ends
	d.sup.SettleSystemEnds()

	// The API serves before the sessions are reattached: with many of them
	// (each replays its log) a client would otherwise wait for all. They
	// are marked as being reattached before it serves.
	reattach, err := d.sup.Recover()
	if err != nil {
		d.log.Error("recover", "err", err)
		reattach = func() {}
	}
	_ = os.Remove(l.APISocket())
	ln, err := net.Listen("unix", l.APISocket())
	if err != nil {
		return err
	}
	_ = os.Chmod(l.APISocket(), 0o600)
	d.api = api.NewServer(d.bus, d.log)
	d.register()
	serveErr := make(chan error, 1)
	go func() { serveErr <- d.api.Serve(ctx, ln) }()
	reattach()
	watchSetups() // may start held sessions: only now (see initRuntime)
	if _, shown, err := d.leftovers(d.config()); err == nil && len(shown) > 0 {
		d.log.Warn("sessions of projects no longer in config.toml keep running; sulky doctor lists them", "sessions", strings.Join(shown, ", "))
	}

	// loops tracks the background loops so Run can wait for them at stop;
	// nctx ends them.
	var loops sync.WaitGroup
	track := func(fn func()) {
		loops.Add(1)
		go func() { defer loops.Done(); fn() }()
	}
	track(func() {
		for {
			select {
			case <-nctx.Done():
				return
			case <-hup:
				if err := d.reload(); err != nil {
					d.log.Error("reload config", "err", err)
				} else {
					d.log.Info("config reloaded")
				}
			}
		}
	})
	track(func() { d.notifier.Run(nctx) })
	track(func() { d.gitLoop(nctx) })
	track(func() { d.searchLoop(nctx) })
	track(func() { d.titleLoop(nctx) })
	track(func() { d.queueLoop(nctx) })
	track(func() { d.holdLoop(nctx) })
	track(func() { d.prLoop(nctx) })
	track(func() { d.archiveLoop(nctx) })
	track(func() { d.limitsLoop(nctx) })
	track(func() { d.uploadLoop(nctx) })

	d.log.Info("sulky daemon ready", "home", l.Home, "socket", l.APISocket(), "version", Version)
	if p, ok := keystore.HookFromEnv(); ok {
		// Keys go to a plain file here, not the key store: right for a
		// test, a mistake anywhere else, so it shows in the log.
		d.log.Warn("SULKY_TEST_KEYFILE is active: keys are read from and written to a test file, not the key store", "file", p)
	}
	if opts.Ready != nil {
		close(opts.Ready)
	}
	select {
	case <-ctx.Done():
	case err = <-serveErr:
	}
	ln.Close()
	d.api.Close()
	d.sup.Close()
	d.waitSnapshots(snapshotWait)
	stopNotify() // the loops end with nctx; so do the clones, which remove what they wrote
	d.waitClones(snapshotWait)
	// Wait for the loops, bounded like waitSnapshots: a stopping daemon
	// never hangs on one.
	done := make(chan struct{})
	go func() { loops.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(snapshotWait):
		d.log.Warn("daemon loops still running at stop", "waited", snapshotWait)
	}
	_ = os.Remove(l.APISocket())
	d.log.Info("sulky daemon stopped (sessions keep running)")
	return err
}

func (d *Daemon) config() *config.Config {
	d.cfgMu.RLock()
	defer d.cfgMu.RUnlock()
	return d.cfg
}

// portRange is the configured port range for workspaces.
func portRange(cfg *config.Config) workspace.PortRange {
	return workspace.PortRange{From: cfg.Daemon.PortRange[0], To: cfg.Daemon.PortRange[1], Block: cfg.Daemon.PortBlock}
}

// reload reads config.toml and syncs it into the store. Concurrent reloads
// (SIGHUP, config.reload, project add, harness update) run one after the
// other, so an older file never wins over a newer one. d.ws.Ports is only
// touched here, under reloadMu.
func (d *Daemon) reload() error {
	d.reloadMu.Lock()
	defer d.reloadMu.Unlock()
	cfg, err := config.Load(d.opts.Layout.Config())
	if err != nil {
		return err
	}
	d.ws.Ports = portRange(cfg)
	d.applyPath(cfg)
	syncErr := d.ws.SyncProjects(cfg) // partial success still applies
	d.cfgMu.Lock()
	d.cfg = cfg
	d.cfgMu.Unlock()
	d.forgetEditors()
	d.bus.Publish(bus.Event{Type: bus.ProjectChanged})
	return syncErr
}

// applyPath puts [daemon] path into the daemon's own environment: everything
// it starts inherits it (shims and harnesses, git, scripts, shells, editors)
// and exec.LookPath searches it. Without the key the start PATH comes back.
// Running sessions keep the PATH they started with.
func (d *Daemon) applyPath(cfg *config.Config) {
	want := cfg.Daemon.SearchPath()
	if want == "" {
		want = d.basePath
	}
	if os.Getenv("PATH") == want {
		return
	}
	if err := os.Setenv("PATH", want); err != nil {
		d.log.Error("set PATH", "err", err)
		return
	}
	d.log.Info("PATH set", "path", want, "from_config", cfg.Daemon.SearchPath() != "")
}

func lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another sulky daemon is running (lock %s)", path)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// ---- handlers ----

// register serves every API method, each domain through its own function.
// The server keeps them in a map, so the order of registration does not
// matter.
func (d *Daemon) register() {
	d.registerClients()
	d.registerConfig()
	d.registerHostRepos()
	d.registerWorkspaces()
	d.registerRuntime()
	d.registerWorkspaceViews()
	d.registerGitHistory()
	d.registerTerminals()
	d.registerPlaces()
	d.registerHarness()
	d.registerForge()
	d.registerSystem()
	d.registerSettings()
	d.registerPolicies()
	d.registerPreferences()
	d.registerSearch()
	d.registerInbox()
	d.registerOrchestrate()
	d.registerFiles()
	d.registerBlobs()
	d.registerFork()
	d.registerSessions()
	d.registerTranscripts()
	d.registerApprovals()
	d.registerSessionOptions()
	d.registerUploads()
}

// registerClients serves what every client reads first and again after a
// resync (version, status, inbox), and notify.claim, which holds back
// Notification Center while a client shows notifications itself.
func (d *Daemon) registerClients() {
	h := d.api.Handle
	h(api.MVersion, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		machineID, home := hostid.Identity()
		return api.VersionResult{API: api.Version, APIMin: api.MinClientVersion, Daemon: Version, Methods: d.api.Methods(), Recovering: d.sup.Recovering(), MachineID: machineID, Home: home}, nil
	})
	h(api.MStatus, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		rev := d.bus.Rev()
		rows, err := d.board()
		if err != nil {
			return nil, err
		}
		projects, err := d.projects()
		if err != nil {
			return nil, err
		}
		at, conflicts := d.conflictSnapshot()
		cfg := d.config()
		out := make([]api.BoardRow, len(rows))
		branches := map[string]string{}
		for i, r := range rows {
			gitRevision := d.withGit(&r.Workspace, branches)
			out[i] = api.BoardRow{
				BoardRow: r, Terminals: d.terms.List(r.Workspace.ID),
				GitCheckRevision: &gitRevision, ApprovalsOff: approvalsOff(cfg, r.Session),
			}
		}
		return api.StatusResult{Rev: rev, Projects: summarize(projects, rows, waitedOn(rows, d.sup.Waits()), cfg.Layout()), Rows: out, Conflicts: conflicts, GitCheckedAt: at, Recovering: d.sup.Recovering()}, nil
	})
	h(api.MInboxList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		rev := d.bus.Rev()
		var q api.InboxListParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		entries, err := d.inboxEntries(q.All)
		if err != nil {
			return nil, err
		}
		return api.InboxResult{Rev: rev, Entries: entries}, nil
	})
	h(api.MNotifyClaim, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		d.claimMu.Lock()
		defer d.claimMu.Unlock()
		if d.claims == nil {
			d.claims = map[*api.Conn]bool{}
		}
		if !d.claims[c] {
			d.claims[c] = true
			c.OnClose(func() {
				d.claimMu.Lock()
				delete(d.claims, c)
				n := len(d.claims)
				d.claimMu.Unlock()
				d.log.Info("notification claim released", "claims", n)
			})
			d.log.Info("notifications claimed by a client", "claims", len(d.claims))
		}
		return api.NotifyClaimResult{Claims: len(d.claims)}, nil
	})
}

// registerConfig serves the project list and config.toml as a whole:
// reload, a new project, the PATH for scripts and harnesses.
func (d *Daemon) registerConfig() {
	h := d.api.Handle
	h(api.MProjectList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.projects()
	})
	h(api.MConfigReload, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return struct{}{}, d.reload()
	})
	h(api.MProjectAdd, d.projectAdd)
	h(api.MProjectArrange, d.projectArrange)
	h(api.MProjectLayout, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return layoutResult(d.config()), nil
	})
	h(api.MConfigPath, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.pathResult(), nil
	})
	h(api.MConfigSetPath, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ConfigSetPathParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if strings.ContainsAny(q.Path, "\n\r") {
			return nil, errors.New("path must be one line")
		}
		if err := config.SetKey(d.opts.Layout.Config(), "daemon", "path", strings.TrimSpace(q.Path)); err != nil {
			return nil, err
		}
		if err := d.reload(); err != nil {
			return d.pathResult(), err
		}
		return d.pathResult(), nil
	})
}

func (d *Daemon) registerWorkspaces() {
	h := d.api.Handle
	h(api.MWorkspaceList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceListParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if q.Archived {
			return d.listArchived(q)
		}
		wss, err := d.store.Workspaces(q.Project)
		branches := map[string]string{}
		for i := range wss {
			d.withGit(&wss[i], branches)
		}
		if q.Landed {
			d.withLanded(ctx, wss)
		}
		return wss, err
	})
	h(api.MWorkspaceRestore, d.restoreWorkspace)
	h(api.MWorkspacePurge, d.purgeWorkspace)
	h(api.MWorkspaceCreate, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceCreateParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if q.DryRun {
			return d.previewWorkspace(q)
		}
		return d.createWorkspace(q)
	})
	h(api.MWorkspaceCreateMany, d.createMany)
}

// registerSessions serves a session's life: start, prompts and their queue,
// cancel, stop, handoff and reclaim.
func (d *Daemon) registerSessions() {
	h := d.api.Handle
	h(api.MSessionStart, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionStartParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		w = d.nameFromFirstPrompt(w, q.Prompt)
		if q.AfterSetup {
			if held, err := d.holdStart(w, q, nil); err != nil || held {
				return store.Session{WorkspaceID: w.ID}, err
			}
		}
		s, err := d.sup.Start(ctx, startRequest(w, q))
		if err != nil && q.AfterSetup && startFailedError(w) {
			// The newest prompt replaced the held one (holdStart): refused
			// too, it is the one kept for workspace.setup.
			q.AfterSetup = false
			if b, e := json.Marshal(q); e == nil {
				d.startFailed(w, b, err)
				if fresh, e := d.store.Workspace(w.ID); e == nil {
					d.publishWS(fresh)
				}
			}
		}
		if err == nil {
			_, _, _ = d.store.TakePendingStart(w.ID) // started by hand: nothing left to start
			if startFailedError(w) {
				d.setWSState(w.ID, store.WSReady, "")
				if fresh, err := d.store.Workspace(w.ID); err == nil {
					d.publishWS(fresh)
				}
			}
		}
		return s, err
	})
	h(api.MSessionGet, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.resolveSession(q)
	})
	h(api.MSessionPrompt, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionPromptParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		from, err := d.promptSender(s, q.From)
		if err != nil {
			return nil, err
		}
		if q.ReleaseHeld {
			return d.releaseHeld(s, q, from)
		}
		if q.AfterReset {
			return d.queuePrompt(s, q, from)
		}
		if q.AfterTurn {
			return d.queueAfterTurn(s, q, from)
		}
		return s, d.sup.PromptFrom(s.ID, q.Text, q.Attachments, from)
	})
	d.api.Handle(api.MSessionUnqueue, d.unqueue)
	d.api.Handle(api.MSessionRequeue, d.requeue)
	h(api.MSessionCancel, d.sessionAction(func(id string) error { return d.sup.Cancel(id) }))
	h(api.MSessionCancelSubagent, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionCancelSubagentParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if q.Subagent == "" {
			return nil, invalid("subagent required (its id from session.subagents)")
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		err = d.sup.CancelSubagent(s.ID, q.Subagent)
		if errors.Is(err, supervisor.ErrNoSubagent) {
			return nil, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
		}
		return s, err
	})
	h(api.MSessionStop, d.sessionAction(func(id string) error {
		if err := d.sup.Stop(id); err != nil {
			return err
		}
		// held prompts would otherwise go out after a reclaim
		if s, err := d.store.Session(id); err == nil {
			d.dropQueued(s, "")
		}
		return nil
	}))
	h(api.MSessionHandoff, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		return d.sup.Handoff(ctx, s.ID)
	})
	h(api.MSessionReclaim, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		res, err := d.sup.Reclaim(ctx, s.ID)
		if iu := (*supervisor.InUseError)(nil); errors.As(err, &iu) {
			return nil, &api.Error{Code: api.CodeApp, Message: err.Error(), Msg: msg.New(msg.SessionInUse, "harness", iu.Harness, "fix", iu.Fix)}
		}
		return res, err
	})
}

// registerTranscripts serves what a session did: its events, its
// transcript and its subagents.
func (d *Daemon) registerTranscripts() {
	h := d.api.Handle
	h(api.MSessionEvents, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionEventsParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		evs, err := d.store.Events(s.ID, q.AfterSeq, q.Limit)
		return api.SessionEventsResult{Session: s, Events: evs}, err
	})
	h(api.MSessionTranscript, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionTranscriptParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		if q.Limit <= 0 {
			q.Limit = 200
		}
		entries, last, more, sub, err := d.transcripts.tail(s.ID, d.opts.Layout.Events(s.ID), q.BeforeSeq, q.Limit, q.Subagent)
		if errors.Is(err, errNoSubagent) {
			return nil, &api.Error{Code: api.CodeNotFound, Message: "no subagent " + q.Subagent + " in session " + s.ID}
		}
		if err != nil {
			return nil, err
		}
		for i := range entries {
			en := &entries[i]
			en.HasOutput = en.Output != "" || en.OutputCut > 0
			if !q.Output {
				en.Output, en.OutputCut = "", 0
			}
		}
		d.noteDeciders(s, entries)
		if sub != nil {
			sub.Paths = attention.RelPaths(sub.Paths, d.workspaceRoots(s.WorkspaceID)...)
		}
		return api.SessionTranscriptResult{Session: s, Entries: entries, LastSeq: last, More: more, Subagent: sub}, nil
	})
	h(api.MSessionOutline, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionOutlineParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		entries, turns, open, err := d.transcripts.outline(s.ID, d.opts.Layout.Events(s.ID))
		if err != nil {
			return nil, err
		}
		out := attention.Outline(entries, turns, open)
		// The files as session.context_history counts them (the files only
		// shell calls wrote included), where the index has the turn yet.
		if rows, err := d.store.Turns(s.ID); err == nil {
			d.withShellFiles(s, rows)
			files := make(map[int64]int, len(rows))
			for _, r := range rows {
				files[r.Seq] = r.Files
			}
			for i := range out {
				if n, ok := files[out[i].EndSeq]; ok && out[i].EndSeq != 0 {
					out[i].Files = n
				}
			}
		}
		return api.SessionOutlineResult{Session: s, Turns: out}, nil
	})
	h(api.MSessionToolOutput, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionToolOutputParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		out, cut, err := d.transcripts.toolOutput(s.ID, d.opts.Layout.Events(s.ID), q.ToolCallID)
		if errors.Is(err, errNoToolCall) {
			return nil, &api.Error{Code: api.CodeNotFound, Message: "no tool call " + q.ToolCallID + " in session " + s.ID}
		}
		if err != nil {
			return nil, err
		}
		return api.SessionToolOutputResult{Output: out, OutputCut: cut}, nil
	})
	h(api.MSessionSubagents, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		list, err := d.transcripts.subagents(s.ID, d.opts.Layout.Events(s.ID))
		roots := d.workspaceRoots(s.WorkspaceID)
		for i := range list {
			list[i].Paths = attention.RelPaths(list[i].Paths, roots...)
		}
		return api.SessionSubagentsResult{Session: s, Subagents: list}, err
	})
}

func (d *Daemon) registerApprovals() {
	h := d.api.Handle
	h(api.MApprovalList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ApprovalListParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		list, err := d.store.Approvals(!q.All, q.Session)
		if list == nil && err == nil {
			list = []store.Approval{} // a list, never null: clients decode an array
		}
		return list, err
	})
	h(api.MApprovalDecide, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ApprovalDecideParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		a, err := d.sup.Decide(q.ID, q.Decision, q.OptionID, q.Confirm)
		if err != nil {
			// The approval as it stands is no partial result: nothing was decided.
			return nil, d.approvalError(q.ID, confirmError(err))
		}
		return a, nil
	})
	h(api.MApprovalAnswer, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ApprovalAnswerParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		a, err := d.sup.Answer(q.ID, q.Action, q.Answers)
		if err != nil {
			return nil, d.approvalError(q.ID, err)
		}
		return a, nil
	})
}

// registerSessionOptions serves the agent's own options (model, mode,
// effort), its slash commands, and changes to options and stops.
func (d *Daemon) registerSessionOptions() {
	h := d.api.Handle
	h(api.MSessionOptions, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		return d.sup.Options(s.ID)
	})
	h(api.MSessionCommands, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		return d.sup.Commands(s.ID)
	})
	h(api.MSessionConfigure, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionConfigureParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q.Target)
		if err != nil {
			return nil, err
		}
		res, err := d.sup.Configure(ctx, s.ID, supervisor.ConfigureRequest{Model: q.Model, Mode: q.Mode, Effort: q.Effort, Options: q.Options, Stop: q.Stop, Confirm: q.Confirm})
		if err != nil {
			return nil, confirmError(err)
		}
		out := api.SessionConfigureResult{Options: res.Options, Warnings: res.Warnings}
		out.Session, err = d.store.Session(s.ID)
		return out, err
	})
}

// claimed reports whether a client shows notifications (notify.claim).
func (d *Daemon) claimed() bool {
	d.claimMu.Lock()
	defer d.claimMu.Unlock()
	return len(d.claims) > 0
}

func (d *Daemon) pathResult() api.ConfigPathResult {
	return api.ConfigPathResult{Configured: d.config().Daemon.Path, Effective: os.Getenv("PATH")}
}

// confirmError gives a change that needs a confirmation its own error code,
// so a client can ask the person and send it again with confirm.
func confirmError(err error) error {
	var ce *supervisor.ConfirmError
	if errors.As(err, &ce) {
		return &api.Error{Code: api.CodeConfirm, Message: ce.Msg}
	}
	return err
}

func (d *Daemon) sessionAction(fn func(id string) error) api.Handler {
	return func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.Target
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		s, err := d.resolveSession(q)
		if err != nil {
			return nil, err
		}
		if err := fn(s.ID); err != nil {
			return nil, err // nothing was done: no session as a partial result
		}
		return s, nil
	}
}

// resolveSession finds the session a call names: by its id, else the
// newest of the workspace named (or a bare session id given as one). One
// that does not exist answers CodeNotFound, so no caller maps it again.
func (d *Daemon) resolveSession(t api.Target) (store.Session, error) {
	if t.Session != "" {
		s, err := d.store.Session(t.Session)
		if errors.Is(err, store.ErrNotFound) {
			return s, noSession(t.Session)
		}
		return s, err
	}
	if t.Workspace == "" {
		return store.Session{}, invalid("session or workspace required")
	}
	w, err := d.resolveWS(t.Workspace) // an archived one: say so, with the restore
	if err != nil {
		if s, serr := d.store.Session(t.Workspace); serr == nil { // a bare session id
			return s, nil
		}
		return store.Session{}, err
	}
	s, err := d.store.LatestSession(w.ID)
	if errors.Is(err, store.ErrNotFound) {
		return s, &api.Error{Code: api.CodeNotFound, Message: "no session in workspace " + w.Ref()}
	}
	return s, err
}

func (d *Daemon) projectAdd(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectAddParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	return d.addProject(q)
}

// validateNewProject checks the agent settings of a project about to be
// added and returns its table without repos. project.add and project.clone
// share it: a clone calls it before git starts, so settings that make
// project.add refuse leave nothing on disk. Nothing is written.
func (d *Daemon) validateNewProject(id, name string, a api.ProjectAgent) (config.Project, error) {
	if !ids.ValidProjectID(id) {
		return config.Project{}, invalid("project id %q: lower-case letters, digits, - and _, starting with a letter or digit, no dots", id)
	}
	proj := config.Project{Name: name, Harness: a.Harness, Model: a.Model, Mode: a.Mode, Effort: a.Effort, Stop: a.Stop, Approvals: a.Approvals,
		Branching: a.Branching, CommitTrailer: a.CommitTrailer}
	if proj.Name == "" {
		proj.Name = id
	}
	if proj.Harness == "" {
		proj.Harness = config.DefaultHarness
	}
	switch proj.Branching {
	case "", config.BranchingNew, config.BranchingPick, config.BranchingDirect:
	default:
		return config.Project{}, invalid("branching must be new, pick or direct, not %q", proj.Branching)
	}
	// The guards of project.update: approvals = "ask" only where the
	// harness can be made to ask, then neither a mode nor a stop that
	// stops asking as the default.
	h, ok := d.config().Harness[proj.Harness]
	if !ok {
		// config.AppendProject refuses it as well, but only once a clone
		// is on disk.
		return config.Project{}, invalid("unknown harness %q", proj.Harness)
	}
	if proj.Approvals == "ask" && h.AskMode == "" && len(h.AskEnv) == 0 {
		return config.Project{}, invalid("harness %s has neither ask_mode nor ask_env, so approvals = \"ask\" cannot be enforced", proj.Harness)
	}
	if config.ModeGuarded(proj, h) && proj.Mode != "" && !h.Asks(proj.Mode) {
		return config.Project{}, invalid("mode %q does not ask, and project %s has approvals = \"ask\" (asking modes: %s)", proj.Mode, id, strings.Join(h.AskModes, ", "))
	}
	if err := stopRefusal(id, proj, h); err != nil {
		return config.Project{}, err
	}
	return proj, nil
}

// addProject is project.add: also what a finished project.clone does.
func (d *Daemon) addProject(q api.ProjectAddParams) (store.Project, error) {
	proj, err := d.validateNewProject(q.ID, q.Name, q.ProjectAgent)
	if err != nil {
		return store.Project{}, err
	}
	for _, r := range q.Repos {
		abs, err := filepath.Abs(paths.ExpandHome(r.Path))
		if err != nil {
			return store.Project{}, err
		}
		proj.Repo = append(proj.Repo, config.Repo{Name: r.Name, Path: abs, DefaultBranch: r.DefaultBranch})
	}
	if err := config.AppendProject(d.opts.Layout.Config(), q.ID, proj); err != nil {
		return store.Project{}, err
	}
	if err := d.reload(); err != nil {
		return store.Project{}, err
	}
	return d.store.Project(q.ID)
}

// summarize rolls up board rows per project (§7.2), for every project given
// (in layout order, so also one without rows) with its group. The inbox count
// leaves out the sessions a planner's wait holds back (waitedOn); their
// state still counts.
func summarize(projects []store.Project, rows []store.BoardRow, waitedOn map[string]bool, layout config.Sidebar) []api.ProjectSummary {
	out := make([]api.ProjectSummary, 0, len(projects))
	idx := map[string]int{}
	states := map[string][]string{}
	for _, p := range projects {
		idx[p.ID] = len(out)
		out = append(out, api.ProjectSummary{ID: p.ID, Name: p.Name, Counts: map[string]int{}, Group: layout.GroupOf(p.ID)})
	}
	for _, r := range rows {
		i, ok := idx[r.Project.ID]
		if !ok {
			i = len(out)
			idx[r.Project.ID] = i
			out = append(out, api.ProjectSummary{ID: r.Project.ID, Name: r.Project.Name, Counts: map[string]int{}, Group: layout.GroupOf(r.Project.ID)})
		}
		// A failed setup waits for a person like a session in the inbox; a
		// session of the same workspace (setup can be rerun under it) counts
		// on its own, as inbox() lists both.
		var sts []string
		if r.Workspace.State == store.WSError {
			sts = append(sts, attention.SetupFailed)
		}
		if r.Session != nil {
			sts = append(sts, r.Session.State)
		}
		for j, st := range sts {
			held := j == len(sts)-1 && r.Session != nil && waitedOn[r.Session.ID]
			if (attention.InInbox(st) || st == attention.SetupFailed) && !held {
				out[i].Inbox++
			}
			out[i].Counts[st]++
			states[r.Project.ID] = append(states[r.Project.ID], st)
		}
	}
	for i := range out {
		out[i].State = attention.Rollup(states[out[i].ID])
		out[i].Label = attention.CountLabel(states[out[i].ID])
	}
	return out
}

// approvalsOff reports whether a live session runs in a mode its harness
// does not ask in. A harness without ask_modes says nothing either way.
func approvalsOff(cfg *config.Config, s *store.Session) bool {
	if cfg == nil || s == nil || s.EndedAt != 0 || s.Mode == "" {
		return false
	}
	h, ok := cfg.Harness[s.Harness]
	return ok && len(h.AskModes) > 0 && !h.Asks(s.Mode)
}

// workspaceRoots is the folder of a workspace, and as the agent may name
// it with symlinks resolved (a real adapter names paths as getcwd reports
// them): what paths are made relative to.
func (d *Daemon) workspaceRoots(wsID string) []string {
	w, err := d.store.Workspace(wsID)
	if err != nil || w.Path == "" {
		return nil
	}
	roots := []string{w.Path}
	if r, err := filepath.EvalSymlinks(w.Path); err == nil && r != w.Path {
		roots = append(roots, r)
	}
	return roots
}

func startRequest(w store.Workspace, q api.SessionStartParams) supervisor.StartRequest {
	return supervisor.StartRequest{Workspace: w, Harness: q.Harness, Model: q.Model, Mode: q.Mode, Effort: q.Effort, Stop: q.Stop, Prompt: q.Prompt, Attachments: q.Attachments}
}

// terminalOutput reads a terminal for an attachment (Attachment.terminal),
// when the prompt goes out.
func (d *Daemon) terminalOutput(id string) (supervisor.TerminalOutput, error) {
	t, err := d.term(id)
	if err != nil {
		return supervisor.TerminalOutput{}, err
	}
	i := t.Info()
	return supervisor.TerminalOutput{WorkspaceID: i.WorkspaceID, Name: i.Name, Running: i.Running, ExitCode: i.ExitCode, Output: t.Output()}, nil
}
