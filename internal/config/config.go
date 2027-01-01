// Package config loads ~/.sulky/config.toml. The file is the source of truth
// for projects; the daemon syncs it into SQLite on start and on reload.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/keystore"
	"github.com/gethash/sulky/internal/paths"
)

// DefaultHarness is the harness of a project that names none.
const DefaultHarness = "claude"

// DefaultPortBlock is how many ports one workspace gets when
// daemon.port_block is unset.
const DefaultPortBlock = 10

// DefaultPortRange is the range workspace ports are taken from when
// daemon.port_range is unset: [from, to], both included.
func DefaultPortRange() []int { return []int{20000, 29999} }

// DefaultClaudeCommand is the pinned Claude ACP adapter (see docs/spikes/claude-code.md).
var DefaultClaudeCommand = []string{"npx", "-y", "@agentclientprotocol/claude-agent-acp@0.120.1"}

// DefaultAntigravityCommand runs Antigravity CLI's own ACP server; agy has
// no npm package to pin and updates itself (`agy update`;
// docs/spikes/antigravity.md).
var DefaultAntigravityCommand = []string{"agy", "acp"}

// DefaultCodexCommand is the pinned Codex ACP adapter (docs/spikes/codex.md).
var DefaultCodexCommand = []string{"npx", "-y", "@agentclientprotocol/codex-acp@2.18.0"}

type Config struct {
	Daemon  Daemon             `toml:"daemon"`
	Editor  Editor             `toml:"editor"`
	Notify  Notify             `toml:"notify"`
	Forge   Forges             `toml:"forge"`
	Harness map[string]Harness `toml:"harness"`
	Project map[string]Project `toml:"project"`
	Sidebar Sidebar            `toml:"sidebar"`
}

type Daemon struct {
	// Path is the PATH for everything the daemon starts: harnesses, git,
	// scripts, shells, editors. A launchd agent begins with a minimal PATH
	// (/usr/bin:/bin:/usr/sbin:/sbin) that lacks npx, node or opencode;
	// `sulky install` and the app write the login shell's PATH here.
	// Empty: the daemon keeps the PATH it was started with.
	Path         string `toml:"path"`
	StalledAfter string `toml:"stalled_after"`
	PortRange    []int  `toml:"port_range"`
	PortBlock    int    `toml:"port_block"`
	// ConflictCheck is how often overlapping changes between workspaces
	// are computed (default 5m, "0" disables).
	ConflictCheck string `toml:"conflict_check"`
	// CloneDir is the folder project.clone clones into when the caller
	// names no target: <CloneDir>/<repo name>. A leading ~ is the daemon
	// user's home. Empty: ~/src.
	CloneDir string `toml:"clone_dir"`
	// UploadMax, UploadQuota and UploadKeep limit the files a client sends
	// to a workspace (upload.*): the most for one file (default 200MB), the
	// most a workspace holds in .sulky/uploads, committed and in flight
	// (default 1GB), and how long a committed upload stays in a direct or
	// main workspace, where no worktree takes it along when archived
	// (default 14d). Sizes read as 512KB, 200MB, 1GB or plain bytes.
	UploadMax   string `toml:"upload_max"`
	UploadQuota string `toml:"upload_quota"`
	UploadKeep  string `toml:"upload_keep"`
	// KeyStore is where API keys and forge tokens are kept: auto (the
	// default: the macOS keychain; on Linux systemd-creds where it works,
	// else a 0600 file store), keychain, systemd-creds or file
	// (internal/keystore).
	KeyStore string `toml:"key_store"`
}

// DefaultCloneDir is [daemon] clone_dir without a setting.
const DefaultCloneDir = "~/src"

// CloneDirOrDefault is the absolute folder project.clone clones into by
// default (a relative clone_dir is refused: it would depend on where the
// daemon was started).
func (d Daemon) CloneDirOrDefault() (string, error) {
	dir := strings.TrimSpace(d.CloneDir)
	if dir == "" {
		dir = DefaultCloneDir
	}
	dir = paths.ExpandHome(dir)
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%q must be an absolute path or start with ~", d.CloneDir)
	}
	return filepath.Clean(dir), nil
}

// Defaults of the upload limits.
const (
	DefaultUploadMax   = 200 << 20
	DefaultUploadQuota = 1 << 30
	DefaultUploadKeep  = 14 * 24 * time.Hour
)

// UploadMaxBytes is UploadMax in bytes (default 200 MB).
func (d Daemon) UploadMaxBytes() int64 { return sizeOr(d.UploadMax, DefaultUploadMax) }

// UploadQuotaBytes is UploadQuota in bytes (default 1 GB).
func (d Daemon) UploadQuotaBytes() int64 { return sizeOr(d.UploadQuota, DefaultUploadQuota) }

// UploadKeepAge is UploadKeep as a duration (default 14 days).
func (d Daemon) UploadKeepAge() time.Duration {
	if d.UploadKeep == "" {
		return DefaultUploadKeep
	}
	if v, err := ParseAge(d.UploadKeep); err == nil {
		return v
	}
	return DefaultUploadKeep
}

func sizeOr(s string, def int64) int64 {
	if s == "" {
		return def
	}
	if n, err := ParseSize(s); err == nil {
		return n
	}
	return def
}

// Editor is [editor]: the program that "open in editor" starts. The daemon
// resolves it on the machine whose files are opened.
type Editor struct {
	// Name is "auto" (the default: the first installed editor sulky knows)
	// or an editor id (internal/editor).
	Name string `toml:"name"`
	// Command replaces the named editor's command, e.g. code-insiders for
	// vscode: a name looked up along PATH, or a path. It needs a Name,
	// since the editor decides how a folder and a line are passed.
	Command string `toml:"command"`
	// Remote is the editor that opens a workspace of a daemon on another
	// machine, from the machine the person sits at: "auto" (the default:
	// the first installed editor that can), "off", or an editor id with a
	// remote form (internal/editor). Read by clients, not the daemon: the
	// editors are the ones installed where the client runs.
	Remote string `toml:"remote"`
}

