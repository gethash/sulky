package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const referencePath = "../../docs/reference/cli.md"

// TestCLIReference keeps docs/reference/cli.md in step with the command
// tree: -update rewrites it, otherwise a difference fails.
func TestCLIReference(t *testing.T) {
	t.Setenv("SULKY_THEME", "") // the --theme default comes from it
	got := renderReference(newRoot())
	if *update {
		if err := os.MkdirAll(filepath.Dir(referencePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(referencePath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(referencePath)
	if err != nil {
		t.Fatalf("%v (run go test ./cmd/sulky -run TestCLIReference -update)", err)
	}
	if got != string(want) {
		t.Errorf("docs/reference/cli.md is out of date: run go test ./cmd/sulky -run TestCLIReference -update and review the diff:\n%s",
			lineDiff(string(want), got))
	}
}

// TestCLILint holds the help texts to one style: short descriptions are
// verb phrases without flags, every flag says what it is, and every example
// runs as written.
func TestCLILint(t *testing.T) {
	root := newRoot()
	for _, c := range visible(root) {
		path := c.CommandPath()
		if c != root && c.Parent() == root && c.GroupID == "" {
			t.Errorf("%s: no group (GroupID) in sulky --help", path)
		}
		if c.Args == nil {
			t.Errorf("%s: no Args: extra words would pass unnoticed (cobra.NoArgs, ExactArgs, …)", path)
		}
		short := c.Short
		switch {
		case short == "":
			t.Errorf("%s: no Short", path)
		case utf8.RuneCountInString(short) > 60:
			t.Errorf("%s: Short has %d characters (at most 60; the rest goes into Long): %q", path, utf8.RuneCountInString(short), short)
		case strings.Contains(short, "--"):
			t.Errorf("%s: Short names a flag (say it in Long): %q", path, short)
		case strings.HasSuffix(short, "."):
			t.Errorf("%s: Short ends with a period: %q", path, short)
		case !unicode.IsUpper([]rune(short)[0]):
			t.Errorf("%s: Short starts in lower case: %q", path, short)
		}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Hidden {
				return
			}
			if f.Name == "yes" && f.Shorthand != "y" {
				t.Errorf("%s --yes: without -y (use yesFlag)", path)
			}
			u := strings.TrimSpace(f.Usage)
			switch {
			case u == "" || strings.EqualFold(strings.Trim(u, "."), f.Name):
				t.Errorf("%s --%s: the description only repeats the name: %q", path, f.Name, f.Usage)
			case unicode.IsUpper([]rune(u)[0]):
				t.Errorf("%s --%s: the description starts in upper case: %q", path, f.Name, f.Usage)
			case f.Value.Type() == "bool" && strings.Contains(u, "`"):
				// pflag takes a back-quoted word as the value's name, which a
				// switch does not have.
				t.Errorf("%s --%s: a switch's description has a back quote: %q", path, f.Name, f.Usage)
			}
		})
		for _, ex := range strings.Split(c.Example, "\n") {
			ex = strings.TrimSpace(ex)
			if ex == "" || strings.HasPrefix(ex, "#") {
				continue
			}
			if err := checkExample(ex); err != nil {
				t.Errorf("%s: example %q: %v", path, ex, err)
			}
		}
	}
}

// checkExample parses an example against a fresh command tree: the
// command must exist and take these flags and arguments.
func checkExample(line string) error {
	words, err := shellWords(line)
	if err != nil {
		return err
	}
	if len(words) == 0 || words[0] != "sulky" {
		return fmt.Errorf("does not start with sulky")
	}
	root := newRoot()
	c, rest, err := root.Find(words[1:])
	if err != nil {
		return err
	}
	if c.Hidden || !c.Runnable() || isGroup(c) {
		return fmt.Errorf("%s does not run", c.CommandPath())
	}
	if err := c.ParseFlags(rest); err != nil {
		return err
	}
	return c.ValidateArgs(c.Flags().Args())
}

// shellWords splits like a POSIX shell, for the quoting examples use.
func shellWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// visible is c and every command under it that --help shows, depth first.
func visible(c *cobra.Command) []*cobra.Command {
	out := []*cobra.Command{c}
	for _, sub := range c.Commands() {
		if sub.Hidden {
			continue
		}
		out = append(out, visible(sub)...)
	}
	return out
}

func renderReference(root *cobra.Command) string {
	var b strings.Builder
	b.WriteString("# sulky CLI reference\n\n")
	b.WriteString("Generated from the command tree by `go test ./cmd/sulky -run TestCLIReference -update`; do not edit.\n\n")
	writeLong(&b, root.Long)
	b.WriteString("Every command takes `-h`, `--help`. `sulky --version` prints the version, " +
		"`sulky completion bash|zsh|fish|powershell` a shell completion script.\n\n")
	if flags := flagLines(root.PersistentFlags()); len(flags) > 0 {
		fmt.Fprintf(&b, "Global flags:\n\n%s\n\n", strings.Join(flags, "\n"))
	}
	for _, g := range root.Groups() {
		title := strings.TrimSuffix(g.Title, ":")
		fmt.Fprintf(&b, "## %s\n\n", title)
		var top []*cobra.Command
		for _, c := range root.Commands() {
			if !c.Hidden && c.GroupID == g.ID {
				top = append(top, c)
			}
		}
		for _, c := range top {
			fmt.Fprintf(&b, "- [`%s`](#%s): %s\n", c.CommandPath(), anchor(c), mdText(c.Short))
		}
		b.WriteString("\n")
		for _, c := range top {
			for _, sub := range visible(c) {
				renderCommand(&b, sub)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func renderCommand(b *strings.Builder, c *cobra.Command) {
	fmt.Fprintf(b, "### %s\n\n%s\n\n", c.CommandPath(), mdText(c.Short))
	if c.Runnable() && !isGroup(c) {
		fmt.Fprintf(b, "```\n%s\n```\n\n", c.UseLine())
	}
	writeLong(b, c.Long)
	if len(c.Aliases) > 0 {
		names := []string{"`" + c.Name() + "`"}
		for _, a := range c.Aliases {
			names = append(names, "`"+a+"`")
		}
		fmt.Fprintf(b, "Also called %s.\n\n", strings.Join(names[1:], ", "))
	}
	var subs []*cobra.Command
	for _, s := range c.Commands() {
		if !s.Hidden {
			subs = append(subs, s)
		}
	}
	if len(subs) > 0 {
		b.WriteString("Commands:\n\n")
		for _, s := range subs {
			fmt.Fprintf(b, "- [`%s`](#%s): %s\n", s.CommandPath(), anchor(s), mdText(s.Short))
		}
		b.WriteString("\n")
	}
	if c.Example != "" {
		var lines []string
		for _, l := range strings.Split(c.Example, "\n") {
			lines = append(lines, strings.TrimPrefix(l, "  "))
		}
		fmt.Fprintf(b, "Examples:\n\n```\n%s\n```\n\n", strings.Join(lines, "\n"))
	}
	if flags := flagLines(c.LocalFlags()); len(flags) > 0 {
		fmt.Fprintf(b, "Flags:\n\n%s\n\n", strings.Join(flags, "\n"))
	}
}

// flagLines renders fs's visible flags as Markdown list items, the way
// --help shows them.
func flagLines(fs *pflag.FlagSet) []string {
	var flags []string
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		name, usage := pflag.UnquoteUsage(f)
		head := "`--" + f.Name
		if f.Shorthand != "" && f.ShorthandDeprecated == "" {
			head = "`-" + f.Shorthand + "`, " + head
		}
		if name != "" {
			head += " " + name
		}
		head += "`"
		if d := flagDefault(f); d != "" {
			usage += " (default " + d + ")"
		}
		flags = append(flags, "- "+head+": "+mdText(usage))
	})
	return flags
}

// flagDefault is the default --help shows, or "" where it shows none.
func flagDefault(f *pflag.Flag) string {
	switch f.DefValue {
	case "", "false", "0", "[]", "0s":
		return ""
	}
	if f.Value.Type() == "string" {
		return fmt.Sprintf("%q", f.DefValue)
	}
	return f.DefValue
}

// anchor is the id GitHub gives the command's heading.
func anchor(c *cobra.Command) string {
	return strings.ReplaceAll(c.CommandPath(), " ", "-")
}

// writeLong writes a Long text as Markdown: each paragraph on one line, a
// paragraph indented by two spaces as a code block.
func writeLong(b *strings.Builder, long string) {
	if long == "" {
		return
	}
	for _, p := range strings.Split(long, "\n\n") {
		if strings.HasPrefix(p, "  ") {
			var lines []string
			for _, l := range strings.Split(p, "\n") {
				lines = append(lines, strings.TrimPrefix(l, "  "))
			}
			fmt.Fprintf(b, "```\n%s\n```\n\n", strings.Join(lines, "\n"))
			continue
		}
		fmt.Fprintf(b, "%s\n\n", mdText(strings.Join(strings.Fields(p), " ")))
	}
}

// mdText escapes what Markdown would take for markup, outside code spans.
func mdText(s string) string {
	var b strings.Builder
	code := false
	for _, r := range s {
		switch {
		case r == '`':
			code = !code
			b.WriteRune(r)
		case code:
			b.WriteRune(r)
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '*' || r == '_' || r == '[':
			b.WriteRune('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
