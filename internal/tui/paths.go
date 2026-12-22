package tui

import (
	"os"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Paths in the trail (a call's line, an open command's facts, a subagent's
// task) are worded for reading, as the app's PathDisplay words them: an
// absolute path in the workspace is relative to its root, one under home
// starts with "~/", and macOS's /private before /tmp and /var goes. A path
// too long for its line is cut in the middle, keeping its last two
// segments whole. A command that starts with `cd <dir> &&` drops it from
// the line and says "in <dir>" after it. y, an open command's $ lines and
// the pager keep the full text: only the line changes.

// pathCtx is what a path is worded against: the workspace's root (the
// session's working directory) and the home directory ("" each: not used).
type pathCtx struct {
	root, home string
}

// userHome is the home directory paths are worded against; tests set it so
// the output does not depend on who runs them.
var userHome = func() string {
	h, _ := os.UserHomeDir()
	return h
}

// unprivate drops macOS's /private before /tmp and /var: both are links to
// it, so a harness may name either form.
func unprivate(p string) string {
	for _, d := range []string{"/private/tmp", "/private/var"} {
		if p == d || strings.HasPrefix(p, d+"/") {
			return p[len("/private"):]
		}
	}
	return p
}

// under reports p's part below dir ("" with ok for dir itself).
func under(p, dir string) (string, bool) {
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		return "", false
	}
	if p == dir {
		return "", true
	}
	rest, ok := strings.CutPrefix(p, dir+"/")
	return rest, ok
}

// short words one absolute path: relative to the root inside it ("." for
// the root itself), "~/…" under home, else without /private. Anything else
// comes back as it is.
func (c pathCtx) short(p string) string {
	if !strings.HasPrefix(p, "/") {
		return p
	}
	p = unprivate(p)
	root := c.root
	if r, ok := strings.CutPrefix(root, "~/"); ok && c.home != "" {
		root = strings.TrimSuffix(c.home, "/") + "/" + r // a folder the daemon names from home
	}
	if rest, ok := under(p, unprivate(root)); ok && root != "/" {
		if rest == "" {
			return "."
		}
		return rest
	}
	if rest, ok := under(p, unprivate(c.home)); ok && c.home != "/" {
		if rest == "" {
			return "~"
		}
		return "~/" + rest
	}
	return p
}

// absPath finds the absolute paths of a line: a "/" at the start or after a
// space, a quote, "=" or an opening bracket, up to the next space, quote or
// shell operator. A URL's "//" follows a ":" and is left alone.
var absPath = regexp.MustCompile(`(?:^|[\s"'=(\[])(/[^\s"'()\[\]<>|;&,` + "`" + `]*)`)

// shortPaths words every absolute path of a line (short).
func (c pathCtx) shortPaths(text string) string {
	if c.root == "" && c.home == "" && !strings.Contains(text, "/private/") {
		return text
	}
	idx := absPath.FindAllStringSubmatchIndex(text, -1)
	if idx == nil {
		return text
	}
	var b strings.Builder
	at := 0
	for _, m := range idx {
		b.WriteString(text[at:m[2]])
		b.WriteString(c.short(text[m[2]:m[3]]))
		at = m[3]
	}
	b.WriteString(text[at:])
	return b.String()
}

// cdLead is a call title's leading `cd <dir> &&`, after the verb a harness
// may put first ("Ran cd web && npm test").
var cdLead = regexp.MustCompile(`^((?:[A-Z][a-z]* )?)cd\s+(?:"([^"]+)"|'([^']+)'|([^\s;&|"']+))\s*&&\s*`)

// splitCdTitle takes a leading `cd <dir> &&` off a call's title: the title
// without it and the dir; ok false when the title has none (or nothing
// after it).
func splitCdTitle(title string) (rest, dir string, ok bool) {
	m := cdLead.FindStringSubmatch(title)
	if m == nil || len(title) == len(m[0]) {
		return title, "", false
	}
	return m[1] + title[len(m[0]):], m[2] + m[3] + m[4], true
}

// callLine words a call's title for its line: the paths short, a leading
// `cd <dir> &&` dropped and its dir returned, short, for the dim "in <dir>"
// after it ("" none). cwd is the folder the daemon read for the call
// (Entry.Cwd), which wins over the title's.
func (c pathCtx) callLine(title, cwd string) (text, in string) {
	rest, dir, ok := splitCdTitle(title)
	if !ok {
		return c.shortPaths(title), ""
	}
	if cwd != "" {
		dir = cwd
	}
	return c.shortPaths(rest), c.shortDir(dir)
}

// shortDir words a folder as short does, also one relative to the root.
func (c pathCtx) shortDir(dir string) string {
	return strings.TrimSuffix(c.short(dir), "/")
}

// fitPaths cuts the paths of a line in the middle, the longest first, until
// it fits w cells or no path can give more. A line still too long is the
// caller's to cut at its end.
func fitPaths(text string, w int) string {
	for ansi.StringWidth(text) > w {
		// The longest path with a segment to spare.
		best, bestW := -1, 0
		fields := strings.Split(text, " ")
		for i, f := range fields {
			if fw := ansi.StringWidth(f); fw > bestW && cuttable(f) {
				best, bestW = i, fw
			}
		}
		if best < 0 {
			return text
		}
		over := ansi.StringWidth(text) - w
		cut := cutPath(fields[best], max(1, bestW-over))
		if cut == fields[best] {
			return text
		}
		fields[best] = cut
		text = strings.Join(fields, " ")
	}
	return text
}

// cuttable reports whether a path has a segment left to drop between its
// first and its last two.
func cuttable(p string) bool {
	segs := pathSegments(p)
	lo, hi := pathKeep(segs)
	for i := lo; i < hi; i++ {
		if segs[i] != "…" {
			return true
		}
	}
	return false
}

// pathSegments splits a path at "/"; a token with no "/" is none.
func pathSegments(p string) []string {
	if !strings.Contains(p, "/") {
		return nil
	}
	return strings.Split(p, "/")
}

// pathKeep is the range of segments a cut may drop: never the first (two
// for an absolute path, whose first is empty) nor the last two.
func pathKeep(segs []string) (lo, hi int) {
	lo = 1
	if len(segs) > 0 && segs[0] == "" {
		lo = 2
	}
	return lo, len(segs) - 2
}

// cutPath cuts a path in the middle to at most w cells: segments between
// its first and its last two give way to one "…", the longest first and
// then its longer neighbour, so as few as possible go. A path that cannot
// get that short keeps its first and last two segments.
func cutPath(p string, w int) string {
	segs := pathSegments(p)
	lo, hi := pathKeep(segs)
	if hi <= lo || ansi.StringWidth(p) <= w {
		return p
	}
	// Segments an earlier cut left as "…" are taken again with their
	// neighbours, so a path never carries two.
	a, b := -1, -1
	for i := lo; i < hi; i++ {
		if segs[i] == "…" {
			if a < 0 {
				a = i
			}
			b = i + 1
		}
	}
	if a < 0 {
		a = lo
		for i := lo; i < hi; i++ {
			if len(segs[i]) >= len(segs[a]) {
				a = i
			}
		}
		b = a + 1
	}
	join := func() string {
		return strings.Join(append(append(append([]string{}, segs[:a]...), "…"), segs[b:]...), "/")
	}
	for {
		s := join()
		if ansi.StringWidth(s) <= w {
			return s
		}
		left, right := a > lo, b < hi
		switch {
		case left && right && len(segs[a-1]) > len(segs[b]):
			a--
		case right:
			b++
		case left:
			a--
		default:
			return s
		}
	}
}
