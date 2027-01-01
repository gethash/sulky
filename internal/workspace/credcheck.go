package workspace

import (
	"context"
	"os"
	"strings"
	"time"
)

// Push access states, as RemoteAccess reports them.
const (
	AccessOK          = "ok"          // git could read the remote without a prompt
	AccessMissing     = "missing"     // no credentials for it: no key, no token, a refused login
	AccessPassphrase  = "passphrase"  // the ssh key needs a passphrase that no agent holds
	AccessUnreachable = "unreachable" // no answer: DNS, network, a host key not known yet, no such repository
	AccessNoOrigin    = "no_origin"   // the repository has no remote "origin"
)

// AccessTimeout bounds one RemoteAccess: a person waits for the answer.
const AccessTimeout = 20 * time.Second

// RemoteAccess finds out, without sending anything, whether git can use
// the repository's origin as a push would: `git ls-remote origin` with
// every prompt switched off, so a missing credential fails at once
// instead of waiting for someone to type. It runs through the same git
// runner as the rest of sulky (no fsmonitor, no signature check) and no
// hook; like a push or a fetch it may use the repository's credential
// helper and ssh command. The detail is git's last line, for a person.
// Only the person's explicit check calls it (`sulky doctor --credentials`),
// never a background loop: it talks to the network.
func RemoteAccess(ctx context.Context, dir string) (state, detail string) {
	if _, err := gitOut(dir, "remote", "get-url", "origin"); err != nil {
		return AccessNoOrigin, `no remote "origin"`
	}
	ctx, cancel := context.WithTimeout(ctx, AccessTimeout)
	defer cancel()
	_, errOut, err := gitExecCtx(ctx, dir, "", remoteEnv(dir), "ls-remote", "--quiet", "--exit-code", "origin", "HEAD")
	if err == nil {
		return AccessOK, ""
	}
	if exitCode(err) == 2 { // --exit-code: reachable, but no HEAD to show (an empty repository)
		return AccessOK, ""
	}
	return classifyAccess(errOut, err)
}

// remoteEnv is the environment of every git call of sulky that talks to a
// remote (push, fetch, clone, the access check): nothing may ask the
// person, whatever the machine has set up. GIT_TERMINAL_PROMPT=0 (gitExec)
// alone does not stop an askpass program, Git Credential Manager or ssh,
// so those are off too; a missing credential fails at once, and the
// person stores it by running the git command once in a terminal. LC_ALL=C
// makes git report in English, for the readers of its messages.
func remoteEnv(dir string) []string {
	return []string{"LC_ALL=C", "GIT_SSH_COMMAND=" + BatchSSH(sshBase(dir, os.Getenv)), "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "GCM_INTERACTIVE=never"}
}

// credentialHint is what to add to the failure of a remote git call when
// it failed for want of a credential: sulky never asks for one, so the
// person stores it by running the command once in a terminal. Empty for
// every other failure.
func credentialHint(detail string, err error, dir string) string {
	if state, _ := classifyAccess(detail, err); state != AccessMissing && state != AccessPassphrase {
		return ""
	}
	return " (sulky never asks for credentials: run the git command once in a terminal in " + dir + " to store them)"
}

// sshBase is the ssh command git would use for dir: the person's
// GIT_SSH_COMMAND, else core.sshCommand, else GIT_SSH, else plain ssh.
func sshBase(dir string, getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("GIT_SSH_COMMAND")); v != "" {
		return v
	}
	if out, _, err := gitRun(dir, "", "config", "--get", "core.sshCommand"); err == nil {
		if v := strings.TrimSpace(out); v != "" {
			return v
		}
	}
	if v := strings.TrimSpace(getenv("GIT_SSH")); v != "" {
		return v
	}
	return "ssh"
}

// BatchSSH adds BatchMode to an ssh command: ssh never asks for a
// passphrase, a password or a host key, it fails. Everything else the
// person set (~/.ssh/config, an -i in the command) stays.
func BatchSSH(base string) string {
	return base + " -o BatchMode=yes"
}

// classifyAccess reads git's English messages (LC_ALL=C). The wording is
// git's and ssh's, so an unknown failure is called unreachable with the
// message shown rather than guessed at.
func classifyAccess(stderr string, err error) (state, detail string) {
	detail = accessDetail(stderr)
	if detail == "" {
		detail = err.Error()
	}
	low := strings.ToLower(stderr)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(low, s) {
				return true
			}
		}
		return false
	}
	switch {
	case has("passphrase", "agent refused operation", "sign_and_send_pubkey: signing failed"):
		return AccessPassphrase, detail
	case has("host key verification failed", "could not resolve", "connection refused", "timed out", "no route to host",
		"network is unreachable", "gave no answer", "does not appear to be a git repository", "name or service not known",
		"connection closed by", "could not read from remote repository") && !has("permission denied"):
		return AccessUnreachable, detail
	case has("permission denied", "authentication failed", "terminal prompts disabled", "could not read username",
		"could not read password", "invalid credentials", "access denied", "http 401", "http 403", "error: 401", "error: 403",
		"repository not found", "requested url returned error: 40"):
		return AccessMissing, detail
	}
	return AccessUnreachable, detail
}

// accessDetail is the line of the error that says what went wrong: the
// first one that is not the closing boilerplate ("Could not read from
// remote repository", "Please make sure ..."), without "fatal: ". ssh gives
// "Permission denied (publickey)" for a key with a passphrase that no
// agent holds just as for a missing key; the hint says so.
func accessDetail(s string) string {
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		l = strings.TrimPrefix(strings.TrimSpace(l), "fatal: ")
		low := strings.ToLower(l)
		if l == "" || strings.HasPrefix(low, "could not read from remote") || strings.HasPrefix(low, "please make sure") || strings.HasPrefix(low, "and the repository exists") {
			continue
		}
		if strings.Contains(low, "permission denied (publickey") {
			l += " – no key the host accepts: none loaded, or one with a passphrase that needs an ssh agent (ssh-add)"
		}
		return l
	}
	return ""
}
