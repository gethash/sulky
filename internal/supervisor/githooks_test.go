package supervisor

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The hooks directory goes after the GIT_CONFIG_* entries the harness's
// environment has already, never over one of them.
func TestWithGitHooks(t *testing.T) {
	env := []string{"HOME=/h", "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=A",
		"GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_VALUE_1=a@x", "GIT_CONFIG_KEY_2=stale", "SULKY_TURN_FILE=/old", "SULKY_ASSISTED_FILE=/old"}
	got, err := withGitHooks(env, "/s/hooks", "/s/run/s/x.turn", "/s/run/s/x.assisted")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_KEY_2=core.hooksPath",
		"GIT_CONFIG_VALUE_0=A", "GIT_CONFIG_VALUE_1=a@x", "GIT_CONFIG_VALUE_2=/s/hooks", "HOME=/h",
		"SULKY_ASSISTED_FILE=/s/run/s/x.assisted", "SULKY_TURN_FILE=/s/run/s/x.turn"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	got, err = withGitHooks([]string{"HOME=/h"}, "/s/hooks", "/t", "/a")
	if err != nil || !slices.Equal(got, []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/s/hooks", "HOME=/h",
		"SULKY_ASSISTED_FILE=/a", "SULKY_TURN_FILE=/t"}) {
		t.Fatalf("without entries: %q %v", got, err)
	}
	bad := []string{"GIT_CONFIG_COUNT=two", "HOME=/h"}
	if got, err := withGitHooks(bad, "/s/hooks", "/t", "/a"); err == nil || !slices.Equal(got, bad) {
		t.Fatalf("a count that is none: %q %v", got, err)
	}
}

// WriteGitHooks writes every hook once and rewrites only what differs.
func TestWriteGitHooks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hooks")
	if err := WriteGitHooks(dir); err != nil {
		t.Fatal(err)
	}
	stat := func(name string) os.FileInfo {
		t.Helper()
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	before := map[string]os.FileInfo{}
	for _, name := range gitHookNames {
		fi := stat(name)
		if fi.Mode().Perm() != 0o700 {
			t.Fatalf("%s: mode %v", name, fi.Mode())
		}
		before[name] = fi
	}
	if entries, _ := os.ReadDir(dir); len(entries) != len(gitHookNames) {
		t.Fatalf("%d files, want %d (no temporary file left)", len(entries), len(gitHookNames))
	}
	// One changed by hand, one no longer executable.
	if err := os.WriteFile(filepath.Join(dir, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "post-commit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteGitHooks(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range gitHookNames {
		fi := stat(name)
		same := os.SameFile(before[name], fi)
		if rewrite := name == "pre-commit" || name == "post-commit"; same == rewrite {
			t.Errorf("%s: rewritten %v, want %v", name, !same, rewrite)
		}
		if fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: mode %v", name, fi.Mode())
		}
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != gitHookScript(dir) {
			t.Errorf("%s: not the script", name)
		}
	}
}

// hookRepo is a git repo whose git runs sulky's hooks the way a harness's
// does: after a GIT_CONFIG_* entry of its own (the identity).
type hookRepo struct {
	t        *testing.T
	dir      string
	env      []string
	turn     string
	assisted string
}

func newHookRepo(t *testing.T) *hookRepo {
	t.Helper()
	tmp := t.TempDir()
	hooks := filepath.Join(tmp, "sulky", "hooks")
	if err := WriteGitHooks(hooks); err != nil {
		t.Fatal(err)
	}
	r := &hookRepo{t: t, dir: filepath.Join(tmp, "repo"), turn: filepath.Join(tmp, "x.turn"), assisted: filepath.Join(tmp, "x.assisted")}
	r.env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + tmp, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2026-12-12T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-12T10:00:00Z",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=agent", "GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_VALUE_1=agent@sulky.invalid",
		"SULKY_SESSION_ID=s1"}
	var err error
	if r.env, err = withGitHooks(r.env, hooks, r.turn, r.assisted); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "-b", "main")
	r.setTurn("3")
	return r
}

