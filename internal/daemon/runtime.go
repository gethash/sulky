package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/shim"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// Script timeouts.
var (
	SetupTimeout    = 30 * time.Minute
	TeardownTimeout = 5 * time.Minute
)

// initRuntime reattaches the terminals and returns watchSetups, which
// follows the setups of workspaces still setting up again. Run calls it
// once the sessions are reattached: a setup that ended while no daemon
// watched starts its held session at once, and that start needs the
// daemon's context and the sessions as Recover left them.
func (d *Daemon) initRuntime() (watchSetups func()) {
	d.terms = terminal.NewManager(filepath.Join(d.opts.Layout.RunDir(), "t"), d.spawnTerminalShim)
	if v, err := time.ParseDuration(os.Getenv("SULKY_TEST_TSHIM_LINGER")); err == nil && v > 0 {
		d.terms.Linger = v // tests: an ended terminal's shim goes soon without a daemon
	}
	d.loadTerminalTitles()
	d.terms.OnExit = func(i terminal.Info) {
		if w, err := d.store.Workspace(i.WorkspaceID); err == nil {
			d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]any{"terminal": i}})
		}
	}
	// Terminals live in their shims: reattach to what runs (or just ended).
	if n := len(d.terms.Recover()); n > 0 {
		d.log.Info("reattached terminals", "count", n)
	}
	// A setup still running in its shim, or one that ended while no daemon
	// watched (its shim left the exit behind), is followed again; one
	// whose shim is gone without its exit never finished.
	var watch []func()
	if wss, err := d.store.WorkspacesInState(store.WSSettingUp); err == nil {
		for _, w := range wss {
			if t, err := d.terms.Get(terminal.ID(w.ID, "setup")); err == nil {
				gen, script := d.setupGeneration(w.ID), d.config().Project[w.ProjectID].Setup
				watch = append(watch, func() { d.watchSetup(w, t, gen, script) })
				continue
			}
			d.setWSState(w.ID, store.WSError, "setup interrupted by a daemon restart – run `sulky ws setup "+w.Ref()+"`")
		}
	}
	return func() {
		for _, fn := range watch {
			fn()
		}
	}
}

// setWSState records a workspace state; a failed write is logged, since
// callers go on either way.
func (d *Daemon) setWSState(id, state, detail string) {
	if err := d.store.SetWorkspaceState(id, state, detail); err != nil {
		d.log.Error("set workspace state", "workspace", id, "err", err)
	}
}

// setWSStateMessage records a workspace state with a message, like
// setWSState.
func (d *Daemon) setWSStateMessage(id, state, detail string, m *msg.Message) {
	if err := d.store.SetWorkspaceStateMessage(id, state, detail, m); err != nil {
		d.log.Error("set workspace state", "workspace", id, "err", err)
	}
}

// spawnTerminalShim starts `sulky tshim <spec>` in its own session, so the
// terminal outlives the daemon; its output goes to a log beside the spec.
func (d *Daemon) spawnTerminalShim(specPath string) error {
	logPath := strings.TrimSuffix(specPath, ".json") + ".log"
	argv := []string{d.opts.ShimCommand[0], "tshim", specPath}
	return shim.Spawn(argv, []string{"PATH=" + os.Getenv("PATH")}, logPath)
}

// scriptTerminal: the names of the project's scripts' terminals, which
// only setup, run and archive start.
func scriptTerminal(name string) bool {
	return name == "setup" || name == "run" || name == "teardown"
}