// SearchPath is Path with a leading ~ expanded in every entry ("" if unset).
func (d Daemon) SearchPath() string {
	if strings.TrimSpace(d.Path) == "" {
		return ""
	}
	parts := strings.Split(d.Path, string(os.PathListSeparator))
	for i, p := range parts {
		parts[i] = paths.ExpandHome(strings.TrimSpace(p))
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// ConflictCheckInterval parses Daemon.ConflictCheck (default 5m, 0 = off).
func (d Daemon) ConflictCheckInterval() time.Duration {
	if d.ConflictCheck == "" {
		return 5 * time.Minute
	}
	if v, err := time.ParseDuration(d.ConflictCheck); err == nil && v >= 0 {
		return v
	}
	return 5 * time.Minute
}

// Forges configures code hosting services. A remote's host picks the
// forge; a token is only ever sent to the API of its own forge and host.
type Forges struct {
	GitHub  GitHubForge `toml:"github"`
	GitLab  HostedForge `toml:"gitlab"`
	Forgejo HostedForge `toml:"forgejo"`
}

// HostedForge is a forge with an instance per host (GitLab, Forgejo); each
// host has its own API and token.
type HostedForge struct {
	Hosts []string `toml:"hosts"` // default gitlab.com resp. codeberg.org
	// APIURL overrides https://<host>/api/v4 (GitLab) or /api/v1 (Forgejo)
	// for an instance under a path or another port; only with one host.
	APIURL string `toml:"api_url"`
}

// Forge kinds.
const (
	ForgeGitHub  = "github"
	ForgeGitLab  = "gitlab"
	ForgeForgejo = "forgejo"
)

// API returns the API root of the host.
func (f HostedForge) API(kind, host string) string {
	if f.APIURL != "" {
		return strings.TrimRight(f.APIURL, "/")
	}
	if kind == ForgeGitLab {
		return "https://" + host + "/api/v4"
	}
	return "https://" + host + "/api/v1"
}

// Hosted returns the hosted forge of the kind (gitlab, forgejo).
func (f Forges) Hosted(kind string) (HostedForge, bool) {
	switch kind {
	case ForgeGitLab:
		return f.GitLab, true
	case ForgeForgejo:
		return f.Forgejo, true
	}
	return HostedForge{}, false
}

// Kind returns the forge that serves remotes on host, or "".
func (f Forges) Kind(host string) string {
	for kind, hosts := range map[string][]string{ForgeGitHub: f.GitHub.Hosts, ForgeGitLab: f.GitLab.Hosts, ForgeForgejo: f.Forgejo.Hosts} {
		if slices.ContainsFunc(hosts, func(h string) bool { return strings.EqualFold(h, host) }) {
			return kind
		}
	}
	return ""
}

type GitHubForge struct {
	APIURL string   `toml:"api_url"` // default https://api.github.com
	Hosts  []string `toml:"hosts"`   // remote hosts served by it, default ["github.com"]
}

type Notify struct {
	MacOS   *bool  `toml:"macos"` // default true
	NtfyURL string `toml:"ntfy_url"`
	// NtfyDetails sends agent text / commands to ntfy too. Off by default:
	// ntfy topics may live on a third-party server.
	NtfyDetails bool `toml:"ntfy_details"`
	// MinInterval between notifications per session (default 60s).
	MinInterval string `toml:"min_interval"`
}

// MacOSEnabled reports whether macOS notifications are on (default true).
func (n Notify) MacOSEnabled() bool { return n.MacOS == nil || *n.MacOS }

// MinIntervalDuration parses Notify.MinInterval (default 60s).
func (n Notify) MinIntervalDuration() time.Duration {
	if d, err := time.ParseDuration(n.MinInterval); err == nil && d >= 0 && n.MinInterval != "" {
		return d
	}
	return 60 * time.Second
}

type Harness struct {
	Command []string          `toml:"command"`
	Auth    string            `toml:"auth"` // subscription | api_key | provider
	Env     map[string]string `toml:"env"`
	// KeyEnv is the variable the API key from the keychain is put into
	// when auth = "api_key" (e.g. ANTHROPIC_API_KEY).
	KeyEnv string `toml:"key_env"`
	// How to make the agent ask before edits/commands (project approvals = "ask"):
	AskMode string            `toml:"ask_mode"` // ACP mode to select (Claude: "default")
	AskEnv  map[string]string `toml:"ask_env"`  // extra environment (OpenCode: OPENCODE_CONFIG_CONTENT)
	// AskModes are the modes in which the agent still asks before edits
	// and commands (Claude: default, plan). With approvals = "ask", leaving
	// them needs a confirmation. Default: just ask_mode.
	AskModes []string `toml:"ask_modes"`
	// Resume is the command template to continue a session outside sulky;
	// {cwd} and {id} are replaced. Empty: no hint.
	Resume string `toml:"resume"`
	// ResumeInstall is how to install the program the resume command
	// runs, for `sulky doctor` and a handoff while it is not on the PATH
	// (Codex: sulky runs it through npx only, which puts nothing there).
	ResumeInstall string `toml:"resume_install"`
	// InUseReason is the data.reason of the error with which session/resume
	// or session/load refuses a session another client of the harness
	// still holds open (Codex: thread_active_writer); InUseFix is the
	// command that frees it. A reclaim that meets it says so instead of
	// the raw error.
	InUseReason string `toml:"in_use_reason"`
	InUseFix    string `toml:"in_use_fix"`
	// Reclaim is how a reclaim reopens the agent's session: "resume"
	// (session/resume, no history replayed; the default, used when the
	// agent announces it, else session/load) or "load" (always
	// session/load). Every built-in harness resumes (docs/spikes/*.md
	// "Resume").
	Reclaim string `toml:"reclaim"`
	// SkipEndsTurn: declining one of the agent's questions ends its turn
	// (OpenCode ends it cancelled; docs/spikes/opencode.md), so a UI says so
	// beside Skip.
	SkipEndsTurn *bool `toml:"skip_ends_turn"`
	// Login says where the harness keeps its own login, for `sulky doctor`:
	// "keychain:<service>" or "file:<path>"; any one found counts.
	Login []string `toml:"login"`
	// LoginProvider names whom that login belongs to, for people ("Claude"
	// for Claude Code's subscription, "ChatGPT" for Codex, "Google" for
	// Antigravity); empty when the login holds keys of several providers
	// (OpenCode).
	LoginProvider string `toml:"login_provider"`
	// LoginFix tells a person how to log in when sulky doctor finds no
	// login; empty: a generic hint.
	LoginFix string `toml:"login_fix"`
	// LoginCommand is the command that logs the harness in, run in a
	// terminal on the machine the daemon runs on (a client offers it as
	// "Log in on <host>" over ssh -t); empty when the harness has none
	// that sulky knows.
	LoginCommand []string `toml:"login_command"`
	// ProcessDir is where the harness process starts: "workspace" (default)
	// or "session" (its directory under ~/.sulky/sessions). The agent works
	// in the workspace either way (the cwd of session/new). "session" keeps
	// a repo's own config for the launcher out of it: npx reads the .npmrc
	// of the directory it starts in, and a project's `before=` or registry
	// would decide which adapter runs.
	ProcessDir string `toml:"process_dir"`
	// CLIVersion says where an npx adapter's installation names the version
	// of the agent it bundles: "<file under its node_modules>:<JSON key>".
	// The built-in Claude adapter bundles Claude Code in its SDK.
	CLIVersion string `toml:"cli_version"`
	// AskSkipsMCP: even with approvals = "ask" the harness runs MCP tools
	// without asking, unless ask_mcp_env adds a rule for them (OpenCode:
	// its permission config covers an MCP tool only under the server's
	// name). Where that holds (SkipsMCP), sulky warns where MCP servers
	// are configured, leaves out its own commit tool and lets
	// agent_workspaces = "start" propose. nil: the built-in harness's
	// value (false for a harness of one's own).
	AskSkipsMCP *bool `toml:"ask_skips_mcp"`
	// AskMCPEnv makes the harness ask before the tools of the MCP servers
	// a session gets, where ask_env alone cannot name them: per variable,
	// a JSON template merged into that variable's JSON value from ask_env
	// once for every server, with {server} replaced by the server's name
	// as the harness writes it into a tool name (every character outside
	// A-Z, a-z, 0-9, _ and - as _). Objects merge key by key in their
	// order, arrays are appended to, anything else is replaced. OpenCode:
	// {"permission":{"{server}_*":"ask"}} (docs/spikes/opencode.md).
	AskMCPEnv map[string]string `toml:"ask_mcp_env"`
	// Stops map sulky's four stops (plan, ask, edits, auto) to what the
	// harness sets for each: a list of "option=value" (an option's id or
	// category) or a bare value of its mode option, applied in order.
	// The stop also decides how sulky answers permission requests
	// (attention.EvaluateStop), so stops that share a mode (OpenCode's
	// build) still differ. A stop left out is not available.
	Stops map[string][]string `toml:"stops"`
	// MCPToolName is how the harness names an MCP tool in a permission
	// request, with {server} and {tool} (each with every character
	// outside A-Z, a-z, 0-9, _ and - as _): what a policy's tool =
	// "<server>.<tool>" matches. Claude: mcp__{server}__{tool}, OpenCode:
	// {server}_{tool}. Codex names no tool in its request; sulky takes
	// server and tool from the tool call before it and names it in the
	// neutral form {server}.{tool} (MCPToolNeutral), which is therefore
	// Codex' form; the same for Antigravity, which names every MCP tool
	// call_mcp_tool. Empty: the harness names no tool, so no tool rule
	// matches there.
	MCPToolName string `toml:"mcp_tool_name"`
	// WaitMax is how long, in seconds, one call of the planner's tool wait
	// may block on this harness (0: DefaultWaitMax). It stays below the
	// harness's own limit for an MCP tool call and below stalled_after,
	// since OpenCode logs nothing while a call runs (docs/spikes/claude-code.md,
	// spikes/opencode.md, spikes/codex.md "MCP tool duration"). Config.WaitMax
	// is what applies.
	WaitMax int `toml:"wait_max"`
	// MCPConfigEnv names an environment variable that carries sulky's own
	// MCP server as Codex config JSON ({"mcp_servers": {"sulky":
	// {command, args, env, tool_timeout_sec}}}) instead of session/new:
	// Codex fails an MCP call after 300 s, its limit is set only per
	// server, and its adapter writes servers from session/new without one
	// (docs/spikes/codex.md). tool_timeout_sec is the wait cap plus
	// WaitMargin. Empty: sulky's server goes into session/new.
	MCPConfigEnv string `toml:"mcp_config_env"`
	// LimitsArgs, appended to Command, start a Codex app-server whose
	// account/rateLimits/read the daemon asks for the plan windows, since
	// Codex reports none over ACP (docs/spikes/codex.md, "Plan limits via
	// the app-server"). Asked only under auth = "subscription"; empty (or
	// limits_args = []) asks nothing.
	LimitsArgs []string `toml:"limits_args"`
	// LimitsCommand is a command that prints the plan windows the way
	// Antigravity's `agy usage --json` does; the daemon runs it instead of
	// an app-server (docs/spikes/antigravity.md, "Plan limits"). Asked only
	// under auth = "subscription"; empty asks nothing.
	LimitsCommand []string `toml:"limits_command"`
	// AgentLabel names the agent in an Assisted-by trailer ("Claude",
	// "Codex"); empty: the harness's name. A harness of one's own whose
	// command is a built-in adapter's inherits the built-in label, so a
	// second Claude account does not sign as "claude-work".
	AgentLabel string `toml:"agent_label"`
	// The fields below describe the adapter, not a setting: a built-in
	// harness has them, a harness of one's own inherits them when its
	// command runs the same adapter (inheritAdapter).
	//
	// ReportsLimits: the adapter reports plan windows itself over ACP
	// (Claude's), so no limits_args or limits_command is needed for the
	// account to have any.
	ReportsLimits bool `toml:"-"`
	// AccountOrder places the harness among account.usage's accounts,
	// 1 first; 0 sorts after the ordered ones, by name.
	AccountOrder int `toml:"-"`
	// UpdateCommand is the agent's own command to update it, for an
	// adapter that is not npx-pinned (`sulky harness update` names it).
	UpdateCommand string `toml:"-"`
	// WarnAnthropicModels: an anthropic/ model of this harness bills the
	// API, never a Claude subscription (OpenCode).
	WarnAnthropicModels bool `toml:"-"`
}

// HasLimits reports whether sulky can ask the harness for its plan
// windows (limits_args or limits_command).
func (h Harness) HasLimits() bool { return len(h.LimitsArgs) > 0 || len(h.LimitsCommand) > 0 }

// Bounds of the planner's tool wait, in seconds. DefaultWaitMax is the
// cap of a harness without wait_max (and of `sulky mcp` without
// --max-wait): below Codex's 300 s, the shortest limit probed. WaitMargin
// is what a cap keeps below stalled_after and, with mcp_config_env,
// below the harness's own timeout: wait returns up to a poll (2 s) and
// the daemon's retries (30 s) after its cap. MinWait is the least a short
// stalled_after leaves.
const (
	DefaultWaitMax = 270
	WaitMargin     = 120
	MinWait        = 30
)

// WaitMax is the cap of the tool wait for sessions on h: its wait_max,
// kept WaitMargin below stalled_after, so a harness that logs nothing
// during the call does not turn stalled while its planner waits.
func (c *Config) WaitMax(h Harness) int {
	n := h.WaitMax
	if n <= 0 {
		n = DefaultWaitMax
	}
	if limit := int(c.StalledAfterDuration()/time.Second) - WaitMargin; n > limit {
		n = max(limit, MinWait)
	}
	return n
}

// The stops of the ring, in its order.
const (
	StopPlan  = "plan"
	StopAsk   = "ask"
	StopEdits = "edits"
	StopAuto  = "auto"
)

// StopIDs are the stops in ring order.
var StopIDs = []string{StopPlan, StopAsk, StopEdits, StopAuto}

// StopAsks reports whether a session in the stop still asks the person
// before edits and commands: plan and ask do, edits and auto answer
// (some) requests themselves and so need a confirmation in a project
// with approvals = "ask".
func StopAsks(stop string) bool { return stop == StopPlan || stop == StopAsk }

// StopSetting is one option a stop sets.
type StopSetting struct {
	Option string // option id or category; "" for the mode option (category mode)
	Value  string
}

// StopSettings parses a stop's entries ("option=value" or a bare mode
// value).
func (h Harness) StopSettings(stop string) []StopSetting {
	var out []StopSetting
	for _, e := range h.Stops[stop] {
		opt, val, ok := strings.Cut(e, "=")
		if !ok {
			opt, val = "", e
		}
		out = append(out, StopSetting{Option: strings.TrimSpace(opt), Value: strings.TrimSpace(val)})
	}
	return out
}

// MCPWarning is the warning for a project with approvals = "ask" and MCP
// servers on a harness that runs MCP tools without asking ("" if none).
func MCPWarning(p Project, h Harness, harnessName string) string {
	if p.Approvals != "ask" || !h.SkipsMCP() || len(p.MCP) == 0 {
		return ""
	}
	return fmt.Sprintf("approvals = \"ask\", but %s runs the tools of MCP servers (%d configured) without asking", harnessName, len(p.MCP))
}

// SkipsMCP reports whether, with approvals = "ask", the harness runs the
// tools of MCP servers without asking: it does so on its own
// (ask_skips_mcp) and ask_mcp_env adds no rule that makes it ask.
func (h Harness) SkipsMCP() bool {
	if h.AskSkipsMCP == nil || !*h.AskSkipsMCP {
		return false
	}
	_, err := h.AskEnvFor([]string{"x"})
	return len(h.AskMCPEnv) == 0 || err != nil
}

// AskEnvFor is the environment that makes the harness ask in a session
// that gets the MCP servers named: ask_env with ask_mcp_env merged in once
// per server (in their order, each name once). On an error (a value or
// template that is not a JSON object) it is ask_env alone, and the
// harness runs MCP tools without asking.
func (h Harness) AskEnvFor(servers []string) (map[string]string, error) {
	env := maps.Clone(h.AskEnv)
	if len(h.AskMCPEnv) == 0 {
		return env, nil
	}
	if env == nil {
		env = map[string]string{}
	}
	var names []string
	for _, srv := range servers {
		if n := acp.MCPNamePart(srv); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	out := maps.Clone(env)
	for _, k := range slices.Sorted(maps.Keys(h.AskMCPEnv)) {
		v := json.RawMessage(strings.TrimSpace(env[k]))
		if len(v) == 0 {
			v = json.RawMessage("{}")
		}
		if !isJSONObject(v) {
			return env, fmt.Errorf("ask_env %s is not a JSON object", k)
		}
		for _, n := range names {
			patch := json.RawMessage(strings.ReplaceAll(h.AskMCPEnv[k], "{server}", n))
			if !isJSONObject(patch) {
				return env, fmt.Errorf("ask_mcp_env %s is not a JSON object", k)
			}
			var err error
			if v, err = mergeJSON(v, patch); err != nil {
				return env, fmt.Errorf("ask_mcp_env %s: %w", k, err)
			}
		}
		out[k] = string(v)
	}
	return out, nil
}

// isJSONObject reports whether raw is one valid JSON object.
func isJSONObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return json.Valid(raw) && len(raw) > 0 && raw[0] == '{'
}

// mergeJSON merges patch into v: objects key by key, keeping the order
// of v's keys and adding patch's new keys after them (OpenCode's last
// matching permission rule wins, so order matters); arrays are appended
// to; anything else is replaced by patch.
func mergeJSON(v, patch json.RawMessage) (json.RawMessage, error) {
	v, patch = bytes.TrimSpace(v), bytes.TrimSpace(patch)
	switch {
	case len(v) > 0 && len(patch) > 0 && v[0] == '{' && patch[0] == '{':
		keys, vals, err := jsonObject(v)
		if err != nil {
			return nil, err
		}
		pkeys, pvals, err := jsonObject(patch)
		if err != nil {
			return nil, err
		}
		for _, k := range pkeys {
			if old, ok := vals[k]; ok {
				if vals[k], err = mergeJSON(old, pvals[k]); err != nil {
					return nil, err
				}
				continue
			}
			keys, vals[k] = append(keys, k), pvals[k]
		}
		var b bytes.Buffer
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			b.Write(kb)
			b.WriteByte(':')
			b.Write(vals[k])
		}
		b.WriteByte('}')
		return b.Bytes(), nil
	case len(v) > 0 && len(patch) > 0 && v[0] == '[' && patch[0] == '[':
		var a, p []json.RawMessage
		if err := json.Unmarshal(v, &a); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(patch, &p); err != nil {
			return nil, err
		}
		return json.Marshal(append(a, p...))
	}
	return patch, nil
}

// jsonObject reads a JSON object's keys in their order and its values
// (a key given twice keeps its first place and its last value).
func jsonObject(raw json.RawMessage) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, fmt.Errorf("not a JSON object")
	}
	var keys []string
	vals := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, ok := vals[k]; !ok {
			keys = append(keys, k)
		}
		vals[k] = v
	}
	return keys, vals, nil
}

