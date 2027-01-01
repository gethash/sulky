package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/hostid"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/service"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// checkTimeout bounds each external command of the requirements check.
const checkTimeout = 5 * time.Second

func (d *Daemon) registerSystem() {
	d.api.Handle(api.MSystemCheck, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SystemCheckParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		owner := service.Current()
		cfg := d.config()
		items := []api.CheckItem{checkOwner(owner)}
		if it, ok := checkLinger(runtime.GOOS, owner, service.Linger(ctx)); ok {
			items = append(items, it)
		}
		items = append(items, checkPath(cfg, owner), checkGit(ctx))
		if it, ok := checkNotify(runtime.GOOS, cfg); ok {
			items = append(items, it)
		}
		items = append(items, checkNode(ctx, cfg)...)
		ks := d.keyStoreInfo()
		items = append(items, d.checkHarnesses(cfg)...)
		items = append(items, checkKeyStore(ks))
		items = append(items, checkCLI(owner), d.checkShims(), d.checkLeftovers(cfg))
		host, _ := os.Hostname()
		upMax, upQuota := uploadLimits(cfg.Daemon)
		machineID, home := hostid.Identity()
		res := api.SystemCheckResult{Daemon: Version, API: api.Version, Owner: string(owner), Host: host, OS: osName(), Arch: runtime.GOARCH, MachineID: machineID, Home: home, UploadMax: upMax, UploadQuota: upQuota, KeyStore: &ks, Items: items}
		if q.Credentials {
			res.Credentials = d.checkCredentials(ctx)
		}
		return res, nil
	})
	d.registerLog()
}

var (
	osMu     sync.Mutex
	osCached string
)

// osName names the system the daemon runs on ("macOS 26.2"). A good
// answer is kept; a failed one is tried again next time.
func osName() string {
	osMu.Lock()
	defer osMu.Unlock()
	if osCached == "" {
		name, ok := readOSName()
		if !ok {
			return name
		}
		osCached = name
	}
	return osCached
}

func readOSName() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		if v, err := output(ctx, "sw_vers", "-productVersion"); err == nil && strings.TrimSpace(v) != "" {
			return "macOS " + strings.TrimSpace(v), true
		}
		return "macOS", false
	case "linux":
		if b, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
					return strings.Trim(v, `"'`), true
				}
			}
		}
	}
	return runtime.GOOS, true
}

// checkOwner: one launchd agent (on Linux: the systemd user unit) should
// run the daemon, and only one.
func checkOwner(owner service.Owner) api.CheckItem {
	it := api.CheckItem{ID: "daemon", Title: "daemon", Status: api.CheckOK}
	switch owner {
	case service.OwnerApp:
		it.Detail = "started by the sulky app (Login Items)"
		if service.Loaded(service.InstallLabel) {
			it.Status, it.Detail, it.Fix = api.CheckWarn, "the app runs the daemon, and a launchd agent from `sulky install` is registered too", "sulky uninstall"
		}
	case service.OwnerInstall:
		it.Detail = "started by " + serviceManager() + " (sulky install)"
		if service.AppLoaded() {
			it.Status, it.Detail, it.Fix = api.CheckWarn, "`sulky install` runs the daemon, and the sulky app registered its own too", "sulky uninstall, or turn the app off under System Settings › General › Login Items"
		}
	default:
		it.Status, it.Detail = api.CheckInfo, "started by hand: it stops with its terminal and does not start at login"
		switch runtime.GOOS {
		case "darwin":
			it.Fix = "sulky install, or the sulky app"
		case "linux":
			it.Fix = "sulky install (a systemd user unit)"
		}
	}
	return it
}

// serviceManager names what `sulky install` uses on this system.
func serviceManager() string {
	if runtime.GOOS == "linux" {
		return "systemd"
	}
	return "launchd"
}

// checkLinger (Linux): without linger systemd stops the person's user
// manager when their last login session ends, and with it the daemon and
// every session (docs/guide/linux.md). Only a warning for the unit of
// `sulky install`, which is meant to keep running.
func checkLinger(goos string, owner service.Owner, linger string) (api.CheckItem, bool) {
	if goos != "linux" || linger == "" {
		return api.CheckItem{}, false
	}
	it := api.CheckItem{ID: "linger", Title: "after logout", Status: api.CheckOK, Detail: "keeps running (loginctl linger is on)"}
	if linger != "yes" {
		it.Status, it.Fix = api.CheckInfo, "loginctl enable-linger"
		if owner == service.OwnerInstall {
			it.Status = api.CheckWarn
		}
		it.Detail = "linger is off: the daemon and every session stop when your last login session ends"
	}
	return it, true
}

