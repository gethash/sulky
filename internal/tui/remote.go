package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/hostid"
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
	// localID is this machine's id (hostid.Identity; tests pin it).
	localID func() string
}

// machineMsg: api.version answered, the daemon is on another machine or not.
type machineMsg struct{ remote bool }

// hostMsg: system.check named the remote daemon's host ("": no answer).
type hostMsg struct{ host string }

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
		return hostMsg{r.Host}
	}
}

// updateMachine handles where the daemon runs.
func (m *Model) updateMachine(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case machineMsg:
		m.machine.known, m.machine.remote = true, msg.remote
		m.planAttachments()
		if !msg.remote {
			m.machine.host = ""
			return nil, true
		}
		return m.askHost(), true
	case hostMsg:
		if msg.host != "" {
			m.machine.host = msg.host
			m.planAttachments()
		}
		return nil, true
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
func (m *Model) openThere(ref, title string) tea.Cmd {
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
		path, appDirs := env()
		t := editor.Target{Dir: res.Target, Folders: res.Folders, CodeWorkspace: res.CodeWorkspace}
		f, _, err := editor.OpenRemote(pref, "", host, t, res.File, res.Line, path, appDirs)
		if err != nil {
			return openThereMsg{res.Target}
		}
		if err := m.exec("ws", "open", ref).Run(); err != nil {
			return flashMsg{err.Error(), true}
		}
		return flashMsg{"opened " + title + " in " + f.Name + " on " + host, false}
	}
}

// remoteAtt is one of the composer's files as a daemon on another machine
// gets it: its content, or why it stays here.
type remoteAtt struct {
	name  string
	size  int64
	att   api.Attachment // with Data when it goes
	stays string         // why it stays here; "" when it goes
}

// remoteAttachments reads the composer's files for a daemon on another
// machine (host names it): what fits goes as content, the rest stays here
// with its reason, as in the app (board 404). The total is held as the CLI
// holds it: a file that would cross it stays here too.
func remoteAttachments(paths []string, host string) []remoteAtt {
	out := make([]remoteAtt, 0, len(paths))
	total := 0
	for _, p := range paths {
		p = localPath(p)
		r := remoteAtt{name: filepath.Base(p)}
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			r.stays = "not found here"
		case fi.IsDir():
			r.stays = "a folder"
		case fi.Size() > attention.RemoteMaxImage: // over every limit: not read
			r.size = fi.Size()
			r.stays = "too large for " + host + " · " + sizeWords(r.size)
		default:
			r.size = fi.Size()
			data, err := os.ReadFile(p)
			if err != nil {
				r.stays = "not readable here"
				break
			}
			a, err := attention.ContentAttachment(r.name, data)
			var refusal *attention.ContentRefusal
			switch {
			case errors.As(err, &refusal) && refusal.TooLarge:
				r.stays = "too large for " + host + " · " + sizeWords(r.size)
			case errors.As(err, &refusal) && refusal.Image:
				r.stays = "not PNG, JPEG, GIF or WebP"
			case err != nil:
				r.stays = "not a picture or text"
			case total+attention.ContentCost(a) > attention.RemoteMaxTotal-attention.RemoteTotalMargin:
				r.stays = fmt.Sprintf("over %d MB together", attention.RemoteMaxTotal>>20)
			default:
				total += attention.ContentCost(a)
				r.att = a
			}
		}
		out = append(out, r)
	}
	return out
}

// planAttachments reads the composer's files again for a remote daemon,
// so the composer can say before sending what goes and what stays here.
// A daemon on this machine reads the paths itself.
func (m *Model) planAttachments() {
	m.attPlan = nil
	if m.remote() && len(m.attachments) > 0 {
		m.attPlan = remoteAttachments(m.attachments, m.hostWords())
	}
}

// sendAttachments is what a prompt carries of the composer's files: their
// paths for a daemon on this machine, for one on another machine the
// content of those that fit, read again as they are now.
func (m *Model) sendAttachments(paths []string) []api.Attachment {
	if !m.remote() {
		return apiAttachments(paths)
	}
	var out []api.Attachment
	for _, r := range remoteAttachments(paths, m.hostWords()) {
		if r.stays == "" {
			out = append(out, r.att)
		}
	}
	return out
}

// remoteAttachmentNotes are the composer's lines for a remote daemon: one
// per file, a refused one with the red dot and its reason in dim, then
// what a daemon there takes.
func (m *Model) remoteAttachmentNotes() []string {
	plan := m.attPlan
	if len(plan) != len(m.attachments) { // not planned yet
		plan = remoteAttachments(m.attachments, m.hostWords())
	}
	var lines []string
	stays := 0
	for _, r := range plan {
		if r.stays != "" {
			stays++
			lines = append(lines, "  "+sErr.Render("●")+" "+r.name+" "+sDim.Render("stays here – "+r.stays))
			continue
		}
		kind := "text"
		if strings.HasPrefix(r.att.MimeType, "image/") {
			kind = "image"
		}
		lines = append(lines, "  "+r.name+" "+sDim.Render(kind+" · "+sizeWords(r.size)))
	}
	host := m.hostWords()
	sum := "sent as content to " + host
	if stays > 0 {
		files := "files stay"
		if stays == 1 {
			files = "file stays"
		}
		sum = fmt.Sprintf("%d %s here: a daemon on %s gets images ≤ %d MB and text ≤ %d MB", stays, files, host, attention.RemoteMaxImage>>20, attention.RemoteMaxText>>20)
	}
	return append(lines, sDim.Render(sum+" · ctrl+x removes them"))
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