// Values of Harness.ProcessDir.
const (
	ProcessDirWorkspace = "workspace"
	ProcessDirSession   = "session"
)

// Built-in harness definitions; a [harness.<name>] block in config.toml
// overrides individual fields.
var builtinHarness = map[string]Harness{
	"claude": {
		Command: DefaultClaudeCommand, Auth: "subscription", KeyEnv: "ANTHROPIC_API_KEY",
		AskMode: "default", AskModes: []string{"default", "plan"}, Resume: "cd {cwd} && claude --resume {id}",
		ResumeInstall: "npm install -g @anthropic-ai/claude-code",
		// The checklist (plan entries) needs the todo and task tools, which
		// the adapter only offers with both set. CLAUDE_CODE_ARTIFACT loads
		// Claude Code's claude.ai artifact tools outside its IDE extensions
		// (2.1.340 on); it is undocumented, and without it they are only
		// missing (docs/spikes/claude-code.md).
		Env: map[string]string{"CLAUDE_CODE_ENABLE_TODO_TOOLS": "1", "CLAUDE_CODE_ENABLE_TASKS": "1",
			"CLAUDE_CODE_ARTIFACT": "1"},
		Stops: map[string][]string{StopPlan: {"plan"}, StopAsk: {"default"}, StopEdits: {"acceptEdits"}, StopAuto: {"auto"}},
		// Claude Code's subscription login: the macOS keychain, elsewhere a file.
		Login:         []string{"keychain:Claude Code-credentials", "file:~/.claude/.credentials.json"},
		LoginProvider: "Claude",
		LoginFix:      "run `claude` in a terminal and log in (/login)",
		LoginCommand:  []string{"claude", "/login"},
		// The adapter works in the cwd of session/new (docs/spikes/claude-code.md).
		ProcessDir: ProcessDirSession,
		CLIVersion: "@anthropic-ai/claude-agent-sdk/package.json:claudeCodeVersion",
		// The permission request's tool call carries the tool's name
		// (name, _meta.claudeCode.toolName; docs/spikes/claude-code.md).
		MCPToolName: "mcp__{server}__{tool}",
		// No limit on an MCP call up to 620 s, and its heartbeat keeps the
		// log busy meanwhile (docs/spikes/claude-code.md); stalled_after bounds it.
		WaitMax:    480,
		AgentLabel: "Claude", ReportsLimits: true, AccountOrder: 1,
	},
	"opencode": {
		Command: []string{"opencode", "acp"}, Auth: "provider", KeyEnv: "ANTHROPIC_API_KEY",
		AskEnv: map[string]string{"OPENCODE_CONFIG_CONTENT": `{"permission":{"edit":"ask","bash":"ask","webfetch":"ask"}}`},
		// Its permission config covers an MCP tool only by its name,
		// <server>_<tool>: a rule per server the session gets. The
		// deprecated permission object, since older versions may not know
		// the permissions array; 2.5.1 asks with either (docs/spikes/opencode.md).
		AskSkipsMCP: new(true),
		AskMCPEnv:   map[string]string{"OPENCODE_CONFIG_CONTENT": `{"permission":{"{server}_*":"ask"}}`},
		// The mode option picks the agent: plan, or build for the rest;
		// sulky's answers make the difference (docs/spikes/opencode.md).
		Stops:         map[string][]string{StopPlan: {"plan"}, StopAsk: {"build"}, StopEdits: {"build"}, StopAuto: {"build"}},
		Resume:        "cd {cwd} && opencode --session {id}",
		ResumeInstall: "npm install -g opencode-ai",
		Login:         []string{"file:~/.local/share/opencode/auth.json"},
		LoginCommand:  []string{"opencode", "auth", "login"},
		// Its tool ids (docs/spikes/opencode.md); it asks for MCP tools only with
		// a permission config that covers them.
		MCPToolName: "{server}_{tool}",
		// No limit up to 620 s, but nothing in the log during the call:
		// stalled_after (10 min) is the real limit (docs/spikes/opencode.md).
		WaitMax: 480,
		// Declining or cancelling its question ends the turn cancelled.
		SkipEndsTurn: new(true),
		AgentLabel:   "OpenCode", WarnAnthropicModels: true,
	},
	"codex": {
		// ChatGPT login by default; auth = "api_key" bills OPENAI_API_KEY.
		Command: DefaultCodexCommand, Auth: "subscription", KeyEnv: "OPENAI_API_KEY",
		// read-only asks before commands and edits; workspace-write and
		// agent (its default, "auto review") run them in the workspace.
		AskMode: "read-only", AskModes: []string{"read-only"},
		// Plan is a collaboration mode beside the sandbox mode; Edits is
		// read-only with sulky answering edits, Auto its own "agent"
		// (docs/spikes/codex.md).
		Stops: map[string][]string{
			StopPlan:  {"collaboration_mode=plan", "mode=read-only"},
			StopAsk:   {"collaboration_mode=default", "mode=read-only"},
			StopEdits: {"collaboration_mode=default", "mode=read-only"},
			StopAuto:  {"collaboration_mode=default", "mode=agent"},
		},
		// Without its background server: a session resumed through it stays
		// open there after the command line tool quits, and a reclaim then
		// fails (docs/spikes/codex.md, "Handoff and locking").
		Resume: "cd {cwd} && codex resume --disable daemon_auto_start {id}",
		// sulky runs Codex through npx only: its own command line tool is
		// not on the PATH unless installed (docs/spikes/codex.md).
		ResumeInstall: "brew install codex",
		// Codex still holds a session another of its clients has open, the
		// command line tool resumed without the flag above for one.
		InUseReason: "thread_active_writer", InUseFix: "codex app-server daemon stop",
		Login: []string{"file:~/.codex/auth.json"},
		// The command line tool's, which sulky's npx run does not put on
		// the PATH (see ResumeInstall).
		LoginCommand: []string{"codex", "login"},
		// The login is a ChatGPT account (docs/spikes/codex.md).
		LoginProvider: "ChatGPT",
		// Like Claude's adapter it works in the cwd of session/new.
		ProcessDir: ProcessDirSession,
		// Its request for an MCP tool names none; sulky takes server and
		// tool from the tool call before it (docs/spikes/codex.md).
		MCPToolName: MCPToolNeutral,
		// It fails an MCP call after 300 s unless the server's
		// tool_timeout_sec says otherwise, which only its config can
		// (docs/spikes/codex.md): sulky's server goes there, with 600 s.
		WaitMax:      480,
		MCPConfigEnv: "CODEX_CONFIG",
		// Its plan windows come from the Codex it bundles, run as an
		// app-server (`codex-acp cli app-server`), not over ACP.
		LimitsArgs: []string{"cli", "app-server"},
		AgentLabel: "Codex", AccountOrder: 2,
	},
	"antigravity": {
		// Antigravity CLI's own ACP server; Google ended Gemini CLI for
		// personal accounts (docs/spikes/antigravity.md). It works in the
		// cwd of session/new and needs no npx, so it starts in the
		// workspace like OpenCode.
		Command: DefaultAntigravityCommand, Auth: "subscription",
		// Only read together with "modelProvider": "gemini" in its
		// settings.json; a subscription session drops it either way.
		KeyEnv: "GEMINI_API_KEY",
		// default asks before edits, commands and MCP tools; plan asks too
		// (it is no read-only mode).
		AskMode: "default", AskModes: []string{"default", "plan"},
		// auto ran `rm -f` without asking: like every auto stop it needs
		// the person's confirmation under approvals = "ask".
		Stops:  map[string][]string{StopPlan: {"plan"}, StopAsk: {"default"}, StopEdits: {"accept-edits"}, StopAuto: {"auto"}},
		Resume: "cd {cwd} && agy --conversation {id}",
		// agy has no package manager entry; its installer puts it in
		// ~/.local/bin.
		ResumeInstall: "curl -fsSL https://antigravity.google/cli/install.sh | bash",
		// Its Google login: in the macOS keychain (service gemini, account
		// antigravity); on Linux in a 0600 file when no D-Bus session bus
		// is there (a server, a container). A Linux desktop with a keyring
		// keeps it there instead, where sulky cannot look, so doctor may
		// name it missing; the check is only a warning.
		Login:         []string{"keychain:gemini", "file:~/.gemini/antigravity-cli/antigravity-oauth-token"},
		LoginProvider: "Google",
		LoginFix:      "run `agy acp --login` in a terminal and log in with Google",
		// Headless: it prints a Google link, the page it leads to shows a
		// code, and the person pastes it back, so it works over ssh -t.
		LoginCommand: []string{"agy", "acp", "--login"},
		// Every MCP tool call is named call_mcp_tool; sulky takes server
		// and tool from its rawInput (acp.ToolCallInfo.MCPTool).
		MCPToolName: MCPToolNeutral,
		// It fails an MCP call after 180 s and logs nothing meanwhile; a
		// wait returns up to 32 s after its cap.
		WaitMax: 120,
		// `agy usage --json` names the weekly window; nothing over ACP.
		LimitsCommand: []string{"agy", "usage", "--json"},
		AgentLabel:    "Antigravity", AccountOrder: 3,
		// agy has no npx pin to move.
		UpdateCommand: "agy update",
	},
}

