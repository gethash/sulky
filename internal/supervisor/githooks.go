package supervisor

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/harness"
)

// GitHooksVersion is the version of the hook scripts WriteGitHooks writes.
// Running harnesses keep the directory in their environment across daemon
// updates, so a new version must keep handling what an older supervisor
// set: SULKY_SESSION_ID, SULKY_TURN_FILE (absent from an older shim's
// sessions: no Sulky-Turn), SULKY_ASSISTED_FILE (absent from sessions an
// older supervisor started: no Assisted-by) and the GIT_CONFIG_* entry
// naming the directory.
const GitHooksVersion = 2

// gitHookNames are the hooks git runs from core.hooksPath (githooks(5),
// git 2.54). With core.hooksPath set git looks nowhere else, so each one
// needs a stub that runs the repository's own.
var gitHookNames = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push",
	"pre-receive", "update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite",
	"sendemail-validate", "fsmonitor-watchman",
	"p4-changelist", "p4-prepare-changelist", "p4-post-changelist", "p4-pre-submit",
	"post-index-change",
}

// gitHookScript is every hook in dir: the hook named by its file name. It
// runs the hook the repository would have run without sulky (args, input
// and exit status passed through); prepare-commit-msg first adds the
// session's trailers: Assisted-by, Sulky-Session and Sulky-Turn. Nothing sulky does in it fails a git command.
func gitHookScript(dir string) string {
	return `#!/bin/sh
# sulky git hooks, version ` + strconv.Itoa(GitHooksVersion) + `. Written by the sulky daemon; changes are overwritten.
#
# A sulky session's harness runs git with core.hooksPath set to this
# directory (GIT_CONFIG_* in its environment). Each hook here runs the hook
# the repository would have run without sulky, with the same arguments,
# input and exit status. prepare-commit-msg first adds the session's
# Assisted-by, Sulky-Session and Sulky-Turn trailers.
self=` + shellQuote(dir) + `
hook=${0##*/}

# The hooks the repository uses: core.hooksPath as configured without
# sulky's entry (the GIT_CONFIG_* entries before it count), else the hooks
# directory of the repository. A relative core.hooksPath is relative to the
# directory hooks run in, which is where this one runs.
count=${GIT_CONFIG_COUNT:-0}
case $count in '' | *[!0-9]*) count=0 ;; esac
keep=$count
n=0
while [ "$n" -lt "$count" ]; do
	eval "value=\${GIT_CONFIG_VALUE_$n-}"
	if [ "$value" = "$self" ]; then
		keep=$n
		break
	fi
	n=$((n + 1))
done
dir=$(GIT_CONFIG_COUNT=$keep git config --type=path core.hooksPath 2>/dev/null)
if [ -z "$dir" ]; then
	common=$(git rev-parse --git-common-dir 2>/dev/null) && dir=$common/hooks
fi
if [ -n "$dir" ] && [ "$(cd "$dir" 2>/dev/null && pwd -P)" = "$(cd "$self" 2>/dev/null && pwd -P)" ]; then
	dir=
fi
orig=
if [ -n "$dir" ] && [ -f "$dir/$hook" ] && [ -x "$dir/$hook" ]; then
	orig=$dir/$hook
fi

# The session's trailers, on a message that has words (git aborts an empty
# one, and a template left as it is) and does not name a session yet (an
# amend keeps the one it has). A rebase replays commits that are not this
# session's work: they keep what they carry.
if [ "$hook" = prepare-commit-msg ] && [ -n "${SULKY_SESSION_ID-}" ] && [ -f "$1" ] && [ "${2-}" != template ] &&
	[ ! -d "$(git rev-parse --git-path rebase-merge 2>/dev/null)" ] && [ ! -d "$(git rev-parse --git-path rebase-apply 2>/dev/null)" ] &&
	git stripspace --strip-comments <"$1" 2>/dev/null | grep -q . &&
	! git interpret-trailers --parse <"$1" 2>/dev/null | grep -qi '^Sulky-Session:'; then
	turn=
	if [ -n "${SULKY_TURN_FILE-}" ]; then
		turn=$(cat "$SULKY_TURN_FILE" 2>/dev/null)
	fi
	case $turn in *[!0-9]*) turn= ;; esac
	# The agent and its model, as sulky's own commits name them; added
	# unless the message has that very line (another agent's stays).
	assisted=
	if [ -n "${SULKY_ASSISTED_FILE-}" ]; then
		assisted=$(head -n 1 "$SULKY_ASSISTED_FILE" 2>/dev/null | tr -d '\r')
	fi
	sulky_trailers() {
		msg=$1
		set --
		if [ -n "$assisted" ]; then
			set -- --if-exists addIfDifferent --trailer "Assisted-by: $assisted"
		fi
		set -- "$@" --if-exists doNothing --trailer "Sulky-Session: $SULKY_SESSION_ID"
		if [ -n "$turn" ]; then
			set -- "$@" --trailer "Sulky-Turn: $turn"
		fi
		git interpret-trailers --in-place "$@" "$msg" >/dev/null 2>&1
	}
	sulky_trailers "$1"
fi

if [ -n "$orig" ]; then
	exec "$orig" "$@"
fi
if [ "$hook" = push-to-checkout ]; then
	# What git does without the hook: refuse unless the working tree and
	# the index match HEAD, then move them to the pushed commit.
	git update-index -q --ignore-submodules --refresh &&
		git diff-files --quiet --ignore-submodules -- &&
		git diff-index --cached --quiet --ignore-submodules HEAD -- &&
		exec git read-tree -u -m HEAD "$1"
	echo "sulky hook: the checked-out working tree or index has changes; push refused" >&2
	exit 1
fi
exit 0
`
}

