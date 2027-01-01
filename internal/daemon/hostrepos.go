package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/workspace"
)

// inspectTimeout bounds project.inspect_path as a whole; each git call in it
// has its own timeout as well.
const inspectTimeout = 20 * time.Second

// registerHostRepos serves what a client needs to add a project on this
// machine without seeing its disk: fs.dirs completes a typed path,
// project.inspect_path says what a folder is, project.clone fetches a
// repository (clone.go).
func (d *Daemon) registerHostRepos() {
	h := d.api.Handle
	h(api.MFSDirs, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.FSDirsParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return fsDirs(q)
	})
	h(api.MProjectInspect, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectInspectParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.inspectPath(ctx, q)
	})
	h(api.MProjectClone, d.projectClone)
	h(api.MProjectCloneCancel, d.projectCloneCancel)
}

// hostPath makes what a person typed an absolute path on this machine: ~
// is the daemon user's home. A relative path has no meaning for a daemon
// the person does not sit at, so it is refused.
func hostPath(p string) (string, error) {
	bad := func(m string) (string, error) {
		return "", &api.Error{Code: acp.CodeInvalidParams, Message: m}
	}
	switch {
	case p == "":
		return bad("path is empty")
	case strings.ContainsRune(p, 0):
		return bad("path has a NUL byte")
	case p != "~" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p):
		return bad("path " + p + " is relative: start it with / or ~")
	}
	abs := paths.ExpandHome(p)
	if !filepath.IsAbs(abs) {
		return bad("the daemon does not know its home folder")
	}
	return filepath.Clean(abs), nil
}

// fsDirs lists the folders that start with what was typed. It reads names
// and the .git marker only: no file is listed, no content read.
func fsDirs(q api.FSDirsParams) (api.FSDirsResult, error) {
	typed := q.Path
	if typed == "~" {
		typed = "~/"
	}
	dirPart, prefix := typed, ""
	if i := strings.LastIndex(typed, "/"); i >= 0 {
		dirPart, prefix = typed[:i+1], typed[i+1:]
	}
	dir, err := hostPath(dirPart)
	if err != nil {
		return api.FSDirsResult{}, err
	}
	res := api.FSDirsResult{Dir: dir, Prefix: prefix, Dirs: []api.FSDir{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res, nil // not there, or not readable: nothing matches yet
	}
	want := strings.ToLower(prefix)
	var found []api.FSDir
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(strings.ToLower(name), want) || (!q.Hidden && strings.HasPrefix(name, ".")) {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 { // a link to a folder is one
			fi, err := os.Stat(full)
			isDir = err == nil && fi.IsDir()
		}
		if isDir {
			found = append(found, api.FSDir{Name: name, Path: full})
		}
	}
	slices.SortFunc(found, func(a, b api.FSDir) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(found) > api.FSDirsMax {
		found, res.Truncated = found[:api.FSDirsMax], true
	}
	for i := range found {
		head := workspace.ReadHead(found[i].Path)
		found[i].Git, found[i].Branch, found[i].Detached = head.Git, head.Branch, head.Detached
	}
	res.Dirs = append(res.Dirs, found...)
	return res, nil
}

// inspectPath says what a folder that may not be a project yet is.
func (d *Daemon) inspectPath(ctx context.Context, q api.ProjectInspectParams) (api.ProjectInspectResult, error) {
	abs, err := hostPath(q.Path)
	if err != nil {
		return api.ProjectInspectResult{}, err
	}
	res := api.ProjectInspectResult{Path: abs, Branches: []string{}, Remotes: []api.InspectRemote{}}
	fi, err := os.Stat(abs)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
			res.Error = err.Error()
		}
		return res, nil
	}
	res.Exists, res.IsDir = true, fi.IsDir()
	if !res.IsDir {
		return res, nil
	}
	res.Project = d.projectOfPath(abs)
	if !workspace.ReadHead(abs).Git {
		return res, nil
	}
	res.IsGit = true
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()
	info := workspace.Inspect(ctx, abs, api.InspectBranchesMax)
	res.HasCommits, res.DefaultBranch, res.CurrentBranch, res.Error = info.HasCommits, info.DefaultBranch, info.CurrentBranch, info.Err
	if info.Branches != nil {
		res.Branches = info.Branches
	}
	for _, r := range info.Remotes {
		res.Remotes = append(res.Remotes, api.InspectRemote{Name: r.Name, URL: r.URL})
	}
	return res, nil
}

// projectOfPath is the id of the project that has abs (or the folder it
// links to) as one of its repos, "" when there is none.
func (d *Daemon) projectOfPath(abs string) string {
	same := func(p string) bool {
		return p == abs || canonicalPath(p) == canonicalPath(abs)
	}
	cfg := d.config()
	for _, id := range slices.Sorted(maps.Keys(cfg.Project)) {
		for _, r := range cfg.Project[id].Repo {
			if same(filepath.Clean(paths.ExpandHome(r.Path))) {
				return id
			}
		}
	}
	return ""
}

func canonicalPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