func (r *hookRepo) setTurn(n string) {
	r.t.Helper()
	if err := os.WriteFile(r.turn, []byte(n+"\n"), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *hookRepo) run(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = r.dir, append(slices.Clone(r.env), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *hookRepo) git(args ...string) string {
	r.t.Helper()
	out, err := r.run(nil, args...)
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func (r *hookRepo) hook(dir, name, body string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Join(r.dir, dir), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r *hookRepo) setAssisted(v string) {
	r.t.Helper()
	if err := writeAssisted(r.assisted, v); err != nil {
		r.t.Fatal(err)
	}
}

// message is the last commit's message.
func (r *hookRepo) message() string {
	r.t.Helper()
	return strings.TrimSpace(r.git("log", "-1", "--format=%B"))
}

// An agent's own git commit gets the session's trailers; the repository's
// hooks run as without sulky, from .git/hooks or its own core.hooksPath
// (relative), prepare-commit-msg after sulky's part, and their exit status
// stands. Messages git would refuse, amends, rebases are left alone.
func TestGitHookScript(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := newHookRepo(t)
	r.git("commit", "-q", "--allow-empty", "-m", "first")
	if got, want := r.message(), "first\n\nSulky-Session: s1\nSulky-Turn: 3"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
	if got := strings.TrimSpace(r.git("log", "-1", "--format=%an")); got != "agent" {
		t.Fatalf("author %q: the harness's own GIT_CONFIG_* entries are lost", got)
	}

	// An empty message still aborts the commit.
	if out, err := r.run([]string{"GIT_EDITOR=true"}, "commit", "-q", "--allow-empty"); err == nil {
		t.Fatalf("an empty message was committed: %s", out)
	}

	// The repository's hooks in .git/hooks: commit-msg sees the trailers,
	// a failing pre-commit fails the commit.
	r.hook(".git/hooks", "commit-msg", `grep -q '^Sulky-Turn: 3$' "$1" && echo "Checked: yes" >> "$1"`)
	r.hook(".git/hooks", "pre-commit", `[ ! -e STOP ] || { echo "stopped by the repo" >&2; exit 7; }`)
	r.git("commit", "-q", "--allow-empty", "-m", "second")
	if got := r.message(); !strings.Contains(got, "Checked: yes") || !strings.Contains(got, "Sulky-Session: s1") {
		t.Fatalf("commit-msg did not run after the trailers: %q", got)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "STOP"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := r.run(nil, "commit", "-q", "--allow-empty", "-m", "third"); err == nil || !strings.Contains(out, "stopped by the repo") {
		t.Fatalf("a failing pre-commit did not fail the commit: %v %s", err, out)
	}
	os.Remove(filepath.Join(r.dir, "STOP"))

	// The repository's own core.hooksPath, relative: .git/hooks no longer
	// counts, its prepare-commit-msg runs after sulky's trailers.
	r.git("config", "core.hooksPath", "githooks")
	r.hook("githooks", "prepare-commit-msg", `echo "Repo-Hook: $2" >> "$1"`)
	r.setTurn("4")
	r.git("commit", "-q", "--allow-empty", "-m", "fourth")
	if got, want := r.message(), "fourth\n\nSulky-Session: s1\nSulky-Turn: 4\nRepo-Hook: message"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
	r.hook("githooks", "pre-push", `exit 5`)
	if _, err := r.run(nil, "push", "-q", r.dir, "HEAD:refs/heads/other"); err == nil {
		t.Fatal("a failing pre-push did not fail the push")
	}
	os.Remove(filepath.Join(r.dir, "githooks", "prepare-commit-msg"))
	// Without a hook of the repository's own, the stubs that git feeds
	// (pre-push, reference-transaction) end at once and git goes on.
	os.Remove(filepath.Join(r.dir, "githooks", "pre-push"))
	bare := filepath.Join(t.TempDir(), "remote.git")
	r.git("init", "-q", "--bare", bare)
	r.git("tag", "v1")
	r.git("push", "-q", bare, "HEAD:refs/heads/main", "--tags")
	r.git("fetch", "-q", bare, "+refs/heads/*:refs/remotes/bare/*")
	if got := strings.TrimSpace(r.git("rev-parse", "bare/main")); got != strings.TrimSpace(r.git("rev-parse", "HEAD")) {
		t.Fatalf("push and fetch: bare/main is %q", got)
	}

	// No turn file (a shim from before it): the session alone.
	os.Remove(r.turn)
	r.git("commit", "-q", "--allow-empty", "-m", "fifth")
	if got := r.message(); !strings.Contains(got, "Sulky-Session: s1") || strings.Contains(got, "Sulky-Turn") {
		t.Fatalf("without a turn file: %q", got)
	}
	r.setTurn("5")

	// An amend by another session keeps the commit's session.
	r.git("commit", "-q", "--amend", "--allow-empty", "-m", "fifth\n\nSulky-Session: s1")
	if _, err := r.run([]string{"SULKY_SESSION_ID=s2"}, "commit", "-q", "--amend", "--allow-empty", "--no-edit"); err != nil {
		t.Fatal(err)
	}
	if got := r.message(); strings.Count(got, "Sulky-Session") != 1 || !strings.Contains(got, "Sulky-Session: s1") || strings.Contains(got, "Sulky-Turn") {
		t.Fatalf("amend: %q", got)
	}

	// A rebase replays the person's commit as it was.
	base := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	r.git("checkout", "-q", "-b", "person")
	if _, err := r.run([]string{"SULKY_SESSION_ID="}, "commit", "-q", "--allow-empty", "-m", "by the person"); err != nil {
		t.Fatal(err)
	}
	r.git("checkout", "-q", "main")
	r.git("commit", "-q", "--allow-empty", "-m", "sixth")
	r.git("checkout", "-q", "person")
	r.git("rebase", "-q", "main")
	if got := r.message(); got != "by the person" {
		t.Fatalf("rebased: %q", got)
	}
	if strings.TrimSpace(r.git("rev-parse", "HEAD~2")) != base {
		t.Fatal("the rebase did not replay onto main")
	}
}

// The agent's own commit names the agent and its model in Assisted-by, as
// sulky's commits do, before the session's trailers; once, beside another
// agent's line, and never without the file.
func TestGitHookAssistedBy(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := newHookRepo(t)
	r.setAssisted("Claude haiku")
	r.git("commit", "-q", "--allow-empty", "-m", "first")
	if got, want := r.message(), "first\n\nAssisted-by: Claude haiku\nSulky-Session: s1\nSulky-Turn: 3"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}

	// The agent wrote the line itself: it stays once. Another agent's
	// line stays beside it.
	r.git("commit", "-q", "--allow-empty", "-m", "second\n\nAssisted-by: Claude haiku")
	if got := r.message(); strings.Count(got, "Assisted-by: Claude haiku") != 1 {
		t.Fatalf("twice: %q", got)
	}
	r.git("commit", "-q", "--allow-empty", "-m", "third\n\nAssisted-by: Codex gpt-5")
	if got, want := r.message(), "third\n\nAssisted-by: Codex gpt-5\nAssisted-by: Claude haiku\nSulky-Session: s1\nSulky-Turn: 3"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}

	// A model switch shows in the next commit; a value with a line break
	// stays one line.
	r.setAssisted("Claude sonnet\nInjected: x")
	r.git("commit", "-q", "--allow-empty", "-m", "fourth")
	if got := r.message(); !strings.Contains(got, "Assisted-by: Claude sonnet Injected: x\n") || strings.Contains(got, "\nInjected") {
		t.Fatalf("switched model: %q", got)
	}

	// No value (a session an older supervisor started): no Assisted-by.
	r.setAssisted("")
	if _, err := os.Stat(r.assisted); !os.IsNotExist(err) {
		t.Fatalf("an empty value left the file: %v", err)
	}
	r.git("commit", "-q", "--allow-empty", "-m", "fifth")
	if got, want := r.message(), "fifth\n\nSulky-Session: s1\nSulky-Turn: 3"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
}
