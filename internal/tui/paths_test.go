package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The trail's paths are worded against a fixed home in every test, so what
// a test sees does not depend on who runs it.
func init() { userHome = func() string { return "/Users/dev" } }

func TestShortPath(t *testing.T) {
	c := pathCtx{root: "/Users/dev/.sulky/ws/shop/round-tax", home: "/Users/dev"}
	for in, want := range map[string]string{
		"/Users/dev/.sulky/ws/shop/round-tax/src/cart/tax.ts": "src/cart/tax.ts",
		"/Users/dev/.sulky/ws/shop/round-tax":                 ".",
		"/Users/dev/.sulky/ws/shop/round-taxes/a.ts":          "~/.sulky/ws/shop/round-taxes/a.ts",
		"/Users/dev/.claude/projects/x/memory/a.md":           "~/.claude/projects/x/memory/a.md",
		"/Users/dev":                         "~",
		"/private/tmp/claude-501/scratchpad": "/tmp/claude-501/scratchpad",
		"/private/var/folders/x":             "/var/folders/x",
		"/private/etc/hosts":                 "/private/etc/hosts",
		"/opt/homebrew/bin/go":               "/opt/homebrew/bin/go",
		"src/cart/tax.ts":                    "src/cart/tax.ts",
	} {
		if got := c.short(in); got != want {
			t.Errorf("short(%q) = %q, want %q", in, got, want)
		}
	}
	// A root under /private/tmp matches the path in either form; a root
	// named from home ("~/…") matches the absolute path.
	tmp := pathCtx{root: "/private/tmp/ws"}
	if got := tmp.short("/tmp/ws/a/b.go"); got != "a/b.go" {
		t.Errorf("root under /private/tmp: %q", got)
	}
	tilde := pathCtx{root: "~/.sulky/ws/shop/round-tax", home: "/Users/dev"}
	if got := tilde.short("/Users/dev/.sulky/ws/shop/round-tax/a.go"); got != "a.go" {
		t.Errorf("root from home: %q", got)
	}
}

func TestShortPathsInALine(t *testing.T) {
	c := pathCtx{root: "/Users/dev/ws", home: "/Users/dev"}
	for in, want := range map[string]string{
		"Read /Users/dev/ws/docs/MAP.md":                         "Read docs/MAP.md",
		"Ran cat /Users/dev/.claude/x.md | head":                 "Ran cat ~/.claude/x.md | head",
		`Grep "lineTax" in /Users/dev/ws/src`:                    `Grep "lineTax" in src`,
		"Fetch https://example.org/Users/dev/ws/a":               "Fetch https://example.org/Users/dev/ws/a",
		"Ran diff /private/tmp/a /Users/dev/ws/b":                "Ran diff /tmp/a b",
		"Ran go test --coverprofile=/Users/dev/ws/c.out ./...":   "Ran go test --coverprofile=c.out ./...",
		"Edit /Users/dev/ws/macos/SulkyTests/Layout.swift +4 −1": "Edit macos/SulkyTests/Layout.swift +4 −1",
	} {
		if got := c.shortPaths(in); got != want {
			t.Errorf("shortPaths(%q) = %q, want %q", in, got, want)
		}
	}
}

// A leading `cd <dir> &&` leaves the line and comes back as the dir for "in <dir>": the
// folder the daemon read wins, a dir of the title's is worded short.
func TestCallLineCd(t *testing.T) {
	c := pathCtx{root: "/Users/dev/ws", home: "/Users/dev"}
	cases := []struct{ title, cwd, text, in string }{
		{"Ran cd /private/tmp/claude-501/scratchpad/bisect && git checkout -q bd2ed5e2", "", "Ran git checkout -q bd2ed5e2", "/tmp/claude-501/scratchpad/bisect"},
		{"cd web && npm test", "web", "npm test", "web"},
		{`Ran cd "/Users/dev/ws/my dir" && ls`, "", "Ran ls", "my dir"},
		{"Ran cd /Users/dev/ws/web && npm test", "/Users/dev/ws/web", "Ran npm test", "web"},
		{"Ran npm test", "web", "Ran npm test", ""},
		{"Ran cd web", "", "Ran cd web", ""},
	}
	for _, tc := range cases {
		text, in := c.callLine(tc.title, tc.cwd)
		if text != tc.text || in != tc.in {
			t.Errorf("callLine(%q, %q) = %q, %q; want %q, %q", tc.title, tc.cwd, text, in, tc.text, tc.in)
		}
	}
}

// A path too long for its line is cut in the middle: its first segment and
// its last two stay whole, as few segments as possible go.
func TestCutPath(t *testing.T) {
	p := "~/.claude/projects/-Users-dev-Development-sulky/memory/sulky-foreground-runs.md"
	if got, want := cutPath(p, 60), "~/.claude/projects/…/memory/sulky-foreground-runs.md"; got != want {
		t.Errorf("cutPath = %q, want %q", got, want)
	}
	if got := cutPath(p, len(p)); got != p {
		t.Errorf("a path that fits was cut: %q", got)
	}
	// Narrower than anything it can drop: the first and the last two stay.
	if got, want := cutPath(p, 10), "~/…/memory/sulky-foreground-runs.md"; got != want {
		t.Errorf("cutPath narrow = %q, want %q", got, want)
	}
	if got, want := cutPath("/Users/dev/a/b/c/d.go", 16), "/Users/…/c/d.go"; got != want {
		t.Errorf("absolute: %q, want %q", got, want)
	}
	if got := cutPath("a/b/c.go", 3); got != "a/b/c.go" {
		t.Errorf("nothing to drop, yet cut: %q", got)
	}
	line := "Read ~/.sulky/worktrees/app-sulky/hallo/sulky/docs/MAP.md and ~/x/y"
	got := fitPaths(line, 52)
	if ansi.StringWidth(got) > 52 || got != "Read ~/.sulky/…/hallo/sulky/docs/MAP.md and ~/x/y" {
		t.Errorf("fitPaths = %q (%d cells)", got, ansi.StringWidth(got))
	}
}