type Project struct {
	Name    string `toml:"name"`
	Harness string `toml:"harness"`
	Model   string `toml:"model"`
	Mode    string `toml:"mode"` // raw ACP session mode for the project's harness (overrides approvals)
	// Stop is the stop new sessions start in (plan, ask, edits, auto);
	// it sets the mode, so Mode is ignored while it is set.
	Stop   string `toml:"stop"`
	Effort string `toml:"effort"` // reasoning effort for the project's harness (e.g. low, high)
	// Approvals: "ask" makes every harness ask before edits/commands, so
	// sulky's policies and inbox apply; "" / "harness" keeps the harness's
	// own configuration.
	Approvals string   `toml:"approvals"`
	CopyFiles []string `toml:"copy_files"`
	Setup     string   `toml:"setup"`
	Run       string   `toml:"run"`
	Teardown  string   `toml:"teardown"`
	Repo      []Repo   `toml:"repo"`
	MCP       []MCP    `toml:"mcp"`
	Policy    []Policy `toml:"policy"`
	Notify    *bool    `toml:"notify"` // default true
	// CommitTrailer adds "Assisted-by: <agent> <model>" for the workspace's
	// sessions to commits made through sulky (`sulky ws commit`, the
	// agent's commit tool; default true). A commit can leave it out too
	// (workspace.commit no_trailer).
	CommitTrailer *bool `toml:"commit_trailer"`
	// SulkyTools gives every session sulky's own MCP server (read_terminal,
	// and with a git repo commit, pull_request, pr_status; default true).
	SulkyTools *bool `toml:"sulky_tools"`
	// AgentPRs: what sulky's pull_request tool does: "propose" (default)
	// puts the pull request into the inbox for the person to open, "open"
	// pushes and opens it at once.
	AgentPRs string `toml:"agent_prs"`
	// AgentWorkspaces: what sulky's start_workspace tool does: "propose"
	// (default) puts the workspace into the inbox for the person to start,
	// "start" creates and starts it at once, "off" does not offer the
	// orchestration tools (start_workspace, send_prompt, wait, ...).
	AgentWorkspaces string `toml:"agent_workspaces"`
	// MaxAgentWorkspaces caps what agent_workspaces = "start" starts at
	// once: a planner whose workspace already has this many started
	// workspaces that are not archived proposes the next one instead
	// (default 3; 0: no limit).
	MaxAgentWorkspaces *int `toml:"max_agent_workspaces"`
	// Branching is where a new workspace works by default: "new" (a
	// worktree on a new branch sulky/<name>; the default), "pick" (a
	// worktree on an existing branch the person picks) or "direct" (the
	// project folder itself, no worktree). A project without git repos
	// works directly whatever it says.
	Branching string `toml:"branching"`
	// ArchiveLanded lets the daemon archive a workspace whose work has
	// landed: "never" (the default), "now" or an age ("1d", "36h") the
	// workspace has to rest for first. It stops an agent that only waits
	// for its next prompt, never one mid-turn, asking or handed off.
	ArchiveLanded string `toml:"archive_landed"`
}

