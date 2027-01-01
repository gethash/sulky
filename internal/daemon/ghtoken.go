package daemon

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/testhook"
)

// GitHub's token can also come from the GitHub CLI's login (`gh auth
// token --hostname <host>`, which also serves GitHub Enterprise hosts that
// gh is logged in to), after the keychain and GH_TOKEN/GITHUB_TOKEN. gh is
// looked up in the daemon's PATH ([daemon] path), runs with a short
// timeout in its own process group and sees only what it needs to find its
// login, never the daemon's environment.

// ghTokenSource is the TokenSource of a token from the GitHub CLI.
const ghTokenSource = "gh"

const (
	ghTimeout = 5 * time.Second
	// ghTokenTTL: how long an answer of gh (a token or none) is used again.
	// Forge calls come in bursts (every request asks for the token, the
	// status of many workspaces at once), while a person's `gh auth login`,
	// `logout` or `switch` should show within moments.
	ghTokenTTL = 30 * time.Second
)

// ghEnv are the variables gh may need to find its login: its config
// directory, and the keychain or Secret Service it stores the token in.
var ghEnv = []string{"HOME", "PATH", "USER", "LOGNAME", "TMPDIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME",
	"XDG_RUNTIME_DIR", "GH_CONFIG_DIR", "DBUS_SESSION_BUS_ADDRESS"}

type ghAnswer struct {
	token string
	at    time.Time
}

// ghTokens caches gh's answers per host (and gh binary). gh runs outside
// the mutex; concurrent misses for one host share one run (flights), so a
// burst asks gh once and a slow gh for one host holds up no other.
var ghTokens = struct {
	sync.Mutex
	m       map[string]ghAnswer
	flights flight.Group[ghResult]
}{m: map[string]ghAnswer{}}

type ghResult struct {
	token string
	sure  bool
}

// ghCommand is the gh to ask, "" none. SULKY_TEST_GH is for tests only: a
// stand-in for gh ("-": there is none), so a test never asks the person's
// real gh.
func ghCommand() string {
	if fake, ok := testhook.Lookup("SULKY_TEST_GH"); ok {
		if fake == "-" {
			return ""
		}
		return fake
	}
	p, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	return p
}

// ghToken is gh's token for host, "" when gh is missing, not logged in to
// the host or gives no answer in time. sure is false when gh did not
// answer (a timeout, a failed start): then "" is not an answer and is not
// cached.
func ghToken(host string) (token string, sure bool) {
	gh := ghCommand()
	if gh == "" || host == "" {
		return "", true
	}
	key := gh + "\x00" + host
	ghTokens.Lock()
	a, ok := ghTokens.m[key]
	ghTokens.Unlock()
	if ok && time.Since(a.at) < ghTokenTTL {
		return a.token, true
	}
	r := ghTokens.flights.Do(key, func() ghResult {
		ghTokens.Lock()
		a, ok := ghTokens.m[key]
		ghTokens.Unlock()
		if ok && time.Since(a.at) < ghTokenTTL {
			return ghResult{token: a.token, sure: true} // stored by a run that just ended
		}
		tok, sure := runGh(gh, host)
		if sure {
			ghTokens.Lock()
			ghTokens.m[key] = ghAnswer{token: tok, at: time.Now()}
			ghTokens.Unlock()
		}
		return ghResult{token: tok, sure: sure}
	})
	return r.token, r.sure
}

func runGh(gh, host string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "auth", "token", "--hostname", host)
	env := []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1"}
	for _, k := range ghEnv {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out // stderr is dropped: gh says there why it has none
	if err := cmd.Run(); err != nil {
		// gh's own "no" is an exit status; a timeout or a failed start
		// says nothing about the login.
		var ee *exec.ExitError
		return "", ctx.Err() == nil && errors.As(err, &ee)
	}
	tok := strings.TrimSpace(out.String())
	if tok == "" || strings.ContainsAny(tok, " \t\r\n") {
		return "", true // not one token: never send it anywhere
	}
	return tok, true
}