// terminalName is what a client may call a terminal of its own.
var terminalName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,39}$`)

// shellCommand runs a script through the user's login shell (nvm, rbenv, …).
func shellCommand(script string) []string {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
		if _, err := os.Stat(sh); err != nil {
			sh = "/bin/sh"
		}
	}
	return []string{sh, "-lc", script}
}

// envFor is the environment of setup/run/teardown scripts and workspace
// shells: the harness whitelist (no API keys or tokens from the daemon's
// environment, which would bill or authenticate silently) plus the
// workspace variables. The login shell adds the person's own profile.
// A daemon that runs from an app bundle adds its helper's folder at the
// end of PATH, so `sulky` works in these shells without the CLI link; a
// `sulky` earlier on the PATH (the link, Homebrew's formula) still wins.
func (d *Daemon) envFor(w store.Workspace) []string {
	extra := map[string]string{}
	for _, kv := range workspace.Env(w, d.config().Daemon.PortBlock) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			extra[k] = v
		}
	}
	env, _ := harness.BuildEnv(config.Harness{}, os.Environ(), extra)
	return appendPath(env, d.helperDir)
}

// bundleHelperDir is exe's folder when exe lies in an app bundle's
// Contents/Helpers (where sulky.app carries the Go binary), else "".
func bundleHelperDir(exe string) string {
	dir := filepath.Dir(exe)
	contents := filepath.Dir(dir)
	if filepath.Base(dir) != "Helpers" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(filepath.Dir(contents), ".app") {
		return ""
	}
	return dir
}

// bundleAppExecutable is the executable of the app whose Contents/Helpers
// is helperDir (bundleHelperDir), else "": the one in Contents/MacOS named
// like the bundle (sulky.app → Sulky), or the only one there.
func bundleAppExecutable(helperDir string) string {
	if helperDir == "" {
		return ""
	}
	contents := filepath.Dir(helperDir)
	name := strings.TrimSuffix(filepath.Base(filepath.Dir(contents)), ".app")
	entries, err := os.ReadDir(filepath.Join(contents, "MacOS"))
	if err != nil {
		return ""
	}
	var files []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			if strings.EqualFold(e.Name(), name) {
				return filepath.Join(contents, "MacOS", e.Name())
			}
			files = append(files, e.Name())
		}
	}
	if len(files) == 1 {
		return filepath.Join(contents, "MacOS", files[0])
	}
	return ""
}

// appendPath adds dir to the end of env's PATH unless it is already on it.
func appendPath(env []string, dir string) []string {
	if dir == "" {
		return env
	}
	for i, kv := range env {
		v, ok := strings.CutPrefix(kv, "PATH=")
		if !ok {
			continue
		}
		if slices.Contains(filepath.SplitList(v), dir) {
			return env
		}
		if v == "" {
			env[i] = "PATH=" + dir
		} else {
			env[i] = kv + string(os.PathListSeparator) + dir
		}
		return env
	}
	return append(env, "PATH="+dir)
}

func (d *Daemon) project(w store.Workspace) (config.Project, error) {
	p, ok := d.config().Project[w.ProjectID]
	if !ok {
		return p, fmt.Errorf("project %q not in config", w.ProjectID)
	}
	return p, nil
}

func (d *Daemon) publishWS(w store.Workspace) {
	if fresh, err := d.store.Workspace(w.ID); err == nil {
		w = fresh
	}
	d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: w})
}

// createWorkspace makes a workspace where q says (or the project's
// branching), named as q says or after its prompt, runs the setup of a
// worktree workspace and starts the first session with q's prompt once
// the workspace is ready.
func (d *Daemon) createWorkspace(q api.WorkspaceCreateParams) (store.Workspace, error) {
	return d.createWorkspaceBy(q, "")
}

// createWorkspaceBy is createWorkspace for a workspace the agent of
// session spawnedBy starts ("": a person).
func (d *Daemon) createWorkspaceBy(q api.WorkspaceCreateParams, spawnedBy string) (store.Workspace, error) {
	p, ok := d.config().Project[q.Project]
	if !ok {
		return store.Workspace{}, &api.Error{Code: api.CodeNotFound, Message: "unknown project " + q.Project}
	}
	derived := q.Name == ""
	opt, err := d.createOptions(&q, p)
	if err != nil {
		return store.Workspace{}, err
	}
	opt.SpawnedBy = spawnedBy
	var from *attention.EntryFrom // the agent that starts it sends its first prompt
	if spawnedBy != "" {
		if from, err = d.sender(spawnedBy); err != nil {
			return store.Workspace{}, err
		}
	}
	w, err := d.ws.Create(q.Project, q.Name, opt)
	// A name made from the prompt may be taken meanwhile by a concurrent
	// create of the same prompt: make the next free one.
	for i := 0; derived && errors.Is(err, workspace.ErrNameTaken) && i < 5; i++ {
		if q.Name, err = d.derivedName(api.WorkspaceCreateParams{Project: q.Project, Prompt: q.Prompt, Attachments: q.Attachments}); err != nil {
			break
		}
		w, err = d.ws.Create(q.Project, q.Name, opt)
	}
	if err != nil {
		if !derived {
			err = d.nameTaken(err, q.Project, q.Name)
		}
		return w, noCommits(err)
	}
	return d.created(w, q, p, from)
}

// created announces a new workspace (made by workspace.create or
// workspace.restore), runs its setup and holds the start of q's prompt
// until the workspace is ready; from is the agent that sends it (nil: the
// person).
func (d *Daemon) created(w store.Workspace, q api.WorkspaceCreateParams, p config.Project, from *attention.EntryFrom) (store.Workspace, error) {
	d.bus.Publish(bus.Event{Type: bus.WorkspaceCreated, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: w})
	if p.Setup != "" && w.Kind == store.KindWorktree {
		if err := d.startSetup(w, p.Setup); err != nil {
			return w, err
		}
	}
	if q.Prompt != "" || len(q.Attachments) > 0 {
		sq := api.SessionStartParams{Workspace: w.Ref(), Harness: q.Harness, Model: q.Model, Effort: q.Effort, Stop: q.Stop, Prompt: q.Prompt, Attachments: q.Attachments}
		held, err := d.holdStart(w, sq, from)
		if err != nil {
			return w, err
		}
		if !held { // ready: held all the same, so the start runs as one after a setup does
			b, _ := json.Marshal(heldStart{SessionStartParams: sq, From: from})
			if err := d.store.SetPendingStart(w.ID, b); err != nil {
				return w, err
			}
			d.startPending(w)
		}
	}
	// Only the held start is new; the state stays the one at creation,
	// since a setup that fails at once would otherwise read `error` here
	// and clients (`ws new`) would not follow its output.
	if fresh, err := d.store.Workspace(w.ID); err == nil {
		w.StartPending = fresh.StartPending
	}
	return w, nil
}

// nameTaken says a name the person chose is held by an active workspace
// as workspace.restore does (workspace_name_taken with the next free name),
// so the New Workspace field can offer that name; other errors pass.
func (d *Daemon) nameTaken(err error, projectID, name string) error {
	if !errors.Is(err, workspace.ErrNameTaken) {
		return err
	}
	free, ferr := d.ws.FreeName(projectID, name)
	if ferr != nil {
		return err
	}
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%v: choose another name, e.g. %s", err, free),
		Msg: msg.New(msg.WorkspaceNameTaken, "name", name, "suggestion", free)}
}

// previewWorkspace is workspace.create's dry run.
func (d *Daemon) previewWorkspace(q api.WorkspaceCreateParams) (store.Workspace, error) {
	p, ok := d.config().Project[q.Project]
	if !ok {
		return store.Workspace{}, &api.Error{Code: api.CodeNotFound, Message: "unknown project " + q.Project}
	}
	named := q.Name != ""
	opt, err := d.createOptions(&q, p)
	if err != nil {
		return store.Workspace{}, err
	}
	w, err := d.ws.Preview(q.Project, q.Name, opt)
	if named {
		err = d.nameTaken(err, q.Project, q.Name)
	}
	if err == nil && (q.Prompt != "" || len(q.Attachments) > 0) {
		w.Start = &store.WorkspaceStart{Harness: q.Harness, Model: q.Model, Effort: q.Effort, Stop: q.Stop}
	}
	return w, noCommits(err)
}

// firstLine is a script's first non-empty line: what a person recognizes
// it by ("npm ci").
func firstLine(script string) string {
	for _, l := range strings.Split(script, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// startSetup runs the setup script in the "setup" terminal (attachable)
// and records the outcome in the workspace state.
func (d *Daemon) startSetup(w store.Workspace, script string) error {
	gen := d.setupGeneration(w.ID)
	d.setWSState(w.ID, store.WSSettingUp, "")
	t, err := d.terms.Start(terminal.Spec{
		WorkspaceID: w.ID, Name: "setup", Command: shellCommand(script), Dir: w.Path, Env: d.envFor(w),
	}, true)
	if err != nil {
		d.setWSState(w.ID, store.WSError, "setup could not start: "+err.Error())
		d.publishWS(w)
		return err
	}
	d.publishWS(w)
	d.watchSetup(w, t, gen, script)
	return nil
}

// setupGeneration starts a new generation of a workspace's setup: only the
// newest run reports its outcome. A rerun kills the running one, whose exit
// must not overwrite the state the new run is in.
func (d *Daemon) setupGeneration(wsID string) int {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	if d.setupGen == nil {
		d.setupGen = map[string]int{}
	}
	d.setupGen[wsID]++
	return d.setupGen[wsID]
}

// watchSetup records the outcome of the setup terminal t (generation gen,
// running script) in the workspace state, and starts a session held for it.
func (d *Daemon) watchSetup(w store.Workspace, t *terminal.Term, gen int, script string) {
	current := func() bool {
		d.setupMu.Lock()
		defer d.setupMu.Unlock()
		return d.setupGen[w.ID] == gen
	}
	go func() {
		code, err := t.Wait(SetupTimeout)
		if !current() {
			return
		}
		switch {
		case err != nil:
			t.Kill()
			d.setWSStateMessage(w.ID, store.WSError, "setup timed out", msg.New(msg.SetupTimedOut, "command", firstLine(script)))
		case code != 0:
			d.setWSStateMessage(w.ID, store.WSError, fmt.Sprintf("setup failed (exit %d) – see `sulky ws term %s setup`", code, w.Ref()),
				msg.New(msg.SetupFailed, "command", firstLine(script), "exit", strconv.Itoa(code)))
		default:
			d.setWSState(w.ID, store.WSReady, "")
		}
		d.publishWS(w)
		d.startPending(w)
	}()
}

// holdStart keeps a session start until the workspace's setup ends well
// (after_setup), also when it failed already: a client that sends the
// start right after workspace.create must not lose it to a setup that
// fails faster. False: the workspace is ready, the caller starts now.
// Under setupMu, so a setup that ends meanwhile finds what was held.
//
// A workspace whose held start was refused (start_failed) has its setup
// done: the newest prompt replaces the held one and starts now; the
// caller clears the error once it runs, or keeps this one held if it is
// refused too.
func (d *Daemon) holdStart(w store.Workspace, q api.SessionStartParams, from *attention.EntryFrom) (bool, error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	cur, err := d.store.Workspace(w.ID)
	if err == nil && startFailedError(cur) {
		_, _, err = d.store.TakePendingStart(w.ID)
		return false, err
	}
	if err != nil || (cur.State != store.WSSettingUp && cur.State != store.WSError) {
		return false, err
	}
	q.AfterSetup = false
	b, _ := json.Marshal(heldStart{SessionStartParams: q, From: from})
	if err := d.store.SetPendingStart(w.ID, b); err != nil {
		return false, err
	}
	d.publishWS(cur)
	return true, nil
}

// heldStart is a held session start as the store keeps it: session.start's
// params and, for the first prompt of a workspace an agent started, that
// agent.
type heldStart struct {
	api.SessionStartParams
	From *attention.EntryFrom `json:"from,omitempty"`
}

// startPending starts the session held for a workspace whose setup ended
// well. After a failed setup it stays for the next run.
func (d *Daemon) startPending(w store.Workspace) {
	d.setupMu.Lock()
	cur, err := d.store.Workspace(w.ID)
	if err != nil || cur.State != store.WSReady || !cur.StartPending {
		d.setupMu.Unlock()
		return
	}
	b, ok, err := d.store.TakePendingStart(w.ID)
	d.setupMu.Unlock()
	if err != nil || !ok {
		return
	}
	var q heldStart
	if err := json.Unmarshal(b, &q); err != nil {
		d.log.Warn("held session start", "workspace", w.Ref(), "err", err)
		return
	}
	req := startRequest(cur, q.SessionStartParams)
	req.From = q.From
	ctx := d.ctx
	go func() {
		// Start publishes the session; a refusal (an unknown harness, a
		// missing key, an attachment it cannot take) has no session to
		// show it on: the workspace shows it instead.
		if _, err := d.sup.Start(ctx, req); err != nil {
			d.log.Warn("held session start failed", "workspace", w.Ref(), "err", err)
			d.startFailed(cur, b, err)
		}
		if fresh, err := d.store.Workspace(cur.ID); err == nil {
			cur = fresh
		}
		d.publishWS(cur)
	}()
}

// startFailed keeps a held start the supervisor refused and makes the
// refusal visible: the workspace reads error with msg.StartFailed, so it
// waits in the inbox as a failed setup does, and workspace.setup tries the
// start again. Nothing changes when a start is held again meanwhile or a
// session runs (one started by hand won). A setup rerun that began (or
// failed) meanwhile keeps its own state: the start stays held for it.
func (d *Daemon) startFailed(w store.Workspace, held []byte, err error) {
	d.setupMu.Lock()
	defer d.setupMu.Unlock()
	cur, e := d.store.Workspace(w.ID)
	if e != nil || cur.ArchivedAt != 0 || cur.StartPending {
		return
	}
	if s, e := d.store.LatestSession(w.ID); e == nil && s.EndedAt == 0 {
		return
	}
	if e := d.store.SetPendingStart(w.ID, held); e != nil {
		d.log.Warn("keep held session start", "workspace", w.Ref(), "err", e)
		return
	}
	if cur.State != store.WSReady && !startFailedError(cur) {
		return
	}
	d.setWSStateMessage(w.ID, store.WSError, "the agent did not start: "+err.Error(),
		msg.New(msg.StartFailed, "error", err.Error()))
}

// startFailedError: the workspace waits because its held start was
// refused, not because its setup failed.
func startFailedError(w store.Workspace) bool {
	return w.State == store.WSError && w.StateMessage != nil && w.StateMessage.ID == msg.StartFailed
}

// setupEnded is when the setup script of a workspace ended, 0 if its
// terminal is gone (its shim went after the exit was acknowledged).
func (d *Daemon) setupEnded(wsID string) int64 {
	t, err := d.terms.Get(terminal.ID(wsID, "setup"))
	if err != nil {
		return 0
	}
	return t.Info().EndedAt
}

// resolveWS finds an active workspace by its ref: whatever changes a
// workspace, or reads its working tree, resolves it here. An archived one
// (by its id, or a ref only archived workspaces have) is refused with a
// hint to restore it; only reads of its history take it
// (resolveWSHistory).
func (d *Daemon) resolveWS(ref string) (store.Workspace, error) {
	w, err := d.ws.Resolve(ref)
	if errors.Is(err, store.ErrNotFound) {
		if a, aerr := d.ws.ResolveAny(ref); aerr == nil && a.ArchivedAt != 0 {
			return w, archivedError(a)
		}
		return w, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
	}
	return w, err
}

// registerRuntime serves a workspace's scripts (setup, run), opening it in
// an editor, and archiving it.
func (d *Daemon) registerRuntime() {
	h := d.api.Handle
	h(api.MWorkspaceSetup, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		proj, err := d.project(w)
		if err != nil {
			return nil, err
		}
		// A direct workspace shares the project folder: no setup. After a
		// held start was refused the setup had ended well: only the start
		// is tried again.
		if proj.Setup == "" || w.Kind == store.KindDirect || startFailedError(w) {
			d.setWSState(w.ID, store.WSReady, "")
			d.startPending(w)
			return d.store.Workspace(w.ID)
		}
		if err := d.startSetup(w, proj.Setup); err != nil {
			return nil, err
		}
		return d.store.Workspace(w.ID)
	})
	h(api.MWorkspaceRun, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRunParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		id := terminal.ID(w.ID, "run")
		if q.Stop {
			t, err := d.terms.Get(id)
			if err != nil {
				return nil, errors.New("run script is not running")
			}
			t.Kill()
			_, _ = t.Wait(5 * time.Second)
			return t.Info(), nil
		}
		proj, err := d.project(w)
		if err != nil {
			return nil, err
		}
		if proj.Run == "" {
			return nil, fmt.Errorf("project %s has no run script (run = \"…\" in config.toml)", w.ProjectID)
		}
		if w.State == store.WSSettingUp {
			return nil, errors.New("setup is still running")
		}
		t, err := d.terms.Start(terminal.Spec{WorkspaceID: w.ID, Name: "run", Command: shellCommand(proj.Run), Dir: w.Path, Env: d.envFor(w)}, q.Restart)
		if err != nil {
			return nil, err
		}
		d.publishWS(w)
		return t.Info(), nil
	})
	h(api.MWorkspaceOpen, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceOpenParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWS(q.Workspace)
		if err != nil {
			return nil, err
		}
		var res api.WorkspaceOpenResult
		if q.Path != "" {
			if res.File, err = workspace.FilePath(w, q.Repo, q.Path); err != nil {
				return nil, err
			}
			res.Line = max(q.Line, 0)
		}
		if q.Editor != "" && !editor.Valid(q.Editor) {
			return nil, invalid("editor %q is not one of %s", q.Editor, strings.Join(editor.IDs(), ", "))
		}
		var ed editor.Found
		found := false
		if !q.Remote {
			ed, found = d.resolveEditor(q.Editor)
			if !found && q.Editor != "" {
				return nil, noEditor(q.Editor)
			}
		}
		// With no editor found the .code-workspace file is written too, for
		// a client that opens it with its own `code`; so it is for a client
		// on another machine, whose editor is not the daemon's.
		t, err := d.ws.OpenTarget(w, !found || ed.CodeWorkspaceStyle())
		if err != nil {
			return nil, err
		}
		res.Target, res.Folders, res.CodeWorkspace = cmp.Or(t.CodeWorkspace, t.Dir), t.Folders, t.CodeWorkspace
		switch {
		case q.Remote:
		case found:
			res.Argv, res.Editor = ed.Argv(t, res.File, res.Line), ed.Name
		default:
			res.Note, res.Msg = "no editor found – set [editor] in config.toml, or install one", msg.New(msg.NoEditor)
		}
		return res, nil
	})
	h(api.MWorkspaceArchive, d.archiveWorkspace)
	h(api.MWorkspaceArchiveCheck, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		w, opt, err := d.archiveParams(ctx, p)
		if err != nil {
			return nil, err
		}
		checks, err := d.archiveChecks(w, &opt)
		return api.WorkspaceArchiveCheckResult{Checks: checks}, err
	})
}

// registerWorkspaceViews serves what clients show of a workspace's files:
// the tree, one file, the diff.
func (d *Daemon) registerWorkspaceViews() {
	h := d.api.Handle
	h(api.MWorkspaceFiles, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceFilesParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		if w.ArchivedAt != 0 {
			return d.archivedFiles(ctx, w, q)
		}
		return d.listFiles(w, q)
	})
	h(api.MWorkspaceFile, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceFileParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		if w.ArchivedAt != 0 {
			return d.archivedFile(ctx, w, q)
		}
		return d.readFile(w, q)
	})
	h(api.MWorkspaceDiff, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceDiffParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		if w.ArchivedAt != 0 {
			if w, err = d.historyRepos(w); err != nil {
				return nil, err
			}
		}
		if w, err = onlyRepo(w, q.Repo); err != nil {
			return nil, err
		}
		if q.Context < 0 {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("context %d: lines of context cannot be negative (0: git's default)", q.Context)}
		}
		var path string
		if q.Path != "" {
			if w, path, err = diffPath(w, q.Path); err != nil {
				return nil, err
			}
		}
		o, err := d.diffScope(w, q)
		if err != nil {
			return nil, err
		}
		o.IgnoreWhitespace, o.Context, o.Path = q.IgnoreWhitespace, q.Context, path
		return workspace.Diff(w, o), nil
	})
	h(api.MWorkspaceCommits, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceCommitsParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		w, err := d.resolveWSHistory(q.Workspace)
		if err != nil {
			return nil, err
		}
		archived := w.ArchivedAt != 0
		if archived { // read in the repo folders: the worktrees are gone
			if w, err = d.historyRepos(w); err != nil {
				return nil, err
			}
		}
		if w, err = onlyRepo(w, q.Repo); err != nil {
			return nil, err
		}
		// One git log per repo; a repo git cannot read says so in its
		// entry. A client that left gets what was read so far.
		res := api.WorkspaceCommitsResult{}
		for _, r := range w.Repos {
			if !r.HasGit() {
				continue
			}
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if archived {
				res = append(res, workspace.ArchivedCommits(r))
				continue
			}
			res = append(res, workspace.BranchCommits(r))
		}
		return res, nil
	})
}

// onlyRepo keeps the workspace's repos to the one named (an id or short
// name); "" keeps them all.
func onlyRepo(w store.Workspace, name string) (store.Workspace, error) {
	if name == "" {
		return w, nil
	}
	r, err := workspace.ResolveRepo(w, name)
	if err != nil {
		return w, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
	}
	w.Repos = []store.WorkspaceRepo{r}
	return w, nil
}

// diffPath checks workspace.diff's path. A relative one names a file in
// each repo diffed; an absolute one must lie inside one of them, which
// alone is diffed then. Neither may leave its repo.
func diffPath(w store.Workspace, p string) (store.Workspace, string, error) {
	invalid := func(err error) error { return &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()} }
	if !filepath.IsAbs(p) {
		c, err := workspace.CleanDiffPath(p)
		if err != nil {
			return w, "", invalid(err)
		}
		return w, c, nil
	}
	for _, r := range w.Repos {
		rel, err := filepath.Rel(r.Path, filepath.Clean(p))
		if err != nil {
			continue
		}
		if c, err := workspace.CleanDiffPath(rel); err == nil {
			w.Repos = []store.WorkspaceRepo{r}
			return w, c, nil
		}
	}
	return w, "", invalid(fmt.Errorf("path %q: in none of the repos diffed", p))
}

func (d *Daemon) registerTerminals() {
	h := d.api.Handle
	h(api.MTerminalOpen, d.openTerminal)
	h(api.MTerminalList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		wsID := ""
		if q.Workspace != "" {
			w, err := d.resolveWS(q.Workspace)
			if err != nil {
				return nil, err
			}
			wsID = w.ID
		}
		return d.terms.List(wsID), nil
	})
	h(api.MTerminalRead, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalID
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		t, err := d.terms.Get(q.ID)
		if err != nil {
			return nil, err
		}
		return api.TerminalReadResult{Output: t.Output()}, nil
	})
	h(api.MSessionReadTerminal, d.sessionReadTerminal)
	h(api.MTerminalAttach, d.attachTerminal)
	h(api.MTerminalDetach, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalID
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		d.attachMu.Lock()
		a := d.attached[c][q.ID]
		d.attachMu.Unlock()
		if a != nil {
			a.stop()
		}
		return struct{}{}, nil
	})
	h(api.MTerminalWrite, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalWriteParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		t, err := d.terms.Get(q.ID)
		if err != nil {
			return nil, err
		}
		return struct{}{}, t.Write(q.Data)
	})
	h(api.MTerminalResize, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalResizeParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.resizeFor(c, q.ID, q.Rows, q.Cols)
	})
	h(api.MTerminalKill, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.TerminalID
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		t, err := d.terms.Get(q.ID)
		if err != nil {
			return nil, err
		}
		if err := t.Kill(); err != nil {
			return nil, err
		}
		return t.Info(), nil
	})
}

// openTerminal starts a named shell or command in a workspace, or returns
// the terminal of that name when it still runs (also a finished setup or
// run, for its output).
func (d *Daemon) openTerminal(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.TerminalOpenParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	w, err := d.resolveWS(q.Workspace)
	if err != nil {
		return nil, err
	}
	if q.Name == "" {
		q.Name = "shell"
	}
	script := scriptTerminal(q.Name)
	if script && q.Command != "" {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%q is the name of the project's %s script; pick another name", q.Name, q.Name)}
	}
	if !script && !terminalName.MatchString(q.Name) {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("terminal name %q: letters, digits and . _ + - only, at most 40", q.Name)}
	}
	if t, err := d.terms.Get(terminal.ID(w.ID, q.Name)); err == nil && (t.Running() || script) {
		if t.Running() && q.Command != "" {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the terminal %q still runs in %s", q.Name, w.Ref())}
		}
		return t.Info(), nil // existing (also finished setup/run terminals for their output)
	}
	if script {
		return nil, fmt.Errorf("no %q terminal in %s", q.Name, w.Ref())
	}
	// Any other name is a login shell of its own (the drawer's +), or
	// runs command in one and ends with its exit code (the composer's !).
	cmd := []string{shellCommand("")[0], "-l"}
	if q.Command != "" {
		cmd = shellCommand(q.Command)
	}
	t, err := d.terms.Start(terminal.Spec{WorkspaceID: w.ID, Name: q.Name, Command: cmd, Dir: w.Path, Env: d.envFor(w), Rows: q.Rows, Cols: q.Cols}, false)
	if err != nil {
		return nil, err
	}
	// Rows list their terminals (the app's strip with the drawer
	// closed): a new one must reach them like an exit or a rename.
	info := t.Info()
	d.bus.Publish(bus.Event{Type: bus.WorkspaceChanged, ProjectID: w.ProjectID, WorkspaceID: w.ID, Data: map[string]any{"terminal": info}})
	return info, nil
}

// attachTerminal streams a terminal's output to the client from an offset
// until it detaches, the connection closes or the terminal ends.
func (d *Daemon) attachTerminal(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.TerminalAttachParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	t, err := d.terms.Get(q.ID)
	if err != nil {
		return nil, err
	}
	snap, start, next, sub := t.SubscribeFrom(q.Offset)
	stop := make(chan struct{})
	var once sync.Once
	a := &attachment{stop: func() { once.Do(func() { close(stop) }) }}
	d.attachMu.Lock()
	if d.attached == nil {
		d.attached = map[*api.Conn]map[string]*attachment{}
	}
	if d.attached[c] == nil {
		d.attached[c] = map[string]*attachment{}
	}
	if old := d.attached[c][q.ID]; old != nil {
		old.stop() // attaching again replaces the earlier stream
	}
	d.attached[c][q.ID] = a
	d.attachMu.Unlock()
	// after the attachment is recorded: on a connection already gone the
	// hook runs at once and stops it
	d.connOnce(c, "attach", func() { d.stopAttachments(c) })
	go func() {
		defer sub.Close()
		defer func() {
			d.attachMu.Lock()
			last := d.attached[c][q.ID] == a
			if last {
				delete(d.attached[c], q.ID)
			}
			if len(d.attached[c]) == 0 {
				delete(d.attached, c)
			}
			d.attachMu.Unlock()
			if last { // detached: its size no longer counts
				d.dropSize(c, q.ID)
			}
		}()
		for {
			select {
			case <-stop:
				return
			case b := <-sub.C:
				if c.Notify(api.NTerminalOutput, api.TerminalOutput{ID: q.ID, Data: b.Data, Offset: b.Offset}) != nil {
					return
				}
			case code := <-sub.Exit:
				for len(sub.C) > 0 {
					b := <-sub.C
					_ = c.Notify(api.NTerminalOutput, api.TerminalOutput{ID: q.ID, Data: b.Data, Offset: b.Offset})
				}
				_ = c.Notify(api.NTerminalExit, api.TerminalExit{ID: q.ID, Code: code})
				return
			}
		}
	}()
	return api.TerminalAttachResult{Snapshot: snap, Offset: start, NextOffset: next, StartedAt: t.Info().StartedAt}, nil
}

func (d *Daemon) archiveWorkspace(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	w, opt, err := d.archiveParams(ctx, p)
	if err != nil {
		return nil, err
	}
	return d.archive(ctx, w, opt)
}

// archiveParams decodes workspace.archive's params into the workspace and
// options; with delete_branch it asks the forge for merged pull requests,
// so a squash merge counts as landed.
func (d *Daemon) archiveParams(ctx context.Context, p json.RawMessage) (store.Workspace, workspace.ArchiveOptions, error) {
	var q api.WorkspaceArchiveParams
	if err := api.Decode(p, &q); err != nil {
		return store.Workspace{}, workspace.ArchiveOptions{}, err
	}
	w, err := d.resolveWS(q.Workspace)
	if err != nil {
		return w, workspace.ArchiveOptions{}, err
	}
	opt := workspace.ArchiveOptions{Force: q.Force, DeleteBranch: q.DeleteBranch, Stop: q.Stop}
	if q.DeleteBranch {
		opt.MergedHeads = d.mergedHeads(ctx, w, false)
	}
	return w, opt, nil
}

// archiveChecks is workspace.ArchiveChecks plus what only the daemon
// knows: an active session. It sets opt.Ignore to the project's copy_files.
func (d *Daemon) archiveChecks(w store.Workspace, opt *workspace.ArchiveOptions) ([]workspace.ArchiveCheck, error) {
	if proj, err := d.project(w); err == nil {
		opt.Ignore = proj.CopyFiles
	}
	var checks []workspace.ArchiveCheck
	if s, err := d.store.LatestSession(w.ID); err == nil && s.EndedAt == 0 {
		checks = append(checks, sessionCheck(s, opt.Stop))
	}
	more, err := d.ws.ArchiveChecks(w, *opt)
	return append(checks, more...), err
}

// sessionCheck is the archive check of an active session: "stop" when
// archive can stop it (OK with stop), "session" when it cannot – an open
// approval waits for an answer, a handed-off agent runs in the person's
// terminal.
func sessionCheck(s store.Session, stop bool) workspace.ArchiveCheck {
	switch {
	case s.Driver == "external" || s.State == attention.External:
		return workspace.ArchiveCheck{Kind: "session", Reason: fmt.Sprintf("session %s is handed off to your terminal – reclaim it first", s.ID),
			Message: msg.New(msg.HandedOff, "session", s.ID)}
	case s.State == attention.NeedsApproval:
		return workspace.ArchiveCheck{Kind: "session", Reason: fmt.Sprintf("session %s waits for an approval – answer it first", s.ID),
			Message: msg.New(msg.ApprovalOpen, "session", s.ID)}
	}
	c := workspace.ArchiveCheck{Kind: "stop", OK: stop, MidTurn: midTurn(s.State)}
	switch {
	case !stop:
		c.Reason = fmt.Sprintf("session %s is still active (%s) – stop it first, or archive with --stop", s.ID, s.State)
		c.Message = msg.New(msg.SessionActive, "session", s.ID, "state", s.State)
	case c.MidTurn:
		c.Reason = fmt.Sprintf("session %s is working – archive stops it mid-turn, the turn ends unfinished", s.ID)
		c.Message = msg.New(msg.AgentStopsMidTurn, "session", s.ID)
	default:
		c.Reason = fmt.Sprintf("session %s waits for you – archive stops it", s.ID)
		c.Message = msg.New(msg.AgentStops, "session", s.ID)
	}
	return c
}

// midTurn reports whether an active session in state is inside a turn.
func midTurn(state string) bool {
	switch state {
	case attention.Starting, attention.Running, attention.Stalled, attention.RateLimited:
		return true
	}
	return false
}

// StopWait is how long archive waits for a session it stopped to end.
var StopWait = 15 * time.Second

// stopForArchive stops session s and waits until it has ended; archive
// and project.remove use it. The caller holds the workspace lock; Stop
// takes none, and nothing that ends a session after a stop waits for it.
// The caller checked s before something slow (git status), and a prompt
// or an approval takes no workspace lock, so the stop decides again on
// the live state as it stops: an open approval refuses it, and with
// idleOnly (auto-archive) so does a turn or a prompt on its way.
func (d *Daemon) stopForArchive(ctx context.Context, s store.Session, idleOnly bool) error {
	id := s.ID
	err := d.sup.StopIf(id, func(state string, busy bool) error {
		live := s
		live.State = state
		switch c := sessionCheck(live, true); {
		case c.Kind == "session":
			return errors.New(c.Reason)
		case idleOnly && (c.MidTurn || busy):
			return fmt.Errorf("agent working: session %s is in a turn", id)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("stop session %s: %w", id, err)
	}
	deadline := time.Now().Add(StopWait)
	for {
		if s, err := d.store.Session(id); err != nil {
			return err
		} else if s.EndedAt != 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("session %s did not stop within %s", id, StopWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// archive runs teardown, stops the workspace's terminals and removes its
// worktrees. It refuses active sessions and (without Force) uncommitted changes.
func (d *Daemon) archive(ctx context.Context, w store.Workspace, opt workspace.ArchiveOptions) (api.WorkspaceArchiveResult, error) {
	res := api.WorkspaceArchiveResult{}
	unlock, err := d.sup.LockWorkspace(ctx, w.ID)
	if err != nil {
		return res, err
	}
	defer unlock()
	w, err = d.store.Workspace(w.ID)
	if err != nil {
		return res, err
	}
	if w.ArchivedAt != 0 {
		return res, archivedError(w)
	}
	// Every check before the teardown: a refusal must not leave the dev
	// server stopped and the teardown run.
	checks, err := d.archiveChecks(w, &opt)
	if err != nil {
		return res, err
	}
	if err := workspace.ArchiveRefusal(checks); err != nil {
		return res, err
	}
	// Stop the agent only once nothing else refuses, then check again:
	// the stop must not be for nothing, and what the agent did up to its
	// end counts (uncommitted changes).
	for _, c := range checks {
		if c.Kind != "stop" {
			continue
		}
		auto := opt.By == store.ArchivedByAuto
		if c.MidTurn && auto {
			// The sweep stops only an agent that waits for its next prompt.
			return res, fmt.Errorf("agent working: %s", c.Reason)
		}
		if err := d.archiveHold(ctx); err != nil {
			return res, err
		}
		s, err := d.store.LatestSession(w.ID)
		if err != nil {
			return res, err
		}
		// The checks are seconds old: the stop looks at the agent again.
		if err := d.stopForArchive(ctx, s, auto); err != nil {
			return res, fmt.Errorf("%w – archive refused", err)
		}
		res.Stopped = s.ID
		if checks, err = d.archiveChecks(w, &opt); err != nil {
			return res, err
		}
		if err := workspace.ArchiveRefusal(checks); err != nil {
			return res, fmt.Errorf("stopped session %s, but: %w", s.ID, err)
		}
		break
	}
	d.terms.KillWorkspace(w.ID)
	// Teardown undoes what setup made, and only a worktree ran setup: in
	// a direct workspace it would run in the person's own project folder
	// (a `docker compose down -v` there is not ours to run).
	if proj, err := d.project(w); err == nil && proj.Teardown != "" && w.Kind == store.KindWorktree {
		t, err := d.terms.Start(terminal.Spec{WorkspaceID: w.ID, Name: "teardown", Command: shellCommand(proj.Teardown), Dir: w.Path, Env: d.envFor(w)}, true)
		if err != nil {
			res.Teardown = "could not start: " + err.Error()
		} else if code, err := t.WaitContext(ctx, TeardownTimeout); err != nil {
			t.Kill()
			if ctx.Err() != nil { // client gone or daemon stopping: do not archive half-way
				return res, fmt.Errorf("teardown interrupted: %w", ctx.Err())
			}
			res.Teardown = "timed out"
		} else if code != 0 {
			res.Teardown = fmt.Sprintf("failed (exit %d): %s", code, lastLines(t.Output(), 5))
		} else {
			res.Teardown = "ok"
		}
		d.terms.KillWorkspace(w.ID)
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	// The finished turn can still be writing its final snapshot. Keep
	// the worktree until that snapshot has finished using it.
	snap := d.snapLock(w.ID)
	snap.Lock()
	defer snap.Unlock()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if err := d.ws.Archive(w, opt); err != nil {
		return res, err
	}
	d.dropUploadsOf(w.ID) // its worktree took the uploaded files along
	d.publishWS(w)
	// main is the project folder's own workspace: a fresh one follows
	// right away, and the archived one keeps its runs.
	if w.Kind == store.KindMain {
		m, err := d.ws.EnsureMain(w.ProjectID)
		if err != nil {
			return res, fmt.Errorf("archived, but the new main: %w", err)
		}
		res.Main = m.Ref()
		d.publishWS(m)
	}
	return res, nil
}

// archiveHold is a test's hold between archive's checks and the agent's
// stop: with SULKY_TEST_ARCHIVE_GATE=<path> set, archive creates
// <path>.reached and goes on once <path> exists.
func (d *Daemon) archiveHold(ctx context.Context) error {
	if d.archiveGate == "" {
		return nil
	}
	if err := os.WriteFile(d.archiveGate+".reached", nil, 0o600); err != nil {
		return err
	}
	for {
		if _, err := os.Stat(d.archiveGate); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// lastLines returns the last n non-empty lines of terminal output, joined.
func lastLines(b []byte, n int) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-n):], " / ")
}

// attachment is one terminal stream to one client.
type attachment struct{ stop func() }

// stopAttachments ends every terminal stream of a connection that closed.
func (d *Daemon) stopAttachments(c *api.Conn) {
	d.attachMu.Lock()
	as := make([]*attachment, 0, len(d.attached[c]))
	for _, a := range d.attached[c] {
		as = append(as, a)
	}
	d.attachMu.Unlock()
	for _, a := range as {
		a.stop()
	}
}

// connOnce registers fn to run when c closes, once per connection and key:
// a connection lives for days and attaches and resizes terminals all the
// time, and a close hook per call would pile up for as long.
func (d *Daemon) connOnce(c *api.Conn, key string, fn func()) {
	k := connHookKey{c, key}
	if _, loaded := d.connHooks.LoadOrStore(k, struct{}{}); loaded {
		return
	}
	c.OnClose(func() {
		d.connHooks.Delete(k)
		fn()
	})
}

type connHookKey struct {
	c   *api.Conn
	key string
}