// ArchiveLanded values besides an age.
const (
	ArchiveLandedNever = "never"
	ArchiveLandedNow   = "now"
)

// ArchiveLandedOrDefault is ArchiveLanded with its default.
func (p Project) ArchiveLandedOrDefault() string {
	if p.ArchiveLanded == "" {
		return ArchiveLandedNever
	}
	return p.ArchiveLanded
}

// ArchiveLandedAfter says how long a landed workspace rests before the
// daemon archives it; ok is false for "never" (and for a value Validate
// refuses).
func (p Project) ArchiveLandedAfter() (after time.Duration, ok bool) {
	switch v := p.ArchiveLandedOrDefault(); v {
	case ArchiveLandedNever:
		return 0, false
	case ArchiveLandedNow:
		return 0, true
	default:
		age, err := ParseAge(v)
		return age, err == nil
	}
}

// AgentPRs values.
const (
	AgentPRsPropose = "propose"
	AgentPRsOpen    = "open"
)

// AgentWorkspaces values.
const (
	AgentWorkspacesPropose = "propose"
	AgentWorkspacesStart   = "start"
	AgentWorkspacesOff     = "off"
)

// AgentWorkspacesOrDefault is AgentWorkspaces with its default.
func (p Project) AgentWorkspacesOrDefault() string {
	if p.AgentWorkspaces == "" {
		return AgentWorkspacesPropose
	}
	return p.AgentWorkspaces
}

// DefaultMaxAgentWorkspaces is max_agent_workspaces when the key is
// not set.
const DefaultMaxAgentWorkspaces = 3

// MaxAgentWorkspacesOrDefault is MaxAgentWorkspaces with its default; 0
// means no limit.
func (p Project) MaxAgentWorkspacesOrDefault() int {
	if p.MaxAgentWorkspaces == nil {
		return DefaultMaxAgentWorkspaces
	}
	return *p.MaxAgentWorkspaces
}

// Branching values.
const (
	BranchingNew    = "new"
	BranchingPick   = "pick"
	BranchingDirect = "direct"
)

// BranchingOrDefault is Branching with its default.
func (p Project) BranchingOrDefault() string {
	if p.Branching == "" {
		return BranchingNew
	}
	return p.Branching
}

// SulkyToolsEnabled reports whether sessions get sulky's MCP server.
func (p Project) SulkyToolsEnabled() bool { return p.SulkyTools == nil || *p.SulkyTools }

// ModeGuarded reports whether, in project p with harness h, sessions must
// stay in a mode that asks before edits and commands unless the person
// confirms: approvals = "ask" and the harness enforces it through its mode
// (not through its environment, like OpenCode).
func ModeGuarded(p Project, h Harness) bool { return p.Approvals == "ask" && h.AskMode != "" }

// Asks reports whether the agent still asks before edits and commands in
// mode.
func (h Harness) Asks(mode string) bool { return slices.Contains(h.AskModes, mode) }

// TrailerEnabled reports whether `ws commit` adds the Assisted-by trailer.
func (p Project) TrailerEnabled() bool { return p.CommitTrailer == nil || *p.CommitTrailer }

// NotifyEnabled reports whether notifications are on for this project.
func (p Project) NotifyEnabled() bool { return p.Notify == nil || *p.Notify }

type Repo struct {
	Name          string `toml:"name"`
	Path          string `toml:"path"`
	DefaultBranch string `toml:"default_branch"`
}

type MCP struct {
	Name    string            `toml:"name"`
	Type    string            `toml:"type"` // "" (stdio) | http | sse
	Command []string          `toml:"command"`
	Env     map[string]string `toml:"env"`
	URL     string            `toml:"url"`
	Headers map[string]string `toml:"headers"`
}

// Policy is one approval rule (§12). The first matching rule wins; without a
// match the request is shown to the user ("ask").
type Policy struct {
	// Name labels the rule where its decisions show (“allowed by policy
	// “lint””). It is not part of the rule: renaming keeps its Hash.
	Name    string `toml:"name"`
	Kind    string `toml:"kind"`    // ACP tool kind: read | edit | delete | move | search | execute | fetch | other | "" (any)
	Command string `toml:"command"` // regex on the shell command (execute)
	Path    string `toml:"path"`    // regex on file paths / URL
	// Tool names one MCP tool as "<server>.<tool>" (sulky.commit): the
	// rule matches only a request for it, by the name the harness gives
	// (Harness.MCPToolName).
	Tool   string `toml:"tool"`
	Action string `toml:"action"` // allow | deny | ask
	// AllowCompound lets an allow rule match commands containing shell
	// operators (; && || | ` $( > < newline). Off by default so that
	// "^npm test" does not also allow "npm test && rm -rf ~".
	AllowCompound bool `toml:"allow_compound"`
}

// PolicyKinds are the ACP tool kinds a rule can name ("" and "*": any).
var PolicyKinds = []string{"read", "edit", "delete", "move", "search", "execute", "think", "fetch", "switch_mode", "other"}

