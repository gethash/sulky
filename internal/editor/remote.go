package editor

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/gethash/sulky/internal/paths"
)

// A client on one machine opening files of a daemon on another (#70): the
// editor that runs is one installed where the person sits, told to open
// the path over SSH. Only some editors can; the host is the SSH alias the
// person set up (the app's), never the daemon's own name for itself.

// Remote preferences, the values of [editor] remote besides an editor id.
const (
	RemoteAuto = "auto" // the first installed editor with a remote form
	RemoteOff  = "off"  // never open on another machine
)

// RemoteForm is how an editor is told to open a folder over SSH.
type RemoteForm int

const (
	// RemoteNone: the editor has no way to open files on another machine.
	RemoteNone RemoteForm = iota
	// RemoteVSCode: the VS Code family's `--remote ssh-remote+<host>`
	// before the folder and `--goto file:line`, as the local form
	// otherwise. A .code-workspace file is told apart by its extension.
	// Not tried here against an installed copy: the combination with
	// --goto (the documented form for a file) and a workspace file.
	RemoteVSCode
	// RemoteZed: an ssh://<host>/<path> URL per folder, and for a file
	// ssh://<host>/<file>:<line>. Zed's ssh:// URLs and its :line suffix
	// are from its documentation; the suffix on an ssh URL is not tried.
	RemoteZed
)

// HasRemote reports whether the editor can open files on another machine.
func (e Editor) HasRemote() bool { return e.Remote != RemoteNone }

// NoRemoteReason says why the editor cannot open files on another machine.
// JetBrains IDEs have Gateway, whose jetbrains-gateway:// link wants the
// host, user, port and IDE build spelled out rather than an SSH alias, so
// no stable form is offered; the others have nothing.
func (e Editor) NoRemoteReason() string {
	return e.Name + " cannot open files on another machine"
}

// ValidRemote reports whether v is a value of [editor] remote: empty
// (auto), RemoteAuto, RemoteOff or the id of an editor with a remote form.
func ValidRemote(v string) bool {
	if v == "" || v == RemoteAuto || v == RemoteOff {
		return true
	}
	e, ok := ByID(v)
	return ok && e.HasRemote()
}

// RemoteIDs lists the values [editor] remote takes, for a message.
func RemoteIDs() []string {
	out := []string{RemoteAuto, RemoteOff}
	for _, e := range Editors {
		if e.HasRemote() {
			out = append(out, e.ID)
		}
	}
	return out
}

// RemoteNames lists the editors with a remote form, as a person reads them.
func RemoteNames() []string {
	var out []string
	for _, e := range Editors {
		if e.HasRemote() {
			out = append(out, e.Name)
		}
	}
	return out
}

// ValidHost reports whether host can be an SSH alias here: not empty, no
// space, no slash, and not an ssh option.
func ValidHost(host string) bool {
	return host != "" && !strings.HasPrefix(host, "-") && !strings.ContainsAny(host, " \t\r\n/")
}

// RemoteArgv is the command line that opens the target (paths on the
// remote machine) over SSH on host, and file at line when file is given.
// The editor must be a Found with its command: an app without one cannot
// be told to go remote.
func (f Found) RemoteArgv(host string, t Target, file string, line int) ([]string, error) {
	if !f.HasRemote() {
		return nil, errors.New(f.NoRemoteReason())
	}
	if !ValidHost(host) {
		return nil, fmt.Errorf("%q is not an SSH host", host)
	}
	if !f.CLI {
		return nil, fmt.Errorf("%s has no command on this machine, which opening files on %s needs", f.Name, host)
	}
	switch f.Remote {
	case RemoteVSCode:
		argv := f.Argv(t, file, line)
		return append([]string{argv[0], "--remote", "ssh-remote+" + host}, argv[1:]...), nil
	case RemoteZed:
		argv := []string{f.Path}
		for _, r := range t.roots(f.Roots) {
			argv = append(argv, sshURL(host, r))
		}
		if file != "" {
			argv = append(argv, withLine(sshURL(host, file), line))
		}
		return argv, nil
	}
	return nil, errors.New(f.NoRemoteReason())
}

// sshURL is ssh://host/path with the path escaped as a URL.
func sshURL(host, path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "ssh://" + host + (&url.URL{Path: path}).EscapedPath()
}

// ResolveRemote picks the editor that opens files on another machine from
// found (the editors installed here). override is an editor id the person
// asked for in this call, which wins over pref; pref is [editor] remote:
// RemoteOff, RemoteAuto (or empty) for the first found with a remote form
// and its command, else an editor id.
func ResolveRemote(pref, override string, found []Found) (Found, error) {
	name := pref
	switch {
	case override != "":
		name = override
	case pref == RemoteOff:
		return Found{}, errors.New(`opening on another machine is off ([editor] remote = "off")`)
	}
	if name == "" || name == RemoteAuto {
		var noCLI *Found
		for i, f := range found {
			switch {
			case !f.HasRemote():
			case f.CLI:
				return f, nil
			case noCLI == nil:
				noCLI = &found[i]
			}
		}
		if noCLI != nil {
			return *noCLI, nil // RemoteArgv says why it cannot go
		}
		return Found{}, fmt.Errorf("no editor here can open files on another machine: install %s", joinOr(RemoteNames()))
	}
	e, ok := ByID(name)
	switch {
	case !ok:
		return Found{}, fmt.Errorf("%q is not an editor (%s)", name, strings.Join(IDs()[1:], ", "))
	case !e.HasRemote():
		return Found{}, errors.New(e.NoRemoteReason())
	}
	for _, f := range found {
		if f.ID == name {
			return f, nil
		}
	}
	return Found{}, fmt.Errorf("%s is not installed on this machine", e.Name)
}

func joinOr(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// LocalPath is the PATH to look editors up along on the machine the client
// runs on: its own PATH, with the folders a link to an editor's command
// usually sits in, since an app started from the Dock has only
// /usr/bin:/bin:/usr/sbin:/sbin.
func LocalPath() string {
	p := os.Getenv("PATH")
	have := map[string]bool{}
	for _, d := range filepath.SplitList(p) {
		have[d] = true
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", paths.ExpandHome("~/.local/bin")} {
		if !have[d] {
			p += string(os.PathListSeparator) + d
		}
	}
	return p
}

// OpenRemote finds the editors installed on this machine (along path, in
// appDirs) and builds the command that opens t over SSH on host with the
// editor pref and override pick. See ResolveRemote and RemoteArgv.
func OpenRemote(pref, override, host string, t Target, file string, line int, path string, appDirs []string) (Found, []string, error) {
	f, err := ResolveRemote(pref, override, Detect(path, appDirs))
	if err != nil {
		return Found{}, nil, err
	}
	argv, err := f.RemoteArgv(host, t, file, line)
	if err != nil {
		return f, nil, err
	}
	return f, argv, nil
}
