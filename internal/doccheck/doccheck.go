// Package doccheck checks the repository's Markdown: every relative link
// names a file that exists and every #anchor a heading it has. The docs are
// split over many files, so a moved section would otherwise leave dead
// links behind without anyone noticing.
package doccheck

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// A Link is one relative link found in a Markdown file.
type Link struct {
	File   string // the Markdown file, relative to the root
	Line   int
	Target string // as written
}

var (
	fence      = regexp.MustCompile("^\\s*(```|~~~)")
	codeSpan   = regexp.MustCompile("`+[^`]*`+")
	inlineLink = regexp.MustCompile(`!?\[(?:[^\[\]]|\[[^\]]*\])*\]\(\s*(<[^>]*>|[^)\s]+)(?:\s+"[^"]*")?\s*\)`)
	heading    = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	htmlAnchor = regexp.MustCompile(`<a\s+(?:name|id)="([^"]+)"`)
	htmlTag    = regexp.MustCompile(`<[^>]+>`)
	linkText   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

// Links returns the relative links of a Markdown text: links in code blocks
// and code spans, and links with a scheme (https:, mailto:, …) are left out.
func Links(file, text string) []Link {
	var out []Link
	inFence := false
	for i, line := range strings.Split(text, "\n") {
		if fence.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		line = codeSpan.ReplaceAllString(line, "")
		for _, m := range inlineLink.FindAllStringSubmatch(line, -1) {
			target := strings.TrimSuffix(strings.TrimPrefix(m[1], "<"), ">")
			if hasScheme(target) {
				continue
			}
			out = append(out, Link{File: file, Line: i + 1, Target: target})
		}
	}
	return out
}

func hasScheme(target string) bool {
	i := strings.Index(target, ":")
	if i <= 0 {
		return false
	}
	for _, r := range target[:i] {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// Anchors returns the anchors GitHub gives a Markdown text: one per heading
// (repeated ones numbered -1, -2, …) and every <a name> or <a id>.
func Anchors(text string) map[string]bool {
	anchors := map[string]bool{}
	seen := map[string]int{}
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if fence.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range htmlAnchor.FindAllStringSubmatch(line, -1) {
			anchors[m[1]] = true
		}
		m := heading.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		slug := Slug(m[2])
		if n := seen[slug]; n > 0 {
			anchors[slug+"-"+strconv.Itoa(n)] = true
		} else {
			anchors[slug] = true
		}
		seen[slug]++
	}
	return anchors
}

// Slug turns a heading's text into its anchor the way GitHub does: link
// text instead of links, no markup, lower case, letters, digits, '-' and
// '_' kept, spaces turned into '-'.
func Slug(text string) string {
	text = linkText.ReplaceAllString(text, "$1")
	// HTML is dropped, but not inside code spans: `<id>` is text there.
	parts := strings.Split(text, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = htmlTag.ReplaceAllString(parts[i], "")
	}
	text = strings.Join(parts, "")
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Check reads the Markdown files (paths relative to root, with '/') and
// returns one problem per link that names a missing file or anchor.
func Check(root string, files []string) ([]string, error) {
	texts := map[string]string{}
	read := func(rel string) (string, error) {
		if t, ok := texts[rel]; ok {
			return t, nil
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		texts[rel] = string(b)
		return texts[rel], nil
	}
	var problems []string
	for _, f := range files {
		text, err := read(f)
		if err != nil {
			return nil, err
		}
		for _, l := range Links(f, text) {
			target, anchor, _ := strings.Cut(l.Target, "#")
			rel := f
			if target != "" {
				rel = path.Clean(path.Join(path.Dir(f), target))
				if strings.HasPrefix(rel, "../") || rel == ".." {
					problems = append(problems, fmt.Sprintf("%s:%d: %s leaves the repository", l.File, l.Line, l.Target))
					continue
				}
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
					problems = append(problems, fmt.Sprintf("%s:%d: %s does not exist", l.File, l.Line, l.Target))
					continue
				}
			}
			if anchor == "" || !strings.HasSuffix(rel, ".md") {
				continue
			}
			t, err := read(rel)
			if err != nil {
				return nil, err
			}
			if !Anchors(t)[anchor] {
				problems = append(problems, fmt.Sprintf("%s:%d: %s has no heading #%s", l.File, l.Line, rel, anchor))
			}
		}
	}
	return problems, nil
}
