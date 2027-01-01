package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/flight"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/paths"
)

// ---- installation & version ----

// Executable resolves the harness command in PATH.
func Executable(h config.Harness) (string, error) {
	if len(h.Command) == 0 {
		return "", errors.New("empty command")
	}
	p, err := exec.LookPath(h.Command[0])
	if err != nil {
		return "", fmt.Errorf("%q not found in PATH (%s) – install it or fix [harness] command", h.Command[0], os.Getenv("PATH"))
	}
	return p, nil
}

var (
	verMu      sync.Mutex
	verCache   = map[string]string{}
	verFlights flight.Group[string]
	verRe      = regexp.MustCompile(`v?(\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.]+)?)`)
	// versionTimeout bounds `<binary> --version`; a var for tests.
	versionTimeout = 5 * time.Second
)

// Version reports what will run: the pinned package for npx-style commands,
// otherwise "<binary> <version>" from `<binary> --version` (cached per
// binary and modification time). The command runs like the daemon's other
// probes of a harness: the harness's environment (BuildEnv, no API key the
// harness is not configured to get), the temp dir as its folder, its own
// process group killed on timeout, and a WaitDelay, so a launcher that
// leaves a child holding the output pipe cannot keep it (and a session
// start waiting on it) past the timeout. An answer is cached only when the
// command ended on its own; a timeout or a failed start is asked again
// next time. Concurrent misses for one binary share one run.
func Version(h config.Harness) string {
	if pkg, ver := PinnedPackage(h.Command); pkg != "" {
		return pkg + "@" + ver
	}
	path, err := Executable(h)
	if err != nil {
		return ""
	}
	key := path
	if st, err := os.Stat(path); err == nil {
		key += "@" + st.ModTime().String()
	}
	verMu.Lock()
	v, ok := verCache[key]
	verMu.Unlock()
	if ok {
		return v
	}
	return verFlights.Do(key, func() string {
		verMu.Lock()
		v, ok := verCache[key]
		verMu.Unlock()
		if ok {
			return v // stored by a run that just ended
		}
		out, sure := runVersion(h, path)
		if m := verRe.FindStringSubmatch(out); m != nil {
			v = filepath.Base(h.Command[0]) + " " + m[1]
		}
		if sure {
			verMu.Lock()
			verCache[key] = v
			verMu.Unlock()
		}
		return v
	})
}

// runVersion runs `path --version` and returns its output; sure is false
// when it did not end on its own (timeout, failed start).
func runVersion(h config.Harness, path string) (out string, sure bool) {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env, _ = BuildEnv(h, os.Environ(), nil)
	cmd.Dir = os.TempDir() // not a repo: a launcher would read its config
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var sb strings.Builder
	w := &limitWriter{w: &sb, n: 4096} // one writer for both: CombinedOutput's single pipe
	cmd.Stdout, cmd.Stderr = w, w
	err := cmd.Run()
	if ctx.Err() != nil {
		return sb.String(), false
	}
	// An exit status is an answer, and so is ErrWaitDelay: the command
	// ended and only a child it left kept the pipe open.
	var ee *exec.ExitError
	return sb.String(), err == nil || errors.Is(err, exec.ErrWaitDelay) || errors.As(err, &ee)
}

// cliVersionTTL: how long CLIVersion's answer is used again. Finding it
// globs npm's npx cache and reads package files, and harness.list asks at
// every client connect; npx installs a pinned version at its first
// session, which should show within moments.
const cliVersionTTL = 30 * time.Second

type cliAnswer struct {
	version string
	at      time.Time
}

var (
	cliMu    sync.Mutex
	cliCache = map[string]cliAnswer{}
	cliNow   = time.Now // tests
)

// CLIVersion is the version of the agent an npx adapter bundles (Claude
// Code in the Claude adapter), read from its installation in npm's npx
// cache as h.CLIVersion says: "<file under node_modules>:<JSON key>". ""
// when the harness says nothing or the pinned version was not installed
// yet (npx installs it at the first session). Cached for cliVersionTTL
// per npx cache, package@version and h.CLIVersion.
func CLIVersion(h config.Harness) string {
	pkg, ver := PinnedPackage(h.Command)
	file, key, ok := strings.Cut(h.CLIVersion, ":")
	if pkg == "" || !ok || file == "" || key == "" || strings.Contains(file, "..") {
		return ""
	}
	cache := os.Getenv("npm_config_cache")
	if cache == "" {
		cache = paths.ExpandHome("~/.npm")
	}
	ck := cache + "\x00" + pkg + "@" + ver + "\x00" + h.CLIVersion
	cliMu.Lock()
	a, ok := cliCache[ck]
	cliMu.Unlock()
	if ok && cliNow().Sub(a.at) < cliVersionTTL {
		return a.version
	}
	v := npxCLIVersion(cache, pkg, ver, file, key)
	cliMu.Lock()
	cliCache[ck] = cliAnswer{version: v, at: cliNow()}
	cliMu.Unlock()
	return v
}

// npxCLIVersion looks for the installation of pkg@ver in the npx cache
// and reads key of file there.
func npxCLIVersion(cache, pkg, ver, file, key string) string {
	dirs, _ := filepath.Glob(filepath.Join(cache, "_npx", "*", "node_modules"))
	for _, dir := range dirs {
		if jsonField(filepath.Join(dir, pkg, "package.json"), "version") != ver {
			continue
		}
		if v := jsonField(filepath.Join(dir, file), key); v != "" {
			return v
		}
	}
	return ""
}