// shellQuote quotes s for sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// WriteGitHooks writes sulky's hooks into dir. It rewrites a hook only
// when its content or mode differs, each atomically, so a git that runs a
// hook meanwhile reads the old or the new one, never half of one.
func WriteGitHooks(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	script := []byte(gitHookScript(dir))
	for _, name := range gitHookNames {
		path := filepath.Join(dir, name)
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm() == 0o700 {
			if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, script) {
				continue
			}
		}
		tmp, err := os.CreateTemp(dir, "."+name+".*")
		if err != nil {
			return err
		}
		_, werr := tmp.Write(script)
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Chmod(tmp.Name(), 0o700)
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), path)
		}
		if werr != nil {
			_ = os.Remove(tmp.Name())
			return werr
		}
	}
	return nil
}

// withGitHooks returns env with sulky's hooks as git's core.hooksPath,
// configured through GIT_CONFIG_* after the entries env has already, and
// SULKY_TURN_FILE and SULKY_ASSISTED_FILE for the hooks. With a
// GIT_CONFIG_COUNT that is no count env stays as it is: git would refuse
// every command anyway.
func withGitHooks(env []string, hooksDir, turnFile, assistedFile string) ([]string, error) {
	n := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GIT_CONFIG_COUNT="); ok {
			c, err := strconv.Atoi(v)
			if err != nil || c < 0 {
				return env, fmt.Errorf("GIT_CONFIG_COUNT=%q is no count: sulky's git hooks left out", v)
			}
			n = c
		}
	}
	key, value := fmt.Sprintf("GIT_CONFIG_KEY_%d", n), fmt.Sprintf("GIT_CONFIG_VALUE_%d", n)
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == "GIT_CONFIG_COUNT" || k == key || k == value || k == "SULKY_TURN_FILE" || k == "SULKY_ASSISTED_FILE"
	})
	out = append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(n+1), key+"=core.hooksPath", value+"="+hooksDir,
		"SULKY_TURN_FILE="+turnFile, "SULKY_ASSISTED_FILE="+assistedFile)
	slices.Sort(out)
	return out, nil
}

// writeAssisted keeps path at the Assisted-by value of a session (agent
// and model), for the hooks, written atomically so a hook reads the old
// value or the new one. An empty value takes the file away: the hooks then
// add no Assisted-by rather than a wrong one.
func writeAssisted(path, value string) error {
	value = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r", " "), "\n", " "))
	if value == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if old, err := os.ReadFile(path); err == nil && string(old) == value+"\n" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".assisted.*")
	if err != nil {
		return err
	}
	_, werr := tmp.WriteString(value + "\n")
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
	}
	return werr
}

// keepAssisted writes the session's Assisted-by value for the hooks as the
// store has it now: the same "<agent> <model>" sulky's own commits name
// (harness.AssistedBy), so a model switch mid-session shows in the next
// commit. Only where the hooks run at all.
func (s *Supervisor) keepAssisted(id string) {
	if s.GitHooks == "" {
		return
	}
	sess, err := s.Store.Session(id)
	if err != nil {
		return
	}
	if err := writeAssisted(s.Layout.AssistedFile(id), harness.AssistedBy(sess.Harness, s.Config().Harness[sess.Harness], sess.ModelName)); err != nil {
		s.Log.Error("assisted-by file", "session", id, "err", err)
	}
}