// checkNotify (outside macOS): with no Notification Center, ntfy is the
// only way a notification leaves the daemon besides a connected client.
func checkNotify(goos string, cfg *config.Config) (api.CheckItem, bool) {
	if goos == "darwin" {
		return api.CheckItem{}, false
	}
	it := api.CheckItem{ID: "notify", Title: "notifications", Status: api.CheckOK, Detail: "ntfy: " + cfg.Notify.NtfyURL}
	if cfg.Notify.NtfyURL == "" {
		it.Status = api.CheckInfo
		it.Detail = "no ntfy topic: nothing tells you when a session waits unless a client is connected"
		it.Fix = "set [notify] ntfy_url = \"https://ntfy.sh/<a long random topic>\" in config.toml, subscribe to it in the ntfy app, then sulky notify test"
	}
	return it, true
}

// checkPath: under launchd or systemd the daemon needs [daemon] path to
// find npx, node or opencode.
func checkPath(cfg *config.Config, owner service.Owner) api.CheckItem {
	it := api.CheckItem{ID: "path", Title: "PATH", Status: api.CheckOK, Detail: os.Getenv("PATH")}
	if cfg.Daemon.SearchPath() == "" {
		if owner != service.OwnerManual {
			it.Status = api.CheckWarn
			it.Detail = "no [daemon] path: " + serviceManager() + "'s minimal " + os.Getenv("PATH")
			it.Fix = "sulky path --save (from a shell where npx and your harnesses work)"
		} else {
			it.Detail += " (from the daemon's start; [daemon] path is not set)"
		}
	}
	return it
}

func checkGit(ctx context.Context) api.CheckItem {
	it := api.CheckItem{ID: "git", Title: "git", Status: api.CheckError}
	fix := "install git"
	if runtime.GOOS == "darwin" {
		fix = "xcode-select --install"
	}
	p, err := exec.LookPath("git")
	if err != nil {
		it.Detail, it.Fix = "git not found in PATH", fix
		return it
	}
	// /usr/bin/git without the Command Line Tools is a stub that opens an
	// installer dialog when run; xcode-select -p asks without a dialog.
	if runtime.GOOS == "darwin" && p == "/usr/bin/git" && run(ctx, "xcode-select", "-p") != nil {
		it.Detail, it.Fix = "the Command Line Tools are not installed (/usr/bin/git is only a stub)", fix
		return it
	}
	out, err := output(ctx, p, "--version")
	if err != nil {
		it.Detail, it.Fix = fmt.Sprintf("%s --version: %v", p, err), fix
		return it
	}
	it.Status, it.Detail = api.CheckOK, strings.TrimSpace(out)
	return it
}

// keyStoreInfo says which store holds the keys and tokens.
func (d *Daemon) keyStoreInfo() api.KeyStoreInfo {
	info, err := d.keys.Info()
	out := api.KeyStoreInfo{Kind: info.Kind, Setting: info.Setting, Path: info.Path, Detail: info.Detail}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// checkKeyStore is the key store as a line of the check: what holds API
// keys and forge tokens here, and what that protects against.
func checkKeyStore(ks api.KeyStoreInfo) api.CheckItem {
	it := api.CheckItem{ID: "keystore", Title: "key store", Status: api.CheckOK}
	switch {
	case ks.Error != "":
		it.Status, it.Detail = api.CheckWarn, ks.Error
		it.Fix = "set key_store under [daemon] in config.toml to auto, keychain, systemd-creds or file"
		return it
	case ks.Kind == keystore.Keychain:
		it.Detail = "the macOS keychain"
	case ks.Kind == keystore.SystemdCreds:
		it.Detail = "systemd-creds (encrypted files in " + ks.Path + ")"
	default:
		it.Detail = "files in " + ks.Path + " (mode 0600; protected by Unix permissions only)"
	}
	if ks.Detail != "" {
		it.Status = api.CheckInfo
		it.Detail += ": " + ks.Detail
		if ks.Kind == keystore.File {
			it.Fix = "systemd-creds --user needs systemd 256 or later and a running user manager; until then the files are used (key_store = \"file\" silences this)"
		}
	}
	return it
}

// checkCredentials reads each project's origin with every prompt off, one
// entry per git repository, a few at a time. Only a system.check with
// credentials asks for it: it talks to the network.
func (d *Daemon) checkCredentials(ctx context.Context) []api.CredentialCheck {
	cfg := d.config()
	var jobs []api.CredentialCheck
	dirs := map[int]string{}
	for _, id := range cfg.ProjectIDs() {
		repos, err := d.store.Repos(id)
		if err != nil {
			continue
		}
		for _, r := range repos {
			if !r.IsGit {
				continue
			}
			dirs[len(jobs)] = r.Path
			jobs = append(jobs, api.CredentialCheck{Project: id, Repo: r.Name})
		}
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range jobs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			j := &jobs[i]
			j.State, j.Detail = workspace.RemoteAccess(ctx, dirs[i])
			if j.State != workspace.AccessNoOrigin {
				if u, err := workspace.RemoteURL(store.WorkspaceRepo{RepoID: j.Project + "/" + j.Repo, Path: dirs[i]}); err == nil {
					j.Remote = forge.Redact(u)
				}
			}
		}()
	}
	wg.Wait()
	return jobs
}

