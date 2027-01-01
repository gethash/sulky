package workspace

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// repoWithOrigin makes a clone whose origin is a local bare repository
// holding one commit, and returns the clone and the bare repo.
func repoWithOrigin(t *testing.T) (clone, bare string) {
	t.Helper()
	root := t.TempDir()
	bare = filepath.Join(root, "origin.git")
	clone = filepath.Join(root, "clone")
	for _, args := range [][]string{
		{"init", "-q", "--bare", "-b", "main", bare},
		{"init", "-q", "-b", "main", clone},
		{"-C", clone, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", clone, "remote", "add", "origin", bare},
		{"-C", clone, "push", "-q", "origin", "main"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return clone, bare
}

func TestRemoteAccessLocalRepo(t *testing.T) {
	clone, bare := repoWithOrigin(t)
	if state, detail := RemoteAccess(context.Background(), clone); state != AccessOK || detail != "" {
		t.Fatalf("a reachable origin: %q %q", state, detail)
	}
	// A repository without a remote.
	lone := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", lone).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if state, _ := RemoteAccess(context.Background(), lone); state != AccessNoOrigin {
		t.Fatalf("no origin: %q", state)
	}
	// An origin that is gone.
	if out, err := exec.Command("git", "-C", clone, "remote", "set-url", "origin", bare+"-gone").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	state, detail := RemoteAccess(context.Background(), clone)
	if state != AccessUnreachable || !strings.Contains(detail, "does not appear to be a git repository") {
		t.Fatalf("a missing origin: %q %q", state, detail)
	}
}

// TestRemoteAccessNeverPrompts: an askpass program the person has set must
// not be asked, and a credential-less https remote fails at once instead
// of waiting for input.
func TestRemoteAccessNeverPrompts(t *testing.T) {
	clone, _ := repoWithOrigin(t)
	marker := filepath.Join(t.TempDir(), "asked")
	askpass := filepath.Join(t.TempDir(), "askpass.sh")
	if err := os.WriteFile(askpass, []byte("#!/bin/sh\ntouch "+marker+"\necho x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", clone, "config", "core.askpass", askpass).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// A server that wants credentials: git would ask for them, through the
	// askpass program above if nothing stopped it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	defer srv.Close()
	if out, err := exec.Command("git", "-C", clone, "remote", "set-url", "origin", srv.URL+"/x.git").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	state, detail := RemoteAccess(context.Background(), clone)
	if state != AccessMissing {
		t.Fatalf("a login that is asked for: %q %q", state, detail)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the askpass program was asked")
	}
}

func TestBatchSSH(t *testing.T) {
	if got := BatchSSH("ssh"); got != "ssh -o BatchMode=yes" {
		t.Errorf("plain: %q", got)
	}
	// What the person set stays.
	if got := BatchSSH("ssh -i /k/id -F /k/config"); got != "ssh -i /k/id -F /k/config -o BatchMode=yes" {
		t.Errorf("with options: %q", got)
	}
	// The person's own ssh command is the base: the environment's, else
	// core.sshCommand, else GIT_SSH, else ssh.
	clone, _ := repoWithOrigin(t)
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if base := sshBase(clone, get); base != "ssh" {
		t.Errorf("default %q", base)
	}
	env["GIT_SSH"] = "/opt/myssh"
	if base := sshBase(clone, get); base != "/opt/myssh" {
		t.Errorf("GIT_SSH %q", base)
	}
	if out, err := exec.Command("git", "-C", clone, "config", "core.sshCommand", "ssh -i /k/id").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if base := sshBase(clone, get); base != "ssh -i /k/id" {
		t.Errorf("core.sshCommand %q", base)
	}
	env["GIT_SSH_COMMAND"] = "ssh -F /k/config"
	if base := sshBase(clone, get); base != "ssh -F /k/config" {
		t.Errorf("GIT_SSH_COMMAND %q", base)
	}
}

func TestClassifyAccess(t *testing.T) {
	fail := errors.New("exit status 128")
	for _, c := range []struct {
		stderr, state string
	}{
		{"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.", AccessMissing},
		{"Load key \"/h/.ssh/id\": incorrect passphrase supplied to decrypt private key\ngit@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.", AccessPassphrase},
		{"sign_and_send_pubkey: signing failed for ED25519 \"/h/.ssh/id\" from agent: agent refused operation\ngit@h: Permission denied (publickey).", AccessPassphrase},
		{"fatal: could not read Username for 'https://github.com': terminal prompts disabled", AccessMissing},
		{"remote: Invalid username or password.\nfatal: Authentication failed for 'https://github.com/o/r.git/'", AccessMissing},
		{"ssh: Could not resolve hostname git.example.org: Name or service not known\nfatal: Could not read from remote repository.", AccessUnreachable},
		{"ssh: connect to host h port 22: Connection timed out\nfatal: Could not read from remote repository.", AccessUnreachable},
		{"Host key verification failed.\nfatal: Could not read from remote repository.", AccessUnreachable},
		{"fatal: '/x' does not appear to be a git repository\nfatal: Could not read from remote repository.", AccessUnreachable},
		{"something git has never said", AccessUnreachable},
	} {
		state, detail := classifyAccess(c.stderr, fail)
		if state != c.state || detail == "" {
			t.Errorf("%q\n  got %q %q, want %q", c.stderr, state, detail, c.state)
		}
	}
	// The detail is the informative line, not git's closing boilerplate.
	_, d := classifyAccess("git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.", fail)
	if !strings.HasPrefix(d, "git@github.com: Permission denied (publickey).") || !strings.Contains(d, "ssh-add") {
		t.Errorf("detail %q", d)
	}
}

// askpassTrap is a server that wants credentials and an askpass program
// that records being run.
func askpassTrap(t *testing.T) (url, askpass, marker string) {
	t.Helper()
	dir := t.TempDir()
	marker = filepath.Join(dir, "asked")
	askpass = filepath.Join(dir, "askpass.sh")
	if err := os.WriteFile(askpass, []byte("#!/bin/sh\ntouch "+marker+"\necho x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/x.git", askpass, marker
}

// TestRemoteCallsNeverPrompt: push and both fetches of sulky run no askpass
// program (core.askpass here; the person's GIT_ASKPASS is cleared the same
// way) and fail with the hint to store the credential in a terminal.
func TestRemoteCallsNeverPrompt(t *testing.T) {
	t.Parallel()
	clone, _ := repoWithOrigin(t)
	url, askpass, marker := askpassTrap(t)
	for _, args := range [][]string{
		{"config", "core.askpass", askpass},
		{"remote", "set-url", "origin", url},
		{"checkout", "-q", "-b", "sulky/x"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", clone}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	r := store.WorkspaceRepo{RepoID: "p/r", Path: clone, Branch: "sulky/x", Base: "main"}
	for name, run := range map[string]func() error{
		"push":  func() error { return Push(r) },
		"fetch": func() error { return Fetch(r) },
		"remote only": func() error {
			_, _, err := RemoteOnly(r)
			return err
		},
	} {
		err := run()
		if err == nil || !strings.Contains(err.Error(), "run the git command once in a terminal") {
			t.Errorf("%s: want the credential hint, got %v", name, err)
		}
		if _, statErr := os.Stat(marker); statErr == nil {
			t.Fatalf("%s: the askpass program was asked", name)
		}
	}
}

// TestCloneNeverPrompts: a clone is given the same environment, so the
// person's GIT_ASKPASS is not run either. Sequential: it sets the
// environment.
func TestCloneNeverPrompts(t *testing.T) {
	url, askpass, marker := askpassTrap(t)
	t.Setenv("GIT_ASKPASS", askpass)
	dir := filepath.Join(t.TempDir(), "c")
	err := Clone(context.Background(), CloneOptions{Remote: url, Dir: dir})
	if err == nil || !strings.Contains(err.Error(), "run the git command once in a terminal") {
		t.Fatalf("want the credential hint, got %v", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the askpass program was asked")
	}
}
