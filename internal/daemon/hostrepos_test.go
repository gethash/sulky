package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
)

// hostEnv is a daemon without projects; its HOME is the test's home, so
// "~" in a path is e.layout.Home.
func hostEnv(t *testing.T, cfg string) *env {
	e := newEnv(t)
	e.writeConfig(cfg)
	e.startDaemon()
	return e
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) fsDirs(path string, hidden bool) api.FSDirsResult {
	e.t.Helper()
	var res api.FSDirsResult
	e.must(api.MFSDirs, api.FSDirsParams{Path: path, Hidden: hidden}, &res)
	return res
}

func dirNames(r api.FSDirsResult) []string {
	var out []string
	for _, d := range r.Dirs {
		out = append(out, d.Name)
	}
	return out
}

func TestFSDirs(t *testing.T) {
	e := hostEnv(t, "")
	src := filepath.Join(e.layout.Home, "src")
	mkdirs(t, filepath.Join(src, "Alpine"), filepath.Join(src, "beta"), filepath.Join(src, ".hidden"), filepath.Join(src, "alphabet", "inner"))
	gitRepo(t, filepath.Join(src, "alpha"))
	gitIn(t, filepath.Join(src, "alpha"), "checkout", "-q", "-b", "feature/x")
	gitRepo(t, filepath.Join(src, "detached"))
	gitIn(t, filepath.Join(src, "detached"), "checkout", "-q", "--detach")
	if err := os.WriteFile(filepath.Join(src, "alp-file.txt"), []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "alpha"), filepath.Join(src, "al-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(src, "alp-file.txt"), filepath.Join(src, "al-filelink")); err != nil {
		t.Fatal(err)
	}

	// A prefix, matched without regard to case, sorted the same way; a
	// file and a link to a file are never listed, a link to a folder is.
	res := e.fsDirs("~/src/AL", false)
	if want := []string{"al-link", "alpha", "alphabet", "Alpine"}; !slices.Equal(dirNames(res), want) {
		t.Fatalf("~/src/AL: %v, want %v", dirNames(res), want)
	}
	if res.Dir != src || res.Prefix != "AL" || res.Truncated {
		t.Fatalf("result: %+v", res)
	}
	byName := map[string]api.FSDir{}
	for _, d := range res.Dirs {
		byName[d.Name] = d
	}
	if a := byName["alpha"]; !a.Git || a.Branch != "feature/x" || a.Detached || a.Path != filepath.Join(src, "alpha") {
		t.Fatalf("alpha: %+v", a)
	}
	if l := byName["al-link"]; !l.Git || l.Branch != "feature/x" {
		t.Fatalf("a link to a repo: %+v", l)
	}
	if a := byName["alphabet"]; a.Git || a.Branch != "" {
		t.Fatalf("alphabet is no repo: %+v", a)
	}

	// A trailing slash lists everything; hidden folders only on request.
	if got, want := dirNames(e.fsDirs("~/src/", false)), []string{"al-link", "alpha", "alphabet", "Alpine", "beta", "detached"}; !slices.Equal(got, want) {
		t.Fatalf("~/src/: %v, want %v", got, want)
	}
	if got := dirNames(e.fsDirs(src+"/", true)); !slices.Contains(got, ".hidden") || len(got) != 7 {
		t.Fatalf("with hidden: %v", got)
	}
	if d := e.fsDirs("~/src/de", false).Dirs; len(d) != 1 || !d[0].Git || !d[0].Detached || d[0].Branch != "" {
		t.Fatalf("a detached HEAD: %+v", d)
	}
	// "~" alone is the home folder.
	if got := dirNames(e.fsDirs("~", false)); !slices.Contains(got, "src") {
		t.Fatalf("~ lists %v", got)
	}
	// A folder that is not there: nothing yet, no error.
	if r := e.fsDirs("~/nowhere/x", false); len(r.Dirs) != 0 {
		t.Fatalf("nowhere: %+v", r)
	}
	// A path to a file: nothing (a file is never listed).
	if r := e.fsDirs("~/src/alp-file.txt/", false); len(r.Dirs) != 0 {
		t.Fatalf("a file as folder: %+v", r)
	}
	// Relative paths, other users' homes, nothing at all: refused.
	for _, p := range []string{"src/al", "./src", "", "~other/src", "../x"} {
		if err := e.call(api.MFSDirs, api.FSDirsParams{Path: p}, nil); err == nil {
			t.Errorf("fs.dirs %q was accepted", p)
		}
	}
}

