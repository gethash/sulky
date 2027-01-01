package tui

import (
	"fmt"
	"path"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/hostid"
	"github.com/gethash/sulky/internal/store"
)

// A daemon on another machine (board 932): reached through an overridden
// socket, a forward over SSH. Its files are not here, so the header names
// its host, o prints the host path instead of starting an editor here,
// and attachments go as content when they fit.

// Option sets up a Model beyond what New does.
type Option func(*Model)

// OtherSocket tells the model its socket was overridden (--socket,
// $SULKY_SOCKET): only then may the daemon run on another machine, and the
// model asks for the daemon's machine id after each connect. With the
// default socket the daemon is this machine's, and nothing is asked.
func OtherSocket() Option { return func(m *Model) { m.machine.overridden = true } }

// machine is what the TUI knows of where its daemon runs.
type machine struct {
	overridden bool
	known      bool   // api.version answered since the last connect
	remote     bool   // its machine id is not this machine's (or one is missing)
	host       string // system.check's host of a remote daemon; "" until it answers
	// upMax and upQuota are system.check's upload limits; 0 until it
	// answers, and from a daemon that predates them (limits() then uses
	// the defaults).
	upMax, upQuota int64
	// localID is this machine's id (hostid.Identity; tests pin it).
	localID func() string
}

// machineMsg: api.version answered, the daemon is on another machine or not.
type machineMsg struct{ remote bool }

// hostMsg: system.check named the remote daemon's host ("": no answer).
type hostMsg struct {
	host           string
	upMax, upQuota int64
}

// openThereMsg: o on a workspace of a remote daemon; path is where its
// files are on that machine.
type openThereMsg struct{ path string }

func localID() string {
	id, _ := hostid.Identity()
	return id
}

// remote reports whether the daemon's files may not be on this machine:
// the socket was overridden and the daemon's id differs, or has not been
// read yet (fail closed: until api.version answers, nothing local is
// assumed).
func (m *Model) remote() bool {
	return m.machine.overridden && (!m.machine.known || m.machine.remote)
}

// remoteHost is the host the header names: only a remote daemon's, and
// only once system.check named it.
func (m *Model) remoteHost() string {
	if !m.remote() {
		return ""
	}
	return m.machine.host
}

// hostWords names the daemon's machine in a sentence.
func (m *Model) hostWords() string {
	if h := m.remoteHost(); h != "" {
		return h
	}
	return "another machine"
}

// checkMachine asks api.version for the daemon's machine id. It runs as a
// command, so the TUI never waits on it; an error leaves the id empty,
// which counts as remote.
func (m *Model) checkMachine() tea.Cmd {
	if !m.machine.overridden {
		return nil
	}
	m.machine.known = false
	local := m.machine.localID
	return func() tea.Msg {
		var v api.VersionResult
		_ = m.call(api.MVersion, nil, &v)
		return machineMsg{remote: hostid.Remote(true, v.MachineID, local())}
	}
}

// askHost asks system.check for the host's name, which runs the daemon's
// requirement checks and may take seconds: the header names the host once
// it answers.
func (m *Model) askHost() tea.Cmd {
	return func() tea.Msg {
		var r api.SystemCheckResult
		if err := m.call(api.MSystemCheck, nil, &r); err != nil {
			return hostMsg{}
		}
		return hostMsg{r.Host, r.UploadMax, r.UploadQuota}
	}
}

// updateMachine handles where the daemon runs.
func (m *Model) updateMachine(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case machineMsg:
		m.machine.known, m.machine.remote = true, msg.remote
		plan := m.planAttachments()
		if !msg.remote {
			m.machine.host = ""
			return plan, true
		}
		return tea.Batch(plan, m.askHost()), true
	case hostMsg:
		if msg.host != "" { // an answer; a failed check keeps what was known
			m.machine.host = msg.host
			m.machine.upMax, m.machine.upQuota = msg.upMax, msg.upQuota
		}
		// A file refused against the defaults is judged by the daemon's own.
		return m.replanLimited(), true
	case openThereMsg:
		text := "o: the files are on " + m.hostWords() + " – open them there: " + msg.path
		m.flash, m.flashErr, m.flashBusy, m.flashAt = text, false, true, m.now()
		m.flashPlain = msg.path
		return nil, true
	}
	return nil, false
}

// SSHHost tells the model which SSH host reaches its remote daemon
// ($SULKY_SSH_HOST, which the app sets in the TUIs and terminals it opens
// through its tunnel). With it o starts an editor of this machine that
// opens the files over SSH; without it, or when none can, the foot names
// their path.
func SSHHost(host string) Option { return func(m *Model) { m.sshHost = host } }

// openThere is o for a remote daemon: a local editor cannot open files
// on the daemon's machine by their path, so with the SSH host known the
// first editor here with a remote form opens them over SSH (`sulky ws open`
// starts it, as for a local daemon); else the foot names their path there.
func (m *Model) openThere(ref, what string) tea.Cmd {
	host, env := m.sshHost, m.editorEnv
	pref := editor.RemoteAuto
	if m.editor != nil && m.editor.Remote != "" {
		pref = m.editor.Remote
	}
	return func() tea.Msg {
		var res api.WorkspaceOpenResult
		if err := m.call(api.MWorkspaceOpen, api.WorkspaceOpenParams{Workspace: ref, Remote: true}, &res); err != nil {
			return flashMsg{err.Error(), true}
		}
		if host == "" || m.exec == nil {
			return openThereMsg{res.Target}
		}
		binPath, appDirs := env()
		t := editor.Target{Dir: res.Target, Folders: res.Folders, CodeWorkspace: res.CodeWorkspace}
		f, argv, err := editor.OpenRemote(pref, "", host, t, res.File, res.Line, binPath, appDirs)
		if err != nil {
			return openThereMsg{res.Target}
		}
		if err := m.exec("ws", "open", ref).Run(); err != nil {
			return flashMsg{err.Error(), true}
		}
		return flashMsg{"opened " + what + " in " + f.Name + " on " + host + " · " + argvWords(argv), false}
	}
}

// openWhat names what o opens, for the line that says it opened: a
// worktree, or the folder of the project's own workspace.
func openWhat(w store.Workspace) string {
	if w.Kind == store.KindWorktree {
		return "the worktree"
	}
	return "the folder"
}

// argvWords is the editor's command as the line shows it: the program by
// its name, a path on the daemon's machine cut to its last two elements
// (…/shop/cart-tax).
func argvWords(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if i == 0 {
			a = path.Base(a)
		} else {
			a = shortRemotePath(a)
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}

// shortRemotePath cuts an absolute path, or the path of a ssh:// URL, to
// its last two elements.
func shortRemotePath(a string) string {
	prefix := ""
	if i := strings.Index(a, "://"); i >= 0 {
		j := strings.Index(a[i+3:], "/")
		if j < 0 {
			return a
		}
		prefix, a = a[:i+3+j], a[i+3+j:]
	}
	if strings.HasPrefix(a, "/") && strings.Count(a, "/") > 3 {
		a = "…/" + path.Base(path.Dir(a)) + "/" + path.Base(a)
		if prefix != "" {
			a = "/" + a
		}
	}
	return prefix + a
}

// sizeWords is a file size as the composer shows it: 812 B, 412 KB, 7.2 MB.
func sizeWords(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
