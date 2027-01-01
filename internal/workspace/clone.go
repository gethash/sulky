package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/paths"
)

// CloneTimeout bounds one clone: a big repository over a slow line takes a
// while, a hung one must not run for ever.
var CloneTimeout = 30 * time.Minute

// Clone phases, as git names them in its progress.
const (
	CloneStarting    = "starting"
	CloneCounting    = "counting"
	CloneCompressing = "compressing"
	CloneReceiving   = "receiving"
	CloneResolving   = "resolving"
	CloneCheckout    = "checkout"
)

// CloneURL is a URL ParseCloneURL accepted: Remote is what git is given,
// Name the repository's name for a folder, a repo and a project id.
type CloneURL struct {
	Remote string
	Name   string
}

var (
	// transportHelper: "ext::sh -c …" and "fd::3" start programs (git's
	// remote helpers); none is wanted.
	transportHelper = regexp.MustCompile(`^[A-Za-z0-9+.-]+::`)
	// scpLike is user@host:path, the form ssh remotes are usually pasted in.
	scpLike  = regexp.MustCompile(`^([A-Za-z0-9._-]+)@([A-Za-z0-9.-]+):(.+)$`)
	nameOK   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	progress = regexp.MustCompile(`^(?:remote: )?(Enumerating objects|Counting objects|Compressing objects|Receiving objects|Resolving deltas|Updating files|Checking out files):\s*(?:(\d+)%)?`)
)

// ParseCloneURL accepts what a person clones from and nothing else: an
// https://, ssh://, git:// or file:// URL, an scp-like user@host:path, or an
// absolute path (or ~/…) to a local repository. Plain http, transport
// helpers (ext::, fd::), anything starting with a dash (git would read it
// as an option) and anything with whitespace or control characters are
// refused.
func ParseCloneURL(raw string) (CloneURL, error) {
	bad := func(why string) (CloneURL, error) {
		return CloneURL{}, fmt.Errorf("cannot clone from %q: %s", raw, why)
	}
	s := strings.TrimSpace(raw)
	switch {
	case s == "":
		return bad("no URL given")
	case strings.HasPrefix(s, "-"):
		return bad("a URL does not start with a dash")
	case strings.IndexFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0:
		return bad("a URL has no spaces or control characters")
	case transportHelper.MatchString(s):
		return bad("transport helpers are not allowed")
	}
	var repoPath string
	switch {
	case strings.Contains(s, "://"):
		u, err := url.Parse(s)
		if err != nil {
			return bad("not a valid URL")
		}
		switch strings.ToLower(u.Scheme) {
		case "https", "ssh", "git":
			if u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || strings.HasPrefix(u.User.Username(), "-") {
				return bad("no valid host")
			}
		case "file":
			if u.Host != "" && u.Host != "localhost" {
				return bad("a file:// URL names a path on this machine")
			}
		default:
			return bad("only https, ssh, git and file URLs, user@host:path and local paths are allowed")
		}
		repoPath = u.Path
	case scpLike.MatchString(s):
		m := scpLike.FindStringSubmatch(s)
		if strings.HasPrefix(m[1], "-") || strings.HasPrefix(m[2], "-") {
			return bad("no valid host")
		}
		repoPath = m[3]
	case strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/"):
		s = paths.ExpandHome(s)
		if !filepath.IsAbs(s) {
			return bad("the home folder is unknown")
		}
		repoPath = s
	default:
		return bad("only https, ssh, git and file URLs, user@host:path and local paths are allowed")
	}
	name := path.Base(strings.TrimRight(repoPath, "/"))
	name = strings.TrimSuffix(name, ".git")
	if !nameOK.MatchString(name) || strings.Contains(name, "..") {
		return bad("no repository name in it; name the folder to clone into")
	}
	return CloneURL{Remote: s, Name: name}, nil
}

// CheckCloneTarget refuses a target that exists and is not an empty folder.
func CheckCloneTarget(dir string) error {
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !fi.IsDir():
		return fmt.Errorf("%s exists and is not a folder", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s already exists and is not empty", dir)
	}
	return nil
}

// CloneOptions describe one Clone.
type CloneOptions struct {
	Remote string // from ParseCloneURL
	Dir    string // absolute; absent or an empty folder
	// Progress, if set, is called with what git reports on its progress
	// line: one of the Clone… phases, a percentage within it (-1: none) and
	// the line itself. It runs on the goroutine that reads git's output.
	Progress func(phase string, percent int, line string)
	// Timeout bounds the clone (default CloneTimeout).
	Timeout time.Duration
}