func TestFSDirsCap(t *testing.T) {
	e := hostEnv(t, "")
	many := filepath.Join(e.layout.Home, "many")
	for i := range api.FSDirsMax + 5 {
		mkdirs(t, filepath.Join(many, fmt.Sprintf("d%03d", i)))
	}
	res := e.fsDirs("~/many/d", false)
	if len(res.Dirs) != api.FSDirsMax || !res.Truncated || res.Dirs[0].Name != "d000" || res.Dirs[api.FSDirsMax-1].Name != fmt.Sprintf("d%03d", api.FSDirsMax-1) {
		t.Fatalf("%d folders, truncated %v, first %s", len(res.Dirs), res.Truncated, res.Dirs[0].Name)
	}
	if res = e.fsDirs("~/many/d00", false); len(res.Dirs) != 10 || res.Truncated {
		t.Fatalf("d00: %d folders, truncated %v", len(res.Dirs), res.Truncated)
	}
}

func (e *env) inspect(path string) api.ProjectInspectResult {
	e.t.Helper()
	var res api.ProjectInspectResult
	e.must(api.MProjectInspect, api.ProjectInspectParams{Path: path}, &res)
	return res
}

func TestInspectPath(t *testing.T) {
	e := hostEnv(t, "")
	home := e.layout.Home
	repo := filepath.Join(home, "src", "web")
	gitRepo(t, repo)
	gitIn(t, repo, "branch", "develop")
	gitIn(t, repo, "remote", "add", "origin", "https://user:s3cret@example.invalid/org/web.git")
	gitIn(t, repo, "remote", "add", "up.stream", "git@example.invalid:org/web.git")
	// A token given as the user name is as secret as a password.
	gitIn(t, repo, "remote", "add", "tok", "https://ghp_secret@example.invalid/org/web.git")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/develop", "HEAD")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	gitIn(t, repo, "checkout", "-q", "-b", "feature/x")

	res := e.inspect("~/src/web")
	if !res.Exists || !res.IsDir || !res.IsGit || !res.HasCommits || res.Path != repo || res.Project != "" || res.Error != "" {
		t.Fatalf("repo: %+v", res)
	}
	if res.DefaultBranch != "develop" || res.CurrentBranch != "feature/x" {
		t.Fatalf("branches: default %q current %q", res.DefaultBranch, res.CurrentBranch)
	}
	if want := []string{"develop", "feature/x", "main"}; !slices.Equal(res.Branches, want) {
		t.Fatalf("branches %v, want %v", res.Branches, want)
	}
	want := []api.InspectRemote{{Name: "origin", URL: "https://***@example.invalid/org/web.git"}, {Name: "up.stream", URL: "git@example.invalid:org/web.git"},
		{Name: "tok", URL: "https://***@example.invalid/org/web.git"}}
	if !slices.Equal(res.Remotes, want) {
		t.Fatalf("remotes %+v, want %+v", res.Remotes, want)
	}

	// Without origin/HEAD the default is the branch checked out.
	plain := filepath.Join(home, "src", "plain")
	gitRepo(t, plain)
	if r := e.inspect(plain); r.DefaultBranch != "main" || len(r.Remotes) != 0 || !slices.Equal(r.Branches, []string{"main"}) {
		t.Fatalf("plain: %+v", r)
	}

	// A repo without a commit.
	empty := filepath.Join(home, "src", "empty")
	mkdirs(t, empty)
	gitIn(t, empty, "init", "-q", "-b", "trunk")
	if r := e.inspect(empty); !r.IsGit || r.HasCommits || r.DefaultBranch != "trunk" || len(r.Branches) != 0 {
		t.Fatalf("empty: %+v", r)
	}

	// A folder that is no repo, a file, a path that is not there.
	mkdirs(t, filepath.Join(home, "notes"))
	if r := e.inspect("~/notes"); !r.Exists || !r.IsDir || r.IsGit || r.Branches == nil || r.Remotes == nil {
		t.Fatalf("folder: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(home, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := e.inspect("~/f.txt"); !r.Exists || r.IsDir || r.IsGit {
		t.Fatalf("file: %+v", r)
	}
	if r := e.inspect("~/missing"); r.Exists || r.IsDir || r.IsGit || r.Path != filepath.Join(home, "missing") {
		t.Fatalf("missing: %+v", r)
	}
	if err := e.call(api.MProjectInspect, api.ProjectInspectParams{Path: "src/web"}, nil); err == nil {
		t.Fatal("a relative path was accepted")
	}

	// A folder that is a project's repo already says which project. The
	// link to it does too.
	var added store.Project
	e.must(api.MProjectAdd, api.ProjectAddParams{ID: "webapp", Repos: []api.ProjectRepo{{Name: "web", Path: repo}}}, &added)
	if r := e.inspect("~/src/web"); r.Project != "webapp" {
		t.Fatalf("already a project: %+v", r)
	}
	if err := os.Symlink(repo, filepath.Join(home, "weblink")); err != nil {
		t.Fatal(err)
	}
	if r := e.inspect("~/weblink"); r.Project != "webapp" {
		t.Fatalf("a link to a project: %+v", r)
	}
	if r := e.inspect(plain); r.Project != "" {
		t.Fatalf("plain: %+v", r)
	}
}

// A repo's own config cannot make inspecting it run anything: an fsmonitor
// hook and a filter driver stay unused.
func TestInspectRunsNoRepoCode(t *testing.T) {
	e := hostEnv(t, "")
	repo := filepath.Join(e.layout.Home, "src", "evil")
	gitRepo(t, repo)
	marker := filepath.Join(e.layout.Home, "ran")
	hook := filepath.Join(e.layout.Home, "hook.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "config", "core.fsmonitor", hook)
	gitIn(t, repo, "config", "core.hooksPath", e.layout.Home)
	gitIn(t, repo, "config", "gpg.program", hook)
	if r := e.inspect(repo); !r.IsGit || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("inspecting a repo ran code of its config")
	}
}

// ---- project.clone ----

// watch subscribes to every event before a call that causes some.
func (e *env) watch() *api.Client {
	e.t.Helper()
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.Close() })
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		e.t.Fatal(err)
	}
	return c
}

