// Package harness builds the launch environment and metadata for a harness.
package harness

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/gethash/sulky/internal/config"
)

// baseVars are passed through from the daemon's environment (whitelist, §9).
var baseVars = []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "LANG", "TMPDIR", "TERM", "SSH_AUTH_SOCK", "__CF_USER_TEXT_ENCODING"}

// secretVars must never leak into a subscription session.
var secretVars = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}

// BuildEnv returns the explicit environment for a shim/harness and warnings.
// environ is the daemon's environment (os.Environ()).
func BuildEnv(h config.Harness, environ []string, extra map[string]string) (env []string, warnings []string) {
	src := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			src[k] = v
		}
	}
	out := map[string]string{}
	for _, k := range baseVars {
		if v, ok := src[k]; ok {
			out[k] = v
		}
	}
	for k, v := range src {
		if strings.HasPrefix(k, "LC_") {
			out[k] = v
		}
	}
	for k, v := range h.Env {
		out[k] = os.Expand(v, func(name string) string {
			// A subscription session must not get a key under another name
			// ({ X = "$ANTHROPIC_API_KEY" }): what looks like a secret
			// expands to nothing there.
			if h.Auth == "subscription" && SecretName(name) {
				warnings = append(warnings, fmt.Sprintf("harness env %s refers to $%s although auth=subscription – left empty", k, name))
				return ""
			}
			return src[name]
		})
	}
	for k, v := range extra {
		out[k] = v
	}
	if h.Auth == "subscription" {
		secrets := secretVars
		if h.KeyEnv != "" && !slices.Contains(secrets, h.KeyEnv) {
			secrets = append(slices.Clip(secrets), h.KeyEnv) // OPENAI_API_KEY for Codex
		}
		for _, k := range secrets {
			if _, ok := src[k]; ok {
				warnings = append(warnings, k+" is set in the daemon environment but auth=subscription – not passed to the harness (would bill the API silently)")
			}
			if _, ok := h.Env[k]; ok {
				warnings = append(warnings, k+" configured in harness env although auth=subscription – removed")
			}
			delete(out, k)
		}
	}
	for k, v := range out {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	return env, warnings
}

// SecretName reports whether an environment variable's name looks like it
// holds a secret: Anthropic's variables, *_KEY, *_TOKEN, *_SECRET,
// *_PASSWORD.
func SecretName(name string) bool {
	n := strings.ToUpper(name)
	if strings.HasPrefix(n, "ANTHROPIC_") || slices.Contains(secretVars, n) {
		return true
	}
	for _, suf := range []string{"_KEY", "_TOKEN", "_SECRET", "_PASSWORD"} {
		if strings.HasSuffix(n, suf) {
			return true
		}
	}
	return false
}

var pinnedRe = regexp.MustCompile(`^(@?[^@\s]+)@(\d[^\s]*)$`)

// PinnedPackage extracts "name", "version" from an npx-style command, e.g.
// ["npx","-y","@agentclientprotocol/claude-agent-acp@0.117.0"].
func PinnedPackage(cmd []string) (name, version string) {
	for _, a := range cmd {
		if m := pinnedRe.FindStringSubmatch(a); m != nil {
			return m[1], m[2]
		}
	}
	return "", ""
}

// AgentLabel names a harness's agent in an Assisted-by trailer: the one
// sulky's commits add and the one its git hooks add to the agent's own.
//
// The label is the harness's agent_label (built in, or inherited by a
// harness that runs a built-in adapter), else its name.
func AgentLabel(harnessName string, h config.Harness) string {
	if h.AgentLabel != "" {
		return h.AgentLabel
	}
	return harnessName
}

// AssistedBy is the value of the Assisted-by trailer for an agent and its
// model as the agent names it: "Claude haiku", or the agent alone.
func AssistedBy(harnessName string, h config.Harness, modelName string) string {
	return strings.TrimSpace(AgentLabel(harnessName, h) + " " + modelName)
}

// ResumeHint fills the harness's resume template ({cwd}, {id}).
func ResumeHint(h config.Harness, cwd, acpSessionID string) string {
	if acpSessionID == "" || h.Resume == "" {
		return ""
	}
	return strings.NewReplacer("{cwd}", ShellQuote(cwd), "{id}", acpSessionID).Replace(h.Resume)
}

// ResumeProgram is the program the resume command runs: the first word of
// its last "&&" step ("codex" for "cd {cwd} && codex resume {id}"), ""
// without a template.
func ResumeProgram(h config.Harness) string {
	steps := strings.Split(h.Resume, "&&")
	f := strings.Fields(steps[len(steps)-1])
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// ShellQuote quotes s for a shell: unchanged when it holds no special character, else single-quoted.
func ShellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"$`\\!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
