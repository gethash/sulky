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
	"time"

	"github.com/zalando/go-keyring"

	"github.com/gethash/sulky/internal/config"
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
	verMu    sync.Mutex
	verCache = map[string]string{}
	verRe    = regexp.MustCompile(`v?(\d+\.\d+(?:\.\d+)?(?:[-+][0-9A-Za-z.]+)?)`)
)

// Version reports what will run: the pinned package for npx-style commands,
// otherwise "<binary> <version>" from `<binary> --version` (cached per
// binary and modification time).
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if m := verRe.FindStringSubmatch(string(out)); m != nil {
		v = filepath.Base(h.Command[0]) + " " + m[1]
	}
	verMu.Lock()
	verCache[key] = v
	verMu.Unlock()
	return v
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

// ---- keychain (§9: API keys only in the macOS keychain) ----

// KeychainService is the keychain service name for sulky's API keys.
const KeychainService = "sulky"

// Keychain abstracts the OS keychain (tests use keyring.MockInit()).
type Keychain interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// ErrNoKeychain is what the system keychain answers outside macOS. Linux's
// first tier uses the harnesses' subscription login only; a key store
// there (Secret Service is rarely running on a headless machine) comes
// when it is needed (docs/PROJECT.md §19).
var ErrNoKeychain = errors.New("no keychain: sulky keeps API keys and forge tokens only in the macOS keychain – on Linux use the harness's subscription login (auth = \"subscription\") and a forge's token from its environment variable or the gh login")

// osKeychain is the macOS keychain; on any other goos it refuses.
type osKeychain struct{ goos string }

func (k osKeychain) Get(s, u string) (string, error) {
	if k.goos != "darwin" {
		return "", ErrNoKeychain
	}
	return keyring.Get(s, u)
}

func (k osKeychain) Set(s, u, p string) error {
	if k.goos != "darwin" {
		return ErrNoKeychain
	}
	return keyring.Set(s, u, p)
}

func (k osKeychain) Delete(s, u string) error {
	if k.goos != "darwin" {
		return ErrNoKeychain
	}
	return keyring.Delete(s, u)
}

// OSKeychain is the system keychain. For tests only, SULKY_TEST_KEYFILE
// points to a JSON file {"<harness>": "<key>"} used instead — but only when
// the file lies under a temp dir (testKeyFile), so a stray variable in a
// release environment can never move API keys out of the keychain.
var OSKeychain Keychain = osKeychain{goos: runtime.GOOS}

func init() {
	if p, ok := testKeyFile(os.Getenv("SULKY_TEST_KEYFILE")); ok {
		OSKeychain = fileKeychain(p)
	}
}

// testKeyFile reports the key file SULKY_TEST_KEYFILE names and whether the
// hook is active. The hook exists so tests never touch the real keychain
// (docs/testing.md); a release binary must not honour it, so the file is
// used only when it lies under a temp dir: os.TempDir(), where t.TempDir()
// puts test files, or /tmp, where testenv.Home puts the test SULKY_HOMEs
// (on macOS both are symlinks — /var → /private/var, /tmp → /private/tmp —
// so both sides are resolved before comparing). A path anywhere else is
// ignored and the keychain stays the only store. The value comes in as an
// argument so the check can be tested without touching the environment.
func testKeyFile(v string) (string, bool) {
	if v == "" {
		return "", false
	}
	v = filepath.Clean(v)
	// The file usually does not exist yet (the first `key set` creates it),
	// so EvalSymlinks falls back to its directory; a key file that is itself
	// a symlink is resolved to where it points, which is what the gate must
	// judge.
	p, err := filepath.EvalSymlinks(v)
	if err != nil {
		d, derr := filepath.EvalSymlinks(filepath.Dir(v))
		if derr != nil {
			return "", false
		}
		p = filepath.Join(d, filepath.Base(v))
	}
	for _, r := range [2]string{os.TempDir(), "/tmp"} {
		root, rerr := filepath.EvalSymlinks(r)
		if rerr != nil {
			continue
		}
		if rel, relErr := filepath.Rel(root, p); relErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return p, true
		}
	}
	return "", false
}

type fileKeychain string

// load reads the key file. A missing file is empty (the first Set creates
// it); a file that exists but cannot be read or parsed is an error, never
// an empty keychain: silently dropping keys would hide corruption.
func (f fileKeychain) load() (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(string(f))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("key file %s: %w", string(f), err)
	}
	return m, nil
}

func (f fileKeychain) Get(_, u string) (string, error) {
	m, err := f.load()
	if err != nil {
		return "", err
	}
	if k, ok := m[u]; ok {
		return k, nil
	}
	return "", keyring.ErrNotFound
}

func (f fileKeychain) Set(_, u, p string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	m[u] = p
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(string(f), b, 0o600)
}

func (f fileKeychain) Delete(_, u string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	delete(m, u)
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(string(f), b, 0o600)
}

// APIKey returns the stored key for a harness.
func APIKey(kc Keychain, harnessName string) (string, error) {
	k, err := kc.Get(KeychainService, harnessName)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", fmt.Errorf("no API key for harness %s in the keychain – run `sulky harness key set %s`", harnessName, harnessName)
	}
	if errors.Is(err, ErrNoKeychain) {
		return "", fmt.Errorf("harness %s has auth = \"api_key\", but sulky keeps API keys only in the macOS keychain – on %s set auth = \"subscription\" for it and log in with its own command line tool: %w", harnessName, runtime.GOOS, err)
	}
	return k, err
}

// ---- the harness's own login ----

// KeychainHas reports whether the keychain has an item for service. It
// reads only the item's attributes (no secret, no prompt). With
// SULKY_TEST_KEYFILE (tests), the file's keys are the services.
var KeychainHas = func(service string) bool {
	if p, ok := testKeyFile(os.Getenv("SULKY_TEST_KEYFILE")); ok {
		m, err := fileKeychain(p).load()
		if err != nil {
			return false // a broken file proves no login; the key commands report the error
		}
		_, has := m[service]
		return has
	}
	if runtime.GOOS != "darwin" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "security", "find-generic-password", "-s", service).Run() == nil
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
	_, ok := testKeyFile(os.Getenv("SULKY_TEST_KEYFILE"))
	return runtime.GOOS == "darwin" || ok
}

// ---- warnings ----

// ModelWarnings flags billing pitfalls of a harness/model/auth combination (§9).
func ModelWarnings(name string, h config.Harness, model string) []string {
	var out []string
	isOpenCode := name == "opencode" || (len(h.Command) > 0 && filepath.Base(h.Command[0]) == "opencode")
	if isOpenCode && strings.HasPrefix(model, "anthropic/") && h.Auth != "api_key" {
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