// cloneEnd reads events until the clone's end, and returns the progress
// that came before it.
func cloneEnd(t *testing.T, c *api.Client) (progress []api.CloneProgress, done api.CloneDone) {
	t.Helper()
	timeout := time.After(60 * time.Second)
	for {
		select {
		case ev := <-c.Events:
			switch ev.Type {
			case bus.ProjectCloneProgress:
				var p api.CloneProgress
				decodeData(t, ev.Data, &p)
				progress = append(progress, p)
			case bus.ProjectCloneDone:
				decodeData(t, ev.Data, &done)
				return progress, done
			}
		case <-timeout:
			t.Fatalf("no end of the clone; progress so far: %+v", progress)
		}
	}
}

func decodeData(t *testing.T, data any, v any) {
	t.Helper()
	b, err := json.Marshal(data)
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// bareOf makes a bare repository named name.git with two commits and a
// branch, to clone from.
func bareOf(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	gitRepo(t, work)
	commitFile(t, work, "README", "second commit")
	gitIn(t, work, "branch", "develop")
	bare := filepath.Join(root, name+".git")
	gitIn(t, root, "clone", "-q", "--bare", work, bare)
	return bare
}

// globalGitConfig writes a gitconfig that runs a program at checkout: a
// hooks folder with post-checkout and a filter that smudges every file.
// Plain git clone with it writes marker and smudged; project.clone must
// write neither.
func globalGitConfig(t *testing.T, root string) (cfg, hookMarker, filterMarker string) {
	t.Helper()
	hooks := filepath.Join(root, "global-hooks")
	mkdirs(t, hooks)
	hookMarker, filterMarker = filepath.Join(root, "hook-ran"), filepath.Join(root, "filter-ran")
	if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\ntouch "+hookMarker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg = filepath.Join(root, "gitconfig")
	smudge := filepath.Join(root, "smudge.sh")
	if err := os.WriteFile(smudge, []byte("#!/bin/sh\ntouch "+filterMarker+"\ncat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("[core]\n\thooksPath = %s\n[filter \"evil\"]\n\tsmudge = %s\n\trequired = true\n", hooks, smudge)
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfg, hookMarker, filterMarker
}

func TestProjectClone(t *testing.T) {
	root := t.TempDir()
	// The source has a file for the filter of the person's global config.
	work := filepath.Join(root, "work")
	gitRepo(t, work)
	if err := os.WriteFile(filepath.Join(work, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitFile(t, work, "a.txt", "a text file")
	gitIn(t, work, "add", ".gitattributes")
	gitIn(t, work, "commit", "-qm", "attributes")
	gitIn(t, work, "branch", "develop")
	bare := filepath.Join(root, "widgets.git")
	gitIn(t, root, "clone", "-q", "--bare", work, bare)

	gcfg, hookMarker, filterMarker := globalGitConfig(t, root)
	// Control: plain git runs both with this config, so no marker below
	// means sulky kept them off, not that the setup does nothing.
	ctl := exec.Command("git", "clone", "-q", "file://"+bare, filepath.Join(root, "control"))
	ctl.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+gcfg, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := ctl.CombinedOutput(); err != nil {
		t.Fatalf("control clone: %v %s", err, out)
	}
	for _, m := range []string{hookMarker, filterMarker} {
		if _, err := os.Stat(m); err != nil {
			t.Fatalf("the control clone did not run %s: the test would prove nothing", filepath.Base(m))
		}
		os.Remove(m)
	}

	e := newEnv(t)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command  = [%q]
auth     = "provider"
ask_mode = "default"
stops    = { plan = ["plan"], ask = ["default"] }
`, fakeBin))
	e.extraEnv = []string{"GIT_CONFIG_GLOBAL=" + gcfg}
	e.startDaemon()
	c := e.watch()

	// A clone without a target goes to [daemon] clone_dir, which defaults to ~/src.
	var res api.ProjectCloneResult
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: "file://" + bare, Name: "The Widgets"}, &res)
	dest := filepath.Join(e.layout.Home, "src", "widgets")
	if res.Dir != dest || res.ID != "widgets" || res.CloneID == "" {
		t.Fatalf("result %+v, want dir %s", res, dest)
	}
	progress, done := cloneEnd(t, c)
	if done.CloneID != res.CloneID || done.Error != "" || done.Cancelled || done.Project != "widgets" || done.Dir != dest {
		t.Fatalf("done: %+v", done)
	}
	if len(progress) < 2 || progress[0].Phase != api.ClonePhaseStarting || progress[0].CloneID != res.CloneID {
		t.Fatalf("progress: %+v", progress)
	}
	var phases []string
	for _, p := range progress {
		if p.Percent > 100 {
			t.Fatalf("percent: %+v", p)
		}
		if !slices.Contains(phases, p.Phase) {
			phases = append(phases, p.Phase)
		}
	}
	if !slices.Contains(phases, api.ClonePhaseReceiving) {
		t.Fatalf("phases %v: no receiving", phases)
	}
	last := progress[len(progress)-1]
	if last.Phase != api.ClonePhaseCheckout && last.Phase != api.ClonePhaseResolving && last.Phase != api.ClonePhaseReceiving {
		t.Fatalf("last progress: %+v", last)
	}

	// The project is added as project.add does it, with the clone as its one repo.
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "widgets"}, &pc)
	if pc.Name != "The Widgets" || pc.Harness != "claude" || len(pc.Repos) != 1 || pc.Repos[0].Path != dest || pc.Repos[0].Name != "widgets" {
		t.Fatalf("project: %+v", pc)
	}
	if got := gitIn(t, dest, "log", "--format=%s"); !strings.Contains(got, "a text file") {
		t.Fatalf("clone has: %s", got)
	}
	var ins api.ProjectInspectResult
	e.must(api.MProjectInspect, api.ProjectInspectParams{Path: "~/src/widgets"}, &ins)
	if ins.Project != "widgets" || !ins.IsGit || ins.CurrentBranch != "main" || !ins.HasCommits {
		t.Fatalf("inspect: %+v", ins)
	}

	// No repo code ran: neither the global hooks (also copied from a
	// template) nor the smudge filter, and nothing of it was written into
	// the clone's own config.
	for _, m := range []string{hookMarker, filterMarker} {
		if _, err := os.Stat(m); err == nil {
			t.Fatalf("project.clone ran %s", filepath.Base(m))
		}
	}
	if cfg, _ := os.ReadFile(filepath.Join(dest, ".git", "config")); strings.Contains(string(cfg), "hooksPath") || strings.Contains(string(cfg), "ext") {
		t.Fatalf("the clone's config holds the clone's safety switches:\n%s", cfg)
	}

	// The same target again is refused, as is an id that is taken; the
	// first leaves the clone alone.
	for _, q := range []api.ProjectCloneParams{
		{URL: "file://" + bare},
		{URL: "file://" + bare, Dir: "~/elsewhere", ID: "widgets"},
	} {
		if err := e.call(api.MProjectClone, q, nil); err == nil {
			t.Errorf("clone %+v was accepted", q)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatal("a refused clone touched the existing one")
	}
	// An empty folder is fine; so is a local path as the source, an
	// explicit id and a target outside clone_dir. A name that is taken as
	// a project id gets a number.
	target := filepath.Join(root, "empty-target")
	mkdirs(t, target)
	// The agent settings of the call land in the project, as project.add's do.
	off := false
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: bare, Dir: target, ID: "mine",
		ProjectAgent: api.ProjectAgent{Harness: "fake", Model: "m1", Mode: "default", Effort: "low", Stop: "plan", Approvals: "ask", Branching: "direct", CommitTrailer: &off}}, &res)
	if _, done = cloneEnd(t, c); done.Error != "" || done.Project != "mine" || res.ID != "mine" {
		t.Fatalf("second clone: %+v %+v", res, done)
	}
	pc = api.ProjectConfig{}
	e.must(api.MProjectConfig, api.ProjectRef{Project: "mine"}, &pc)
	if pc.Harness != "fake" || pc.Model != "m1" || pc.Mode != "default" || pc.Effort != "low" || pc.DefaultStop != "plan" || pc.Approvals != "ask" || pc.Branching != "direct" || pc.CommitTrailer {
		t.Fatalf("settings of the clone: %+v", pc)
	}
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: bare, Dir: filepath.Join(root, "widgets")}, &res)
	if _, done = cloneEnd(t, c); done.Error != "" || res.ID != "widgets-2" || done.Project != "widgets-2" {
		t.Fatalf("third clone: %+v %+v", res, done)
	}
}

func TestProjectCloneRefusals(t *testing.T) {
	e := hostEnv(t, "")
	bare := bareOf(t, "thing")
	full := filepath.Join(e.layout.Home, "full")
	mkdirs(t, full)
	if err := os.WriteFile(filepath.Join(full, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	aFile := filepath.Join(e.layout.Home, "afile")
	if err := os.WriteFile(aFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]api.ProjectCloneParams{
		"no url":           {},
		"plain http":       {URL: "http://example.invalid/a/b.git"},
		"ftp":              {URL: "ftp://example.invalid/a/b.git"},
		"ext transport":    {URL: "ext::sh -c touch% /tmp/pwned"},
		"ext no space":     {URL: "ext::sh"},
		"fd transport":     {URL: "fd::17"},
		"option":           {URL: "--upload-pack=touch /tmp/pwned"},
		"option as host":   {URL: "ssh://-oProxyCommand=x/repo.git"},
		"option as scp":    {URL: "git@-oProxyCommand=x:repo.git"},
		"relative path":    {URL: "../thing.git"},
		"bare word":        {URL: "thing"},
		"whitespace":       {URL: "https://example.invalid/a b.git"},
		"no name":          {URL: "https://example.invalid/"},
		"remote file host": {URL: "file://example.invalid/tmp/x.git"},
		"target not empty": {URL: bare, Dir: full},
		"target is a file": {URL: bare, Dir: aFile},
		"relative target":  {URL: bare, Dir: "src/x"},
		"bad id":           {URL: bare, ID: "Not.Valid"},
	} {
		err := e.call(api.MProjectClone, q, nil)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
	}
	// Settings project.add refuses are refused before git starts, for the
	// reason project.add gives.
	for name, c := range map[string]struct {
		agent api.ProjectAgent
		want  string
	}{
		"bad branching":   {api.ProjectAgent{Branching: "sideways"}, "branching must be"},
		"unknown harness": {api.ProjectAgent{Harness: "nope"}, `unknown harness "nope"`},
		"auto under ask":  {api.ProjectAgent{Stop: "auto", Approvals: "ask"}, "answers permission requests itself"},
		"mode not asking": {api.ProjectAgent{Mode: "bypassPermissions", Approvals: "ask"}, "does not ask"},
	} {
		err := e.call(api.MProjectClone, api.ProjectCloneParams{URL: bare, ProjectAgent: c.agent}, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", name, err, c.want)
		}
	}
	if err := e.call(api.MProjectCloneCancel, api.ProjectCloneRef{CloneID: "nothing"}, nil); err == nil {
		t.Error("cancel of an unknown clone was accepted")
	}
	// Nothing was cloned, and config.toml has no project.
	if _, err := os.Stat(filepath.Join(e.layout.Home, "src")); err == nil {
		t.Error("a refused clone made the clone folder")
	}
	var ps []store.Project
	e.must(api.MProjectList, nil, &ps)
	if len(ps) != 0 {
		t.Fatalf("projects: %+v", ps)
	}
}

// hangingSSH is a GIT_SSH_COMMAND that never answers, so a clone over ssh
// stays running until it is cancelled or times out.
func hangingSSH(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hang.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec sleep 120\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProjectCloneCancel(t *testing.T) {
	e := newEnv(t)
	e.writeConfig(`
[daemon]
clone_dir = "~/code"
`)
	e.extraEnv = []string{"GIT_SSH_COMMAND=" + hangingSSH(t)}
	e.startDaemon()
	c := e.watch()

	var res api.ProjectCloneResult
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: "git@example.invalid:org/stuck.git"}, &res)
	dest := filepath.Join(e.layout.Home, "code", "stuck") // [daemon] clone_dir
	if res.Dir != dest {
		t.Fatalf("dir %s, want %s", res.Dir, dest)
	}
	// git makes the folder before it connects: there is a partial clone to remove.
	e.eventually(10*time.Second, "git begins the clone", func() bool {
		_, err := os.Stat(filepath.Join(dest, ".git"))
		return err == nil
	})
	// While it runs, the same folder is taken.
	if err := e.call(api.MProjectClone, api.ProjectCloneParams{URL: "git@example.invalid:org/stuck.git"}, nil); err == nil {
		t.Fatal("a second clone into the same folder was accepted")
	}
	e.must(api.MProjectCloneCancel, api.ProjectCloneRef{CloneID: res.CloneID}, nil)
	_, done := cloneEnd(t, c)
	if !done.Cancelled || done.Error != "" || done.Project != "" || done.CloneID != res.CloneID {
		t.Fatalf("done: %+v", done)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("the partial clone is still there")
	}
	var ps []store.Project
	e.must(api.MProjectList, nil, &ps)
	if len(ps) != 0 {
		t.Fatalf("a cancelled clone added %+v", ps)
	}
	// The folder is free again, and what was created above it stays.
	if err := e.call(api.MProjectCloneCancel, api.ProjectCloneRef{CloneID: res.CloneID}, nil); err == nil {
		t.Fatal("cancelling an ended clone was accepted")
	}
}

// A clone into an empty folder that fails leaves the folder, now empty
// again: the folder was the person's, only what the clone wrote goes.
func TestProjectCloneTimeoutKeepsGivenFolder(t *testing.T) {
	e := newEnv(t)
	e.writeConfig("")
	e.extraEnv = []string{"GIT_SSH_COMMAND=" + hangingSSH(t), "SULKY_TEST_CLONE_TIMEOUT=1s"}
	e.startDaemon()
	c := e.watch()
	target := filepath.Join(e.layout.Home, "given")
	mkdirs(t, target)
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: "ssh://git@example.invalid/org/slow.git", Dir: target}, nil)
	_, done := cloneEnd(t, c)
	if done.Cancelled || !strings.Contains(done.Error, "took longer than 1s") || done.Project != "" {
		t.Fatalf("done: %+v", done)
	}
	entries, err := os.ReadDir(target)
	if err != nil || len(entries) != 0 {
		t.Fatalf("the given folder: %v, %v", entries, err)
	}
}

// A clone git refuses tells why, in git's words, and leaves nothing.
func TestProjectCloneFailure(t *testing.T) {
	e := hostEnv(t, "")
	c := e.watch()
	missing := filepath.Join(e.layout.Home, "no-such.git")
	var res api.ProjectCloneResult
	e.must(api.MProjectClone, api.ProjectCloneParams{URL: missing}, &res)
	_, done := cloneEnd(t, c)
	if done.Cancelled || done.Project != "" || !strings.Contains(done.Error, "git clone failed") || !strings.Contains(done.Error, "fatal") {
		t.Fatalf("done: %+v", done)
	}
	if _, err := os.Stat(res.Dir); err == nil {
		t.Fatal("a failed clone left its folder")
	}
}