// checkNode looks for node and npx when a harness runs through npx (the
// Claude adapter does by default). Missing is an error when a project uses
// such a harness.
func checkNode(ctx context.Context, cfg *config.Config) []api.CheckItem {
	needed, used := false, false
	for name, h := range cfg.Harness {
		if len(h.Command) > 0 && filepath.Base(h.Command[0]) == "npx" {
			needed = true
			used = used || harnessUsed(cfg, name)
		}
	}
	if !needed {
		return nil
	}
	it := api.CheckItem{ID: "node", Title: "Node.js (npx)", Status: api.CheckWarn}
	if used {
		it.Status = api.CheckError
	}
	it.Fix = "install Node.js (https://nodejs.org)"
	if _, err := exec.LookPath("brew"); err == nil {
		it.Fix = "brew install node"
	}
	if _, err := exec.LookPath("npx"); err != nil {
		it.Detail = "npx not found in PATH; the npx-based harness adapters need it"
		return []api.CheckItem{it}
	}
	out, err := output(ctx, "node", "--version")
	if err != nil {
		it.Detail = "npx found, but node --version failed: " + err.Error()
		return []api.CheckItem{it}
	}
	return []api.CheckItem{{ID: "node", Title: "Node.js (npx)", Status: api.CheckOK, Detail: "node " + strings.TrimSpace(out)}}
}

// checkHarnesses: installed, logged in (subscription) or with a key
// (api_key). A harness no project uses only informs.
func (d *Daemon) checkHarnesses(cfg *config.Config) []api.CheckItem {
	var out []api.CheckItem
	for _, name := range slices.Sorted(maps.Keys(cfg.Harness)) {
		h := cfg.Harness[name]
		used := harnessUsed(cfg, name)
		bad := api.CheckInfo
		if used {
			bad = api.CheckError
		}
		it := api.CheckItem{ID: "harness:" + name, Title: "harness " + name, Status: api.CheckOK}
		if _, err := harness.Executable(h); err != nil {
			it.Status, it.Detail = bad, err.Error()
			out = append(out, it)
			continue
		}
		it.Detail = harness.Version(h) + ", " + h.Auth
		if !used {
			it.Detail += ", no project uses it"
		}
		switch h.Auth {
		case "api_key":
			if _, err := d.keys.Get(harness.KeychainService, name); errors.Is(err, keystore.ErrNotFound) {
				it.Status, it.Detail, it.Fix = bad, it.Detail+": no API key in the key store", "sulky harness key set "+name
			} else if err != nil {
				it.Status, it.Detail, it.Fix = bad, it.Detail+": the key store does not answer: "+err.Error(), "see the key store line below; `key_store` under [daemon] in config.toml picks it"
			}
		case "subscription":
			// Only a warning even when used: the places are a guess at the
			// harness's internals and may change with its versions.
			if where, checked := harness.Login(h); checked && where == "" {
				it.Status = api.CheckInfo
				if used {
					it.Status = api.CheckWarn
				}
				it.Detail += ": no login found (" + strings.Join(h.Login, ", ") + ")"
				it.Fix = cmp.Or(h.LoginFix, "log in with the harness's own command line tool")
			}
		}
		out = append(out, it)
		if hi, ok := checkHandoff(name, h, used); ok {
			out = append(out, hi)
		}
	}
	return out
}

// checkHandoff: the program a handed-off session is resumed with is on the
// PATH. sulky itself does not need it, so even a used harness only warns.
func checkHandoff(name string, h config.Harness, used bool) (api.CheckItem, bool) {
	prog := harness.ResumeProgram(h)
	if prog == "" {
		return api.CheckItem{}, false
	}
	it := api.CheckItem{ID: "handoff:" + name, Title: "handoff " + name, Status: api.CheckOK}
	if p, err := exec.LookPath(prog); err == nil {
		it.Detail = p
		return it, true
	}
	it.Status, it.Fix = api.CheckInfo, h.ResumeInstall
	if used {
		it.Status = api.CheckWarn
	}
	it.Detail = "`" + prog + "` is not on the PATH: a handed-off session cannot be continued with it"
	return it, true
}