// jsonField reads one string field of a JSON object file ("" if absent).
func jsonField(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

// ---- API keys (docs/model.md: only from the OS key store) ----

// KeychainService is the keychain service name for sulky's API keys.
const KeychainService = keystore.Service

// Keychain is where API keys are kept: the OS key store of
// internal/keystore (the macOS keychain, systemd-creds or a file store);
// tests use a stand-in.
type Keychain = keystore.Store

// APIKey returns the stored key for a harness.
func APIKey(kc Keychain, harnessName string) (string, error) {
	k, err := kc.Get(KeychainService, harnessName)
	if errors.Is(err, keystore.ErrNotFound) {
		return "", fmt.Errorf("no API key for harness %s in the key store – run `sulky harness key set %s`", harnessName, harnessName)
	}
	return k, err
}

// ---- the harness's own login ----

// KeychainHas reports whether the keychain has an item for service. It
// reads only the item's attributes (no secret, no prompt). With
// SULKY_TEST_KEYFILE (tests), the file's keys are the services.
var KeychainHas = func(service string) bool {
	found, _ := KeychainLookup(service)
	return found
}

// securityNotFound is the exit status of `security find-generic-password`
// for an item that is not there.
const securityNotFound = 44

// KeychainLookup is KeychainHas with whether its answer is sure: false
// when `security` timed out or failed otherwise, so a cache does not keep
// the "no".
func KeychainLookup(service string) (found, sure bool) {
	if has, ok := keystore.HookHas(service); ok {
		return has, true
	}
	if runtime.GOOS != "darwin" {
		return false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "security", "find-generic-password", "-s", service)
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err == nil {
		return true, true
	}
	var ee *exec.ExitError
	return false, ctx.Err() == nil && errors.As(err, &ee) && ee.ExitCode() == securityNotFound
}

// Login reports where the harness's own login was found (h.Login), "" if
// nowhere; checked is false when h.Login names no place that can be looked
// at here (a keychain item outside macOS counts as none, so a harness that
// keeps its login only there is not reported as logged out on Linux).
func Login(h config.Harness) (found string, checked bool) {
	return LoginWith(h, KeychainHas)
}

// LoginWith is Login with has looking for keychain items, e.g. KeychainHas
// behind a cache.
func LoginWith(h config.Harness, has func(service string) bool) (found string, checked bool) {
	for _, l := range h.Login {
		kind, where, _ := strings.Cut(l, ":")
		switch kind {
		case "keychain":
			if !keychainReadable() {
				continue
			}
			checked = true
			if has(where) {
				return "keychain item " + where, true
			}
		case "file":
			checked = true
			if fileExists(paths.ExpandHome(where)) {
				return where, true
			}
		}
	}
	return "", checked
}

// keychainReadable: KeychainHas can look only on macOS, or when the test
// key file hook is active.
var keychainReadable = func() bool {
	_, ok := keystore.HookFromEnv()
	return runtime.GOOS == "darwin" || ok
}

// ---- warnings ----

// ModelWarnings flags a harness/model/auth combination that bills differently
// than the person expects: today Anthropic models in a harness that only
// bills them by API key (§9).
func ModelWarnings(name string, h config.Harness, model string) []string {
	var out []string
	if h.WarnAnthropicModels && strings.HasPrefix(model, "anthropic/") && h.Auth != "api_key" {
		out = append(out, "Claude models in OpenCode need an API key with usage-based billing (subscription OAuth is only for Claude Code) – set auth = \"api_key\" for this harness")
	}
	return out
}

// Finding is a result of the instruction check.
type Finding struct {
	Repo    string `json:"repo"`
	Level   string `json:"level"` // ok | info | warn
	Message string `json:"message"`
	// Msg is Message as a text clients say in their own language; absent
	// for findings that have none yet.
	Msg *msg.Message `json:"msg,omitempty"`
}

// CheckInstructions verifies that project instructions are harness-neutral
// (§8.3): AGENTS.md is the single source; Claude Code and OpenCode both read
// it. CLAUDE.md may only import it (`@AGENTS.md`), otherwise its content is
// invisible to other harnesses.
func CheckInstructions(repos map[string]string) []Finding {
	var out []Finding
	for name, dir := range repos {
		agents := fileExists(filepath.Join(dir, "AGENTS.md"))
		claude, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
		hasClaude := claude != nil
		own := hasClaude && hasOwnContent(string(claude))
		switch {
		case agents && !own:
			out = append(out, Finding{Repo: name, Level: "ok", Message: "AGENTS.md is the single source for all harnesses"})
		case agents && own:
			out = append(out, Finding{Repo: name, Level: "warn", Message: "CLAUDE.md has its own instructions – OpenCode, Codex and Antigravity won't see them; move them to AGENTS.md and keep only `@AGENTS.md` in CLAUDE.md"})
		case !agents && hasClaude:
			out = append(out, Finding{Repo: name, Level: "warn", Message: "instructions only in CLAUDE.md – rename it to AGENTS.md (read by Claude Code, OpenCode, Codex and Antigravity)"})
		default:
			out = append(out, Finding{Repo: name, Level: "info", Message: "no AGENTS.md – agents start without project instructions"})
		}
	}
	return out
}

func hasOwnContent(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "@") || strings.HasPrefix(l, "<!--") {
			continue
		}
		return true
	}
	return false
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ShortVersion extracts a display version for a session: the version the
// agent reported (adapter) or else the configured/installed harness version.
func ShortVersion(adapterVersion, harnessVersion string) string {
	for _, v := range []string{adapterVersion, harnessVersion} {
		if v == "" {
			continue
		}
		if i := strings.LastIndex(v, "@"); i > 0 {
			return v[i+1:]
		}
		if f := strings.Fields(v); len(f) > 1 {
			return f[len(f)-1]
		}
		return v
	}
	return ""
}