// Hash identifies the rule's text: the same rule keeps it wherever it
// moves, an edited one gets a new one.
func (p Policy) Hash() string {
	kind := p.Kind
	if kind == "*" {
		kind = "" // the same rule
	}
	fields := []any{kind, p.Command, p.Path, p.Action, p.AllowCompound}
	if p.Tool != "" { // rules without one keep the hash they had
		fields = append(fields, p.Tool)
	}
	b, _ := json.Marshal(fields)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// Check validates one rule as config.toml needs it, and also refuses
// what would load but never match (an unknown kind) and an allow rule
// that names nothing: it would allow every request, which takes kind "*"
// to say.
func (p Policy) Check() error {
	switch p.Action {
	case "allow", "deny", "ask":
	default:
		return fmt.Errorf("action must be allow, deny or ask, not %q", p.Action)
	}
	if p.Action == "allow" && p.Kind == "" && p.Command == "" && p.Path == "" && p.Tool == "" {
		return errors.New(`an allow rule without kind, command, path or tool allows every request; to mean that, set kind "*"`)
	}
	if p.Tool != "" {
		if server, tool, ok := strings.Cut(p.Tool, "."); !ok || server == "" || tool == "" {
			return fmt.Errorf("tool %q: name an MCP tool as <server>.<tool>, e.g. sulky.commit", p.Tool)
		}
	}
	if p.Kind != "" && p.Kind != "*" && !slices.Contains(PolicyKinds, p.Kind) {
		return fmt.Errorf("kind %q is not a tool kind (%s, or empty for any)", p.Kind, strings.Join(PolicyKinds, ", "))
	}
	for _, f := range []struct{ name, re string }{{"command", p.Command}, {"path", p.Path}} {
		if f.re == "" {
			continue
		}
		if _, err := regexp.Compile(f.re); err != nil {
			return fmt.Errorf("%s: %v", f.name, err)
		}
	}
	return nil
}

// MCPToolNeutral is the form of an MCP tool's name that stands for any
// harness's (policy.test), and the one sulky gives a Codex or Antigravity
// MCP tool.
const MCPToolNeutral = "{server}.{tool}"

// MCPToolName is the name a harness that names MCP tools by form gives
// the tool rule names ("<server>.<tool>"); "" when form or rule is empty
// or the rule names no server and tool.
func MCPToolName(form, rule string) string {
	server, tool, _ := strings.Cut(rule, ".")
	return MCPToolNameOf(form, server, tool)
}

// MCPToolNameOf is the name a harness that names MCP tools by form gives
// a server's tool; "" when form, server or tool is empty.
func MCPToolNameOf(form, server, tool string) string {
	if form == "" || server == "" || tool == "" {
		return ""
	}
	return strings.NewReplacer("{server}", acp.MCPNamePart(server), "{tool}", acp.MCPNamePart(tool)).Replace(form)
}

// StalledAfterDuration parses Daemon.StalledAfter (default 10m).
func (c *Config) StalledAfterDuration() time.Duration {
	if d, err := time.ParseDuration(c.Daemon.StalledAfter); err == nil && d > 0 {
		return d
	}
	return 10 * time.Minute
}

// ProjectIDs returns the project ids sorted.
func (c *Config) ProjectIDs() []string {
	out := make([]string, 0, len(c.Project))
	for id := range c.Project {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Parse decodes and validates config content (with defaults applied).
func Parse(b []byte) (*Config, error) {
	c := &Config{}
	if err := toml.Unmarshal(b, c); err != nil {
		return nil, err
	}
	c.applyDefaults()
	return c, c.Validate()
}

// Load reads path. A missing file yields defaults.
func Load(path string) (*Config, error) {
	c := &Config{}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := toml.Unmarshal(b, c); err != nil {
			return nil, fmt.Errorf("config %s: %w", path, err)
		}
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

func (c *Config) applyDefaults() {
	if c.Harness == nil {
		c.Harness = map[string]Harness{}
	}
	if c.Editor.Name == "" {
		c.Editor.Name = editor.Auto
	}
	if c.Editor.Remote == "" {
		c.Editor.Remote = editor.RemoteAuto
	}
	for name, b := range builtinHarness {
		h, ok := c.Harness[name]
		c.Harness[name] = mergeBuiltin(h, ok, b)
	}
	for name, h := range c.Harness {
		if _, ok := builtinHarness[name]; !ok {
			h = inheritAdapter(h)
		}
		if h.Auth == "" {
			h.Auth = "subscription"
		}
		if h.AskModes == nil && h.AskMode != "" {
			h.AskModes = []string{h.AskMode}
		}
		if h.ProcessDir == "" {
			h.ProcessDir = ProcessDirWorkspace
		}
		c.Harness[name] = h
	}
	if c.Project == nil {
		c.Project = map[string]Project{}
	}
	for id, p := range c.Project {
		if p.Name == "" {
			p.Name = id
		}
		if p.Harness == "" {
			p.Harness = DefaultHarness
		}
		for i := range p.Repo {
			p.Repo[i].Path = paths.ExpandHome(p.Repo[i].Path)
		}
		for i := range p.MCP {
			for j, a := range p.MCP[i].Command {
				p.MCP[i].Command[j] = paths.ExpandHome(a)
			}
		}
		c.Project[id] = p
	}
	if c.Daemon.PortBlock == 0 {
		c.Daemon.PortBlock = DefaultPortBlock
	}
	if c.Forge.GitHub.APIURL == "" {
		c.Forge.GitHub.APIURL = "https://api.github.com"
	}
	if len(c.Forge.GitHub.Hosts) == 0 {
		c.Forge.GitHub.Hosts = []string{"github.com"}
	}
	if len(c.Forge.GitLab.Hosts) == 0 {
		c.Forge.GitLab.Hosts = []string{"gitlab.com"}
	}
	if len(c.Forge.Forgejo.Hosts) == 0 {
		c.Forge.Forgejo.Hosts = []string{"codeberg.org"}
	}
	if len(c.Daemon.PortRange) == 0 { // a range of another length is left for Validate
		c.Daemon.PortRange = DefaultPortRange()
	}
}

// adapterID identifies the program a harness command runs: the package of
// an npx command (without its version pin), else the executable's name.
func adapterID(cmd []string) string {
	if len(cmd) == 0 {
		return ""
	}
	bin := filepath.Base(cmd[0])
	if bin != "npx" {
		return bin
	}
	for _, a := range cmd[1:] {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if i := strings.LastIndex(a, "@"); i > 0 {
			a = a[:i]
		}
		return a
	}
	return bin
}

// inheritAdapter gives a harness of one's own, whose command runs a
// built-in harness's adapter, what describes that adapter (agent label,
// plan limits over ACP, account order, update command, model warnings). A
// second account of a built-in agent therefore signs, sorts and warns as
// the first does. What the person set wins.
func inheritAdapter(h Harness) Harness {
	id := adapterID(h.Command)
	if id == "" {
		return h
	}
	for _, name := range slices.Sorted(maps.Keys(builtinHarness)) {
		b := builtinHarness[name]
		if adapterID(b.Command) != id {
			continue
		}
		if h.AgentLabel == "" {
			h.AgentLabel = b.AgentLabel
		}
		h.ReportsLimits = h.ReportsLimits || b.ReportsLimits
		if h.AccountOrder == 0 {
			h.AccountOrder = b.AccountOrder
		}
		if h.UpdateCommand == "" {
			h.UpdateCommand = b.UpdateCommand
		}
		h.WarnAnthropicModels = h.WarnAnthropicModels || b.WarnAnthropicModels
		break
	}
	return h
}

// mergeBuiltin fills the gaps of a configured harness entry with the built-in defaults.
func mergeBuiltin(have Harness, ok bool, builtin Harness) Harness {
	if !ok {
		builtin.Env = maps.Clone(builtin.Env)
		return builtin
	}
	h := have
	if len(h.Command) == 0 {
		h.Command = builtin.Command
	}
	if h.Auth == "" {
		h.Auth = builtin.Auth
	}
	if h.KeyEnv == "" {
		h.KeyEnv = builtin.KeyEnv
	}
	if h.AskMode == "" && h.AskEnv == nil {
		h.AskMode, h.AskEnv = builtin.AskMode, builtin.AskEnv
		if h.AskModes == nil {
			h.AskModes = builtin.AskModes
		}
		if h.AskMCPEnv == nil {
			h.AskMCPEnv = builtin.AskMCPEnv
		}
	}
	// What the harness does not ask for stays so with an ask_env of
	// one's own, unless one's own ask_mcp_env covers it or
	// ask_skips_mcp = false says that one's own ask_env does: the
	// built-in ask_mcp_env is written for the built-in ask_env and is
	// not merged into another.
	if h.AskSkipsMCP == nil {
		h.AskSkipsMCP = builtin.AskSkipsMCP
	}
	if h.Resume == "" {
		h.Resume = builtin.Resume
	}
	if h.ResumeInstall == "" {
		h.ResumeInstall = builtin.ResumeInstall
	}
	if h.InUseReason == "" {
		h.InUseReason, h.InUseFix = builtin.InUseReason, builtin.InUseFix
	}
	if h.Reclaim == "" {
		h.Reclaim = builtin.Reclaim
	}
	if h.SkipEndsTurn == nil {
		h.SkipEndsTurn = builtin.SkipEndsTurn
	}
	if h.Login == nil {
		h.Login = builtin.Login
	}
	if h.LoginProvider == "" {
		h.LoginProvider = builtin.LoginProvider
	}
	if h.LoginFix == "" {
		h.LoginFix = builtin.LoginFix
	}
	if h.LoginCommand == nil {
		h.LoginCommand = builtin.LoginCommand
	}
	if h.ProcessDir == "" {
		h.ProcessDir = builtin.ProcessDir
	}
	if h.CLIVersion == "" {
		h.CLIVersion = builtin.CLIVersion
	}
	if h.Stops == nil {
		h.Stops = builtin.Stops
	}
	if h.MCPToolName == "" {
		h.MCPToolName = builtin.MCPToolName
	}
	if h.WaitMax == 0 {
		h.WaitMax = builtin.WaitMax
	}
	if h.MCPConfigEnv == "" {
		h.MCPConfigEnv = builtin.MCPConfigEnv
	}
	if h.LimitsArgs == nil { // limits_args = [] turns them off
		h.LimitsArgs = builtin.LimitsArgs
	}
	if h.LimitsCommand == nil { // limits_command = [] turns it off
		h.LimitsCommand = builtin.LimitsCommand
	}
	if h.AgentLabel == "" {
		h.AgentLabel = builtin.AgentLabel
	}
	h.ReportsLimits = h.ReportsLimits || builtin.ReportsLimits
	if h.AccountOrder == 0 {
		h.AccountOrder = builtin.AccountOrder
	}
	if h.UpdateCommand == "" {
		h.UpdateCommand = builtin.UpdateCommand
	}
	h.WarnAnthropicModels = h.WarnAnthropicModels || builtin.WarnAnthropicModels
	if len(builtin.Env) > 0 {
		env := maps.Clone(builtin.Env)
		maps.Copy(env, h.Env) // one's own values win
		h.Env = env
	}
	return h
}

// validate: a host belongs to one forge, an API override to one host.
func (f Forges) validate() []string {
	var errs []string
	owner := map[string]string{}
	for _, k := range []struct {
		kind  string
		hosts []string
	}{{ForgeGitHub, f.GitHub.Hosts}, {ForgeGitLab, f.GitLab.Hosts}, {ForgeForgejo, f.Forgejo.Hosts}} {
		for _, h := range k.hosts {
			h = strings.ToLower(h)
			if h == "" || strings.ContainsAny(h, "/: ") {
				errs = append(errs, fmt.Sprintf("forge.%s: host %q must be a plain host name", k.kind, h))
			}
			if o, ok := owner[h]; ok && o != k.kind {
				errs = append(errs, fmt.Sprintf("forge.%s: host %s is also in forge.%s", k.kind, h, o))
			}
			owner[h] = k.kind
		}
	}
	for _, kind := range []string{ForgeGitLab, ForgeForgejo} {
		hf, _ := f.Hosted(kind)
		if hf.APIURL != "" && len(hf.Hosts) != 1 {
			errs = append(errs, fmt.Sprintf("forge.%s: api_url needs exactly one host, not %d", kind, len(hf.Hosts)))
		}
	}
	return errs
}

// validateSettings reports the [daemon] values the daemon would otherwise
// replace by their default without a word. The daemon's own setters hold
// the same rules, so a value written by hand and one written by the API
// are judged alike.
func (d Daemon) validateSettings() []string {
	var errs []string
	if d.StalledAfter != "" {
		if v, err := time.ParseDuration(d.StalledAfter); err != nil || v <= 0 {
			errs = append(errs, fmt.Sprintf("daemon.stalled_after: %q is not a duration above 0, like 10m", d.StalledAfter))
		}
	}
	if d.ConflictCheck != "" {
		// The API also keeps a floor (the daemon's minConflictCheck)
		// against a check that runs all the time; a short interval written
		// by hand is the person's (and the tests') to set.
		if v, err := time.ParseDuration(d.ConflictCheck); err != nil || v < 0 {
			errs = append(errs, fmt.Sprintf("daemon.conflict_check: %q must be 0 (only after turns) or a duration like 30s", d.ConflictCheck))
		}
	}
	if d.PortBlock < 0 || d.PortBlock > 1000 {
		errs = append(errs, fmt.Sprintf("daemon.port_block: %d must be between 0 (the default) and 1000", d.PortBlock))
	}
	if r := d.PortRange; len(r) == 0 {
		// the default range
	} else if len(r) != 2 || r[0] < 1024 || r[1] > 65535 || r[0] > r[1] {
		errs = append(errs, fmt.Sprintf("daemon.port_range: %v must be two ports [from, to] with 1024 <= from <= to <= 65535", r))
	} else if d.PortBlock > 0 && r[1]-r[0]+1 < d.PortBlock {
		errs = append(errs, fmt.Sprintf("daemon.port_range: %v is smaller than one block of %d ports", r, d.PortBlock))
	}
	return errs
}

// validate reports the [notify] values that would silently become the default.
func (n Notify) validate() []string {
	var errs []string
	if n.MinInterval != "" {
		if v, err := time.ParseDuration(n.MinInterval); err != nil || v < 0 {
			errs = append(errs, fmt.Sprintf("notify.min_interval: %q is not a duration like 60s or 2m", n.MinInterval))
		}
	}
	if n.NtfyURL != "" {
		if u, err := url.Parse(n.NtfyURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Sprintf("notify.ntfy_url: %q is not an http(s) URL of a topic, like https://ntfy.sh/my-topic", n.NtfyURL))
		}
	}
	return errs
}

// Validate checks references and required fields.
func (c *Config) Validate() error {
	var errs []string
	if _, err := c.Daemon.CloneDirOrDefault(); err != nil {
		errs = append(errs, "daemon.clone_dir: "+err.Error())
	}
	if !editor.Valid(c.Editor.Name) {
		errs = append(errs, fmt.Sprintf("editor.name: unknown editor %q (%s)", c.Editor.Name, strings.Join(editor.IDs(), ", ")))
	}
	if k := c.Daemon.KeyStore; k != "" && !slices.Contains(keystore.Settings, k) {
		errs = append(errs, fmt.Sprintf("daemon.key_store: unknown key store %q (%s)", k, strings.Join(keystore.Settings, ", ")))
	}
	if c.Editor.Command != "" && (c.Editor.Name == "" || c.Editor.Name == editor.Auto) {
		errs = append(errs, "editor.command needs an editor.name: the editor decides how a folder and a line are passed")
	}
	if !editor.ValidRemote(c.Editor.Remote) {
		errs = append(errs, fmt.Sprintf("editor.remote: %q is neither an editor that can open files on another machine nor auto or off (%s)", c.Editor.Remote, strings.Join(editor.RemoteIDs(), ", ")))
	}
	for name, h := range c.Harness {
		errs = append(errs, validateHarness(name, h)...)
	}
	errs = append(errs, c.Daemon.validateSettings()...)
	errs = append(errs, c.Notify.validate()...)
	errs = append(errs, c.Daemon.validateUploads()...)
	errs = append(errs, c.Forge.validate()...)
	errs = append(errs, c.Sidebar.validate()...)
	for _, id := range c.ProjectIDs() {
		errs = append(errs, validateProject(id, c.Project[id], c.Harness)...)
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// The ways a reclaim reopens an agent's session ([harness.*] reclaim).
const (
	ReclaimResume = "resume"
	ReclaimLoad   = "load"
)

// Resumes says whether a reclaim tries session/resume before
// session/load (when the agent announces it).
func (h Harness) Resumes() bool { return h.Reclaim != ReclaimLoad }

// validateHarness reports the problems of one [harness.<name>] entry.
func validateHarness(name string, h Harness) []string {
	var errs []string
	if len(h.Command) == 0 {
		errs = append(errs, fmt.Sprintf("harness.%s: command is empty", name))
	}
	switch h.Auth {
	case "subscription", "api_key", "provider":
	default:
		errs = append(errs, fmt.Sprintf("harness.%s: unknown auth %q", name, h.Auth))
	}
	switch h.ProcessDir {
	case "", ProcessDirWorkspace, ProcessDirSession:
	default:
		errs = append(errs, fmt.Sprintf("harness.%s: process_dir must be %q or %q, not %q", name, ProcessDirWorkspace, ProcessDirSession, h.ProcessDir))
	}
	if h.WaitMax < 0 {
		errs = append(errs, fmt.Sprintf("harness.%s: wait_max must not be negative", name))
	}
	switch h.Reclaim {
	case "", ReclaimResume, ReclaimLoad:
	default:
		errs = append(errs, fmt.Sprintf("harness.%s: reclaim must be %q or %q, not %q", name, ReclaimResume, ReclaimLoad, h.Reclaim))
	}
	for stop := range h.Stops {
		if !slices.Contains(StopIDs, stop) {
			errs = append(errs, fmt.Sprintf("harness.%s: stops: %q is not a stop (%s)", name, stop, strings.Join(StopIDs, ", ")))
		}
		for _, st := range h.StopSettings(stop) {
			if st.Value == "" {
				errs = append(errs, fmt.Sprintf("harness.%s: stops.%s: an entry without a value", name, stop))
			}
		}
	}
	return errs
}

// validateProject reports the problems of one [project.<id>] entry.
func validateProject(id string, p Project, harness map[string]Harness) []string {
	var errs []string
	if !ids.ValidProjectID(id) {
		errs = append(errs, fmt.Sprintf("project.%s: id must match [a-z0-9][a-z0-9_-]* (no dots)", id))
	}
	if _, ok := harness[p.Harness]; !ok {
		errs = append(errs, fmt.Sprintf("project.%s: unknown harness %q", id, p.Harness))
	}
	if len(p.Repo) == 0 {
		errs = append(errs, fmt.Sprintf("project.%s: at least one [[project.%s.repo]] required", id, id))
	}
	switch p.AgentPRs {
	case "", AgentPRsPropose, AgentPRsOpen:
	default:
		errs = append(errs, fmt.Sprintf("project.%s: agent_prs must be %q or %q, not %q", id, AgentPRsPropose, AgentPRsOpen, p.AgentPRs))
	}
	switch p.AgentWorkspaces {
	case "", AgentWorkspacesPropose, AgentWorkspacesStart, AgentWorkspacesOff:
	default:
		errs = append(errs, fmt.Sprintf("project.%s: agent_workspaces must be %q, %q or %q, not %q", id, AgentWorkspacesPropose, AgentWorkspacesStart, AgentWorkspacesOff, p.AgentWorkspaces))
	}
	if p.MaxAgentWorkspaces != nil && *p.MaxAgentWorkspaces < 0 {
		errs = append(errs, fmt.Sprintf("project.%s: max_agent_workspaces must be 0 (no limit) or more, not %d", id, *p.MaxAgentWorkspaces))
	}
	switch p.Branching {
	case "", BranchingNew, BranchingPick, BranchingDirect:
	default:
		errs = append(errs, fmt.Sprintf("project.%s: branching must be %q, %q or %q, not %q", id, BranchingNew, BranchingPick, BranchingDirect, p.Branching))
	}
	if v := p.ArchiveLandedOrDefault(); v != ArchiveLandedNever && v != ArchiveLandedNow {
		if _, err := ParseAge(v); err != nil {
			errs = append(errs, fmt.Sprintf("project.%s: archive_landed must be %q, %q or an age like 7d or 36h, not %q", id, ArchiveLandedNever, ArchiveLandedNow, v))
		}
	}
	seen := map[string]bool{}
	for _, r := range p.Repo {
		if !ids.ValidSlug(r.Name) {
			errs = append(errs, fmt.Sprintf("project.%s: repo name %q invalid", id, r.Name))
		}
		if seen[r.Name] {
			errs = append(errs, fmt.Sprintf("project.%s: duplicate repo %q", id, r.Name))
		}
		seen[r.Name] = true
		if r.Path == "" {
			errs = append(errs, fmt.Sprintf("project.%s.repo.%s: path missing", id, r.Name))
		}
		// The branch name ends up in git arguments; one starting with
		// "-" would be read as an option.
		if b := r.DefaultBranch; b != "" && (strings.HasPrefix(b, "-") || strings.ContainsAny(b, " \t\n~^:?*[\\") || strings.Contains(b, "..")) {
			errs = append(errs, fmt.Sprintf("project.%s.repo.%s: default_branch %q is not a valid branch name", id, r.Name, b))
		}
	}
	switch p.Approvals {
	case "", "ask", "harness":
	default:
		errs = append(errs, fmt.Sprintf("project.%s: approvals must be ask or harness", id))
	}
	if p.Stop != "" && !slices.Contains(StopIDs, p.Stop) {
		errs = append(errs, fmt.Sprintf("project.%s: stop must be one of %s, not %q", id, strings.Join(StopIDs, ", "), p.Stop))
	}
	for i, pol := range p.Policy {
		switch pol.Action {
		case "allow", "deny", "ask":
		default:
			errs = append(errs, fmt.Sprintf("project.%s.policy[%d]: action must be allow|deny|ask", id, i))
		}
		for _, re := range []string{pol.Command, pol.Path} {
			if re == "" {
				continue
			}
			if _, err := regexp.Compile(re); err != nil {
				errs = append(errs, fmt.Sprintf("project.%s.policy[%d]: %v", id, i, err))
			}
		}
	}
	for _, m := range p.MCP {
		if m.Name == "" || (m.Type == "" && len(m.Command) == 0) || (m.Type != "" && m.URL == "") {
			errs = append(errs, fmt.Sprintf("project.%s: mcp %q incomplete", id, m.Name))
		}
	}
	return errs
}

// AppendProject appends a [project.<id>] block to the config file without
// touching existing content (comments survive).
func AppendProject(path, id string, p Project) error {
	if !ids.ValidProjectID(id) {
		return fmt.Errorf("invalid project id %q: lower-case letters, digits, - and _, no dots", id)
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "\n[project.%s]\n", id)
	fmt.Fprintf(&buf, "name    = %s\n", quote(p.Name))
	fmt.Fprintf(&buf, "harness = %s\n", quote(p.Harness))
	if p.Model != "" {
		fmt.Fprintf(&buf, "model   = %s\n", quote(p.Model))
	}
	if p.Mode != "" {
		fmt.Fprintf(&buf, "mode    = %s\n", quote(p.Mode))
	}
	if p.Effort != "" {
		fmt.Fprintf(&buf, "effort  = %s\n", quote(p.Effort))
	}
	if p.Stop != "" {
		fmt.Fprintf(&buf, "stop    = %s\n", quote(p.Stop))
	}
	if p.Approvals != "" {
		fmt.Fprintf(&buf, "approvals = %s\n", quote(p.Approvals))
	}
	if p.Branching != "" {
		fmt.Fprintf(&buf, "branching = %s\n", quote(p.Branching))
	}
	if p.CommitTrailer != nil && !*p.CommitTrailer {
		buf.WriteString("commit_trailer = false\n")
	}
	for _, r := range p.Repo {
		fmt.Fprintf(&buf, "\n%s\n", RepoBlock(id, r))
	}
	return Edit(path, func(cfg []byte) ([]byte, error) {
		if len(cfg) > 0 {
			existing, err := Parse(cfg)
			if err != nil {
				return nil, err
			}
			if _, ok := existing.Project[id]; ok {
				return nil, fmt.Errorf("project %q already exists in %s", id, path)
			}
		}
		return append(append([]byte{}, cfg...), buf.Bytes()...), nil
	})
}

// SetKey sets key = value in the table [table] of the config file at path,
// as a text edit so comments and layout survive (see SetKeyText). The
// result must still load.
func SetKey(path, table, key string, value any) error {
	return Edit(path, func(cfg []byte) ([]byte, error) { return SetKeyText(cfg, table, key, value) })
}

// fileMu serialises read-modify-write of config.toml within the process
// (project add, harness update).
var fileMu sync.Mutex

// lockFile holds the config file lock for a read-modify-write; call the
// returned function to release it.
func lockFile() func() {
	fileMu.Lock()
	return fileMu.Unlock
}

// writeFile replaces path atomically (temporary file and rename), so a
// crash or a concurrent reader never sees a half-written config. A
// symlinked config.toml (kept in a dotfiles repo) stays a link: the file
// it points to is replaced.
func writeFile(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	// Synced before the rename, and the folder after it: without it a power
	// loss can leave the renamed config.toml empty, and the daemon would
	// start without projects.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

func quote(s string) string {
	b, _ := toml.Marshal(map[string]string{"v": s})
	return strings.TrimSpace(strings.TrimPrefix(string(b), "v = "))
}