// checkCLI: `sulky` on the PATH should be this daemon's binary (the app
// links it from its bundle).
func checkCLI(owner service.Owner) api.CheckItem {
	it := api.CheckItem{ID: "cli", Title: "sulky command", Status: api.CheckOK}
	exe, err := os.Executable()
	if err != nil {
		it.Status, it.Detail = api.CheckInfo, err.Error()
		return it
	}
	exe, _ = filepath.EvalSymlinks(exe)
	fix := "ln -s " + harness.ShellQuote(exe) + " /usr/local/bin/sulky"
	p, err := exec.LookPath("sulky")
	if err != nil {
		it.Status, it.Detail, it.Fix = api.CheckInfo, "sulky is not on the PATH", fix
		if owner == service.OwnerApp {
			it.Fix = "use “Install Command Line Tool” in the app, or: " + fix
		}
		return it
	}
	if real, _ := filepath.EvalSymlinks(p); real != exe {
		it.Status, it.Detail, it.Fix = api.CheckWarn, fmt.Sprintf("sulky on the PATH is %s, the daemon runs %s", p, exe), "ln -sf "+harness.ShellQuote(exe)+" "+harness.ShellQuote(p)
		return it
	}
	it.Detail = p
	return it
}

// checkShims: after an update, running sessions keep their old shim until
// they end or are reclaimed. That works; it is only worth knowing.
func (d *Daemon) checkShims() api.CheckItem {
	it := api.CheckItem{ID: "shims", Title: "sessions", Status: api.CheckOK}
	sessions, err := d.store.OpenSessions()
	if err != nil {
		it.Status, it.Detail = api.CheckWarn, err.Error()
		return it
	}
	var older []string
	for _, s := range sessions {
		if s.ShimVersion != Version {
			v := s.ShimVersion
			if v == "" {
				v = "before M7"
			}
			older = append(older, s.ID+" ("+v+")")
		}
	}
	it.Detail = fmt.Sprintf("%d active", len(sessions))
	if len(older) > 0 {
		it.Status = api.CheckInfo
		it.Detail = fmt.Sprintf("%d of %d active sessions run on an older sulky: %s; they keep working, a reclaim moves them to %s", len(older), len(sessions), strings.Join(older, ", "), Version)
	}
	return it
}

// leftovers are the active sessions whose project is no longer in
// config.toml, as "id (project/workspace)": no list shows them and
// nothing ends them, so only the person's stop does. Removing a project
// stops its sessions; this catches a project taken out by hand.
func (d *Daemon) leftovers(cfg *config.Config) (ids, shown []string, err error) {
	sessions, err := d.store.OpenSessions()
	if err != nil {
		return nil, nil, err
	}
	for _, s := range sessions {
		w, err := d.store.Workspace(s.WorkspaceID)
		if err != nil {
			continue
		}
		if _, ok := cfg.Project[w.ProjectID]; ok {
			continue
		}
		ids = append(ids, s.ID)
		shown = append(shown, s.ID+" ("+w.Ref()+")")
	}
	return ids, shown, nil
}

// checkLeftovers reports the sessions of removed projects, with the stop
// that ends them; it stops nothing itself.
func (d *Daemon) checkLeftovers(cfg *config.Config) api.CheckItem {
	it := api.CheckItem{ID: "leftovers", Title: "removed projects", Status: api.CheckOK, Detail: "no session left running"}
	ids, shown, err := d.leftovers(cfg)
	switch {
	case err != nil:
		it.Status, it.Detail = api.CheckWarn, err.Error()
	case len(ids) > 0:
		it.Status = api.CheckWarn
		it.Detail = fmt.Sprintf("%d session(s) of projects no longer in config.toml keep running, shown nowhere: %s", len(ids), strings.Join(shown, ", "))
		it.Fix = "sulky s stop " + strings.Join(ids, " ")
	}
	return it
}

func harnessUsed(cfg *config.Config, name string) bool {
	for _, p := range cfg.Project {
		if p.Harness == name {
			return true
		}
	}
	return false
}

// worse returns the more severe of two check statuses.
func worse(a, b string) string {
	order := []string{api.CheckOK, api.CheckInfo, api.CheckWarn, api.CheckError}
	if slices.Index(order, a) >= slices.Index(order, b) {
		return a
	}
	return b
}

func run(ctx context.Context, name string, args ...string) error {
	_, err := output(ctx, name, args...)
	return err
}

func output(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(out) > 0 {
			return string(out), fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return string(out), err
	}
	return string(out), nil
}