// Clone runs `git clone` of opt.Remote into opt.Dir, authenticated as git
// is on this machine (ssh agent, credential helpers; never a prompt: remoteEnv), and runs
// no code of the repository:
//   - hooks are off (core.hooksPath=/dev/null, as a -c of git itself, so it
//     is not written into the new repo's config) and the transport helper
//     ext is off;
//   - every clean, smudge and process filter configured on this machine
//     (Git LFS, for one) is switched off, so a .gitattributes cannot start
//     a program: LFS files come out as pointer files, `git lfs pull` fetches
//     them later;
//   - submodules are not cloned.
//
// When it fails or ctx ends, what the clone wrote is removed again, but
// only what it created: the folder if it did not exist, else the contents
// of the empty folder it was given.
func Clone(ctx context.Context, opt CloneOptions) error {
	if err := CheckCloneTarget(opt.Dir); err != nil {
		return err
	}
	_, statErr := os.Lstat(opt.Dir)
	created := errors.Is(statErr, fs.ErrNotExist)
	parent := filepath.Dir(opt.Dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	env, err := filtersOff(parent)
	if err != nil {
		return err
	}
	err = runClone(ctx, opt, parent, env)
	if err != nil {
		removeCloned(opt.Dir, created)
	}
	return err
}

func runClone(ctx context.Context, opt CloneOptions, parent string, filterEnv []string) error {
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = CloneTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := append([]string{"-C", parent}, safeConfig...)
	args = append(args, "-c", "core.hooksPath="+os.DevNull, "-c", "protocol.ext.allow=never",
		"clone", "--progress", "--", opt.Remote, opt.Dir)
	cmd := exec.CommandContext(ctx, "git", args...)
	// LC_ALL=C: the progress lines are parsed, and an error is shown as is.
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), remoteEnv(parent)...)
	cmd.Env = append(cmd.Env, filterEnv...)
	// A session of its own: no controlling terminal for ssh to prompt on
	// (a background process asking the terminal would stop for ever), and
	// the whole group goes on cancel, ssh included.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var tail []string // the last lines that are not progress: git's own error
	sc := bufio.NewScanner(stderr)
	sc.Split(scanProgress)
	for sc.Scan() {
		line := sc.Text()
		if phase, pct, ok := parseCloneProgress(line); ok {
			if opt.Progress != nil {
				opt.Progress(phase, pct, line)
			}
			continue
		}
		if line = strings.TrimSpace(line); line != "" {
			tail = append(tail, line)
			if len(tail) > 8 {
				tail = tail[1:]
			}
		}
	}
	err = cmd.Wait()
	switch {
	case err == nil:
		return nil
	case ctx.Err() == context.DeadlineExceeded:
		return fmt.Errorf("git clone took longer than %s", timeout)
	case ctx.Err() != nil:
		return ctx.Err()
	}
	why := cloneFailure(tail, err)
	return fmt.Errorf("git clone failed: %s%s", why, credentialHint(why, err, parent))
}

// cloneFailure is git's reason: its fatal or error lines, else what it said
// last.
func cloneFailure(tail []string, err error) string {
	var why []string
	for _, l := range tail {
		if strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:") {
			why = append(why, l)
		}
	}
	if len(why) == 0 {
		why = tail
	}
	if len(why) == 0 {
		return err.Error()
	}
	return strings.Join(why, "; ")
}

// scanProgress splits git's standard error at \r as well as \n: progress
// lines redraw themselves with a carriage return.
func scanProgress(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// parseCloneProgress reads a progress line ("remote: Compressing objects:
// 100% (3/3)", "Receiving objects:  42% (21/50), 1.2 MiB | 3.0 MiB/s").
func parseCloneProgress(line string) (phase string, percent int, ok bool) {
	m := progress.FindStringSubmatch(line)
	if m == nil {
		return "", 0, false
	}
	switch m[1] {
	case "Enumerating objects", "Counting objects":
		phase = CloneCounting
	case "Compressing objects":
		phase = CloneCompressing
	case "Receiving objects":
		phase = CloneReceiving
	case "Resolving deltas":
		phase = CloneResolving
	default:
		phase = CloneCheckout
	}
	percent = -1
	if m[2] != "" {
		percent, _ = strconv.Atoi(m[2])
	}
	return phase, percent, true
}

// removeCloned takes away what a failed or cancelled clone left: the folder
// if the clone made it, else everything in the empty folder it was given.
func removeCloned(dir string, created bool) {
	if created {
		_ = os.RemoveAll(dir)
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}
