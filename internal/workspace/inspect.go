package workspace

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Head is what a folder's .git says about it, read from files only.
type Head struct {
	// Git: dir holds a .git folder, or a .git file (a worktree or a
	// submodule) that points at one.
	Git bool
	// Branch is the branch HEAD names; empty when HEAD is a commit
	// (Detached) or cannot be read.
	Branch   string
	Detached bool
}

// maxHeadFile bounds what ReadHead reads from a file in a folder it does
// not know: a HEAD or a .git file is one short line.
const maxHeadFile = 4096

// ReadHead reports whether dir is a git repo's top level and which branch
// it is on. It reads .git (and HEAD in it) as files and starts no process,
// so a listing of many folders costs one stat and one small read each, and
// no repo code can run.
func ReadHead(dir string) Head {
	dot := filepath.Join(dir, ".git")
	fi, err := os.Lstat(dot)
	if err != nil {
		return Head{}
	}
	gitDir := dot
	if !fi.IsDir() {
		// A worktree or submodule: ".git" is a file "gitdir: <path>".
		line, ok := readSmall(dot)
		target, found := strings.CutPrefix(line, "gitdir:")
		if !ok || !found {
			return Head{}
		}
		gitDir = strings.TrimSpace(target)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(dir, gitDir)
		}
	}
	h := Head{Git: true}
	line, ok := readSmall(filepath.Join(gitDir, "HEAD"))
	if !ok {
		return h
	}
	if ref, isRef := strings.CutPrefix(line, "ref:"); isRef {
		h.Branch = strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/")
		return h
	}
	h.Detached = line != ""
	return h
}

// readSmall reads the first line of a small file.
func readSmall(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxHeadFile))
	if err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(line), true
}

// Remote is one remote of a repo.
type Remote struct {
	Name string
	URL  string
}

// RepoInfo is what Inspect reads from a git repo.
type RepoInfo struct {
	HasCommits    bool
	DefaultBranch string
	CurrentBranch string
	Branches      []string
	Remotes       []Remote
	// Err: git refused the repo (a folder another user owns, a broken
	// repo); the other fields are then empty.
	Err string
}

// Inspect reads a repo's facts with the daemon's own safe git runner (every
// call is a read with fsmonitor and every configured filter switched off, a
// timeout of its own, no hooks), so a repo that was never looked at before
// cannot run code. dir must be a repo's top level (ReadHead says); limit
// bounds the branch list.
func Inspect(ctx context.Context, dir string, limit int) RepoInfo {
	var info RepoInfo
	read := func(args ...string) (string, error) { return gitReadCtx(ctx, dir, "", args...) }

	o, err := read("for-each-ref", fmt.Sprintf("--count=%d", limit), "--format=%(refname:short)", "refs/heads")
	if err != nil {
		info.Err = headLine(err.Error())
		return info
	}
	info.Branches = lines(o)

	head := ReadHead(dir)
	info.CurrentBranch = head.Branch
	_, err = read("rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	info.HasCommits = err == nil
	if !info.HasCommits {
		// An orphan branch checked out in a repo with history still counts;
		// a read that fails says there are commits (as HasCommits does).
		o, err := read("for-each-ref", "--count=1", "--format=%(objectname)", "refs/heads", "refs/remotes")
		info.HasCommits = err != nil || strings.TrimSpace(o) != ""
	}
	info.DefaultBranch = head.Branch
	if o, err := read("symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		b := strings.TrimPrefix(strings.TrimSpace(o), "origin/")
		if _, err := read("rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			info.DefaultBranch = b
		}
	}
	// -z: "remote.<name>.url\n<value>\0"; a remote's name may hold dots.
	if o, err := read("config", "-z", "--get-regexp", `^remote\..*\.url$`); err == nil {
		for _, e := range strings.Split(o, "\x00") {
			key, val, ok := strings.Cut(e, "\n")
			name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
			if ok && name != "" && name != key {
				info.Remotes = append(info.Remotes, Remote{Name: name, URL: RedactURL(val)})
			}
		}
	}
	return info
}

// RedactURL replaces the password in a remote's URL by ***; the user name
// stays (git@github.com is no secret). An scp-like URL has no password to
// hide. The URL is cut by hand: url.URL would escape the asterisks.
func RedactURL(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}
	authority, tail, hasPath := strings.Cut(rest, "/")
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return raw
	}
	user, _, hasPassword := strings.Cut(authority[:at], ":")
	if !hasPassword {
		return raw
	}
	out := scheme + "://" + user + ":***" + authority[at:]
	if hasPath {
		out += "/" + tail
	}
	return out
}

func headLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}
