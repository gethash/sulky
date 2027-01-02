// Package paths defines the on-disk layout under SULKY_HOME (default ~/.sulky).
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// MaxSocketPath is the longest Unix socket path that binds: sun_path holds
// 104 bytes on macOS and the BSDs and 108 on Linux, the closing NUL included,
// so 103 and 107 bytes of path.
var MaxSocketPath = map[bool]int{true: 107, false: 103}[runtime.GOOS == "linux"]

// Layout resolves all sulky paths relative to Home.
type Layout struct {
	Home string
}

// Default returns the layout from $SULKY_HOME or ~/.sulky.
func Default() (Layout, error) {
	if h := os.Getenv("SULKY_HOME"); h != "" {
		abs, err := filepath.Abs(h)
		if err != nil {
			return Layout{}, err
		}
		return Layout{Home: abs}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Layout{}, err
	}
	return Layout{Home: filepath.Join(home, ".sulky")}, nil
}

func (l Layout) Config() string              { return filepath.Join(l.Home, "config.toml") }
func (l Layout) DB() string                  { return filepath.Join(l.Home, "sulky.db") }
func (l Layout) RunDir() string              { return filepath.Join(l.Home, "run") }
func (l Layout) APISocket() string           { return filepath.Join(l.RunDir(), "sulky.sock") }
func (l Layout) LockFile() string            { return filepath.Join(l.RunDir(), "sulky.lock") }
func (l Layout) ShimSocketDir() string       { return filepath.Join(l.RunDir(), "s") }
func (l Layout) ShimSocket(id string) string { return filepath.Join(l.ShimSocketDir(), id+".sock") }
func (l Layout) SessionsDir() string         { return filepath.Join(l.Home, "sessions") }
func (l Layout) SessionDir(id string) string { return filepath.Join(l.SessionsDir(), id) }
func (l Layout) Events(id string) string     { return filepath.Join(l.SessionDir(id), "events.jsonl") }
func (l Layout) ShimLog(id string) string    { return filepath.Join(l.SessionDir(id), "shim.log") }
func (l Layout) HarnessStderr(id string) string {
	return filepath.Join(l.SessionDir(id), "harness.stderr.log")
}
func (l Layout) Spec(id string) string { return filepath.Join(l.SessionDir(id), "spec.json") }
func (l Layout) Worktrees() string     { return filepath.Join(l.Home, "worktrees") }
func (l Layout) WorkspaceDir(project, ws string) string {
	return filepath.Join(l.Worktrees(), project, ws)
}
func (l Layout) LogDir() string    { return filepath.Join(l.Home, "logs") }
func (l Layout) DaemonLog() string { return filepath.Join(l.LogDir(), "sulky.log") }

// TurnFile holds the number of a session's running turn for sulky's git
// hooks (SULKY_TURN_FILE); its shim keeps it.
func (l Layout) TurnFile(id string) string { return filepath.Join(l.ShimSocketDir(), id+".turn") }

// AssistedFile holds the value of a session's Assisted-by trailer (agent
// and model) for sulky's git hooks (SULKY_ASSISTED_FILE); the supervisor
// keeps it as the model changes.
func (l Layout) AssistedFile(id string) string {
	return filepath.Join(l.ShimSocketDir(), id+".assisted")
}

// GitHooks is the core.hooksPath of a harness's git: sulky's hooks, which
// add a session's trailers and run the repository's own hooks.
func (l Layout) GitHooks() string { return filepath.Join(l.Home, "hooks") }

// Ensure creates all directories with private permissions.
func (l Layout) Ensure() error {
	for _, d := range []string{l.Home, l.RunDir(), l.ShimSocketDir(), l.SessionsDir(), l.Worktrees(), l.LogDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		// MkdirAll leaves existing directories as they are; sockets, logs
		// and transcripts in them must stay private.
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// CheckSocket returns an error if p is too long for a Unix socket.
func CheckSocket(p string) error {
	if len(p) > MaxSocketPath {
		return fmt.Errorf("socket path too long (%d > %d bytes): %s – use a shorter SULKY_HOME", len(p), MaxSocketPath, p)
	}
	return nil
}

// ResolveSocket is the daemon socket a client connects to: a non-empty
// flag, else $SULKY_SOCKET, else the layout's socket; an override has a
// leading ~ expanded and is resolved to an absolute path. It is for clients only – the daemon, the
// shims and install always use the layout's socket.
func ResolveSocket(flag string, getenv func(string) string) (socket string, overridden bool, err error) {
	switch {
	case flag != "":
		socket, overridden = flag, true
	case getenv("SULKY_SOCKET") != "":
		socket, overridden = getenv("SULKY_SOCKET"), true
	default:
		l, err := Default()
		if err != nil {
			return "", false, err
		}
		socket = l.APISocket()
	}
	// A ~ in SULKY_SOCKET reaches us unexpanded (shells expand it only
	// at the start of a word).
	abs, err := filepath.Abs(ExpandHome(socket))
	if err != nil {
		return "", overridden, err
	}
	if err := CheckSocket(abs); err != nil {
		return "", overridden, err
	}
	return abs, overridden, nil
}

// ExpandHome replaces a leading ~ with the user's home directory.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// WriteFileAtomic replaces path with data and permission mode through a
// temporary file in the same folder and a rename, so a reader (a git hook
// reading the turn file, say) sees the old or the new content, never half
// of it. The folder must exist; nothing is left behind on failure.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), mode)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
