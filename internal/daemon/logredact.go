package daemon

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/gethash/sulky/internal/forge"
)

// redactLog blanks what looks like a secret in one line of the daemon log
// before system.log hands it to a client: token shapes (Anthropic, OpenAI,
// GitHub, GitLab, Slack keys, Bearer and Authorization headers), a URL's
// user info and query values, and the values of slog attributes and JSON
// keys named for a key, token, secret or password.
//
// This is defense in depth, not a licence: the daemon must still never log
// a secret. The patterns are anchored on prefixes and on whole name
// segments so that ordinary words stay readable: disk-usage, task-runner,
// monkey=, keychain=, tokens=1500 (a count) pass unchanged.
func redactLog(s string) string {
	if s == "" {
		return s
	}
	for _, r := range redactTokens {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	// A URL's user info and query values go by forge.Redact, the rule API
	// results follow: ntfy's ?auth= names no key or token, and "auth" alone
	// cannot count as a secret name (auth=subscription is a harness's mode).
	s = redactURLs.ReplaceAllStringFunc(s, forge.Redact)
	s = replaceNamed(s, redactAttr, func(s string, m []int) (int, int, string) {
		// m: whole, prefix, name, value
		v := s[m[6]:m[7]]
		if v == redacted || v == `"`+redacted+`"` || v == urlRedacted {
			return 0, 0, ""
		}
		if strings.HasPrefix(v, `"`) {
			return m[6], m[7], `"` + redacted + `"`
		}
		return m[6], m[7], redacted
	})
	for _, re := range []*regexp.Regexp{redactJSON, redactJSONEscaped} {
		s = replaceNamed(s, re, func(s string, m []int) (int, int, string) {
			// m: whole, name, value (inside its quotes)
			if s[m[4]:m[5]] == redacted {
				return 0, 0, ""
			}
			return m[4], m[5], redacted
		})
	}
	return s
}

const redacted = "[redacted]"

// urlRedacted is forge.Redact's mark for a query value; a secret-named
// query parameter it already blanked (?token=***) stays as it is.
const urlRedacted = "***"

// redactTokens are shapes that are secrets wherever they appear. Each
// starts at a word boundary, so "disk-usage" or "task-runner" never
// match "sk-".
var redactTokens = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{10,}`), redacted},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`), redacted},
	{regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`), redacted},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`), redacted},
	{regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), redacted},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), redacted},
	// The credential ends before a quote or backslash, so a quoted slog
	// value keeps its closing quote.
	{regexp.MustCompile(`\bBearer\s+[^\s"\\]+`), "Bearer " + redacted},
	// The rest of the line: a Basic or custom scheme has no shape to
	// anchor on.
	{regexp.MustCompile(`(?i)\bAuthorization:\s*\S.*`), "Authorization: " + redacted},
}

// redactURLs finds a URL with a scheme; it ends before white space, a
// quote (Go quotes a URL in its errors) or a backslash (an escaped quote
// inside a quoted slog value).
var redactURLs = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9+.\-]*://[^\s"'<>\\]+`)

// redactArgs blanks what in an argv may be a secret, for results that show
// a configured command (an MCP server's): the value of a flag named for a
// secret (--token X, --api-key=X), and in every argument what redactLog
// finds (token shapes, NAME_TOKEN=X, URL credentials).
func redactArgs(argv []string) []string {
	if argv == nil {
		return nil
	}
	out := make([]string, len(argv))
	hideNext := false
	for i, a := range argv {
		switch name, _, hasValue := strings.Cut(a, "="); {
		case hideNext:
			out[i], hideNext = redacted, false
			continue
		case strings.HasPrefix(a, "-") && secretName(strings.TrimLeft(name, "-")):
			if !hasValue {
				out[i], hideNext = a, true
				continue
			}
			out[i] = name + "=" + redacted
			continue
		}
		out[i] = redactLog(a)
	}
	return out
}

// redactAttr finds slog's name=value and name="quoted value", also in a
// message or an environment dump (ANTHROPIC_API_KEY=…). Whether the name
// counts is secretName's call. Unquoted slog values never hold a space, a
// quote or "=".
var redactAttr = regexp.MustCompile(`(^|[^A-Za-z0-9_.\-])([A-Za-z][A-Za-z0-9_.\-]*)=("(?:[^"\\]|\\.)*"|[^\s"]+)`)

// redactJSON finds "name": "value"; redactJSONEscaped the same inside a
// quoted slog value, where JSON's quotes are escaped (\"name\":\"value\").
var (
	redactJSON        = regexp.MustCompile(`"([A-Za-z][A-Za-z0-9_.\-]*)"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	redactJSONEscaped = regexp.MustCompile(`\\"([A-Za-z][A-Za-z0-9_.\-]*)\\"\s*:\s*\\"((?:[^"\\]|\\[^"])*)\\"`)
)

// replaceNamed replaces, in each match of re whose name group (the last
// group but one) secretName accepts, the span repl returns (start == end:
// leave it). After a name that does not count the search goes on inside
// its value, so a message's "… token=x" is found too.
func replaceNamed(s string, re *regexp.Regexp, repl func(s string, m []int) (int, int, string)) string {
	var b strings.Builder
	changed := false
	last, pos := 0, 0
	for pos < len(s) {
		m := re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		n := len(m) - 4 // the name group's start index
		if !secretName(s[m[n]:m[n+1]]) {
			pos = m[n+1]
			continue
		}
		if start, end, r := repl(s, m); start != end {
			b.WriteString(s[last:start])
			b.WriteString(r)
			last = end
			changed = true
		}
		pos = m[1]
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// secretWords are the name segments that mark a secret. Plurals of key and
// token are left out on purpose: sulky logs token counts.
var secretWords = map[string]bool{
	"key": true, "apikey": true, "token": true, "secret": true, "secrets": true,
	"password": true, "passwords": true, "passwd": true, "passphrase": true,
}

// secretPrefixes qualify a run-together segment ending in key or token
// (apikey, accesstoken, privatekey); a bare suffix would take monkey,
// turkey or hockey.
var secretPrefixes = []string{"api", "access", "auth", "bearer", "client", "id", "private", "refresh", "secret", "session", "signing"}

// secretName reports whether an attribute or JSON key names a secret: one
// of its segments (split at . _ - and camelCase) is key, token, secret,
// password or a qualified run-together form of one.
func secretName(name string) bool {
	for _, seg := range nameSegments(name) {
		if secretWords[seg] {
			return true
		}
		if strings.HasSuffix(seg, "secret") || strings.HasSuffix(seg, "password") {
			return true
		}
		for _, suf := range []string{"key", "token"} {
			if p, ok := strings.CutSuffix(seg, suf); ok {
				for _, q := range secretPrefixes {
					if p == q {
						return true
					}
				}
			}
		}
	}
	return false
}

// nameSegments splits a name at non-letters and digits and at camelCase
// boundaries (apiKey → api key, APIKey → api key), lower-cased.
func nameSegments(name string) []string {
	var segs []string
	rs := []rune(name)
	start := -1
	flush := func(end int) {
		if start >= 0 && end > start {
			segs = append(segs, strings.ToLower(string(rs[start:end])))
		}
		start = -1
	}
	for i, r := range rs {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush(i)
			continue
		}
		if start >= 0 && unicode.IsUpper(r) {
			prev := rs[i-1]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush(i)
			}
		}
		if start < 0 {
			start = i
		}
	}
	flush(len(rs))
	return segs
}
