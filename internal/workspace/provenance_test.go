package workspace

import (
	"reflect"
	"strings"
	"testing"
)

// parseHunkHeader reads the "@@ -a,b +c,d @@" line of a patch: where each
// side starts and how many lines it holds, the count left out for a single
// line.
func TestParseHunkHeader(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line                                   string
		oldStart, oldLines, newStart, newLines int
		ok                                     bool
	}{
		// the shapes git writes, with and without a context function
		{"@@ -1,2 +1,3 @@ func", 1, 2, 1, 3, true},
		{"@@ -3,2 +3,4 @@ static void f(void)", 3, 2, 3, 4, true},
		{"@@ -1234,7 +1234,9 @@", 1234, 7, 1234, 9, true},
		// counts omitted: one line on each side
		{"@@ -3 +3 @@", 3, 1, 3, 1, true},
		{"@@ -20 +22 @@ context", 20, 1, 22, 1, true},
		// zero counts: a pure insertion or deletion
		{"@@ -0,0 +1,2 @@", 0, 0, 1, 2, true},
		{"@@ -10,0 +12,2 @@", 10, 0, 12, 2, true},
		{"@@ -1,3 +0,0 @@", 1, 3, 0, 0, true},
		// malformed: not a hunk header, or numbers that are not numbers
		{"", 0, 0, 0, 0, false},
		{"@@ -1 @@", 0, 0, 0, 0, false},
		{"@@ -a,b +c,d @@", 0, 0, 0, 0, false},
		{"@@ -1 +x @@", 0, 0, 0, 0, false},
		{"@@ +1 -1 @@", 0, 0, 0, 0, false}, // the sides the wrong way round
		{"@@ -1 @@ x", 0, 0, 0, 0, false},  // the new side missing
		{"@@ -1, +2 @@", 0, 0, 0, 0, false},
		{"@@ -1 +2, @@", 0, 0, 0, 0, false},
		{"@@ -1,2,3 +3,4 @@", 0, 0, 0, 0, false},
	} {
		got, ok := parseHunkHeader(c.line)
		if ok != c.ok {
			t.Errorf("parseHunkHeader(%q) ok = %v, want %v", c.line, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if got.OldStart != c.oldStart || got.OldLines != c.oldLines || got.NewStart != c.newStart || got.NewLines != c.newLines {
			t.Errorf("parseHunkHeader(%q) = -%d,%d +%d,%d, want -%d,%d +%d,%d",
				c.line, got.OldStart, got.OldLines, got.NewStart, got.NewLines,
				c.oldStart, c.oldLines, c.newStart, c.newLines)
		}
	}
}

// blameLines maps the final line number of each line of a file to the commit
// that last wrote it, from `git blame --porcelain`. Git writes a header line
// per line ("<sha> <orig> <final> [<count>]"); the count only says how long a
// run of lines from one commit is, every line still gets its own header, so
// each line maps on its own.
func TestBlameLines(t *testing.T) {
	t.Parallel()
	sha1 := "8f90cbd0cfd2306b3f2bbfb61156492201f04db3"
	sha2 := "ea6a4190dceb56d2fa0b04f7af114aae98f6c592"
	// A file whose lines 2-3 come from sha2 and 4-5 from sha1 again, as git
	// writes it: a header per line, the run's length on its first header.
	porcelain := strings.Join([]string{
		sha1 + " 1 1 1",
		"author t",
		"author-mail <t@t>",
		"author-time 1700000000",
		"author-tz +0000",
		"committer t",
		"committer-mail <t@t>",
		"committer-time 1700000000",
		"committer-tz +0000",
		"summary base",
		"filename f.txt",
		"\ta",
		sha2 + " 2 2 2",
		"author t",
		"author-mail <t@t>",
		"author-time 1700000001",
		"author-tz +0000",
		"committer t",
		"committer-mail <t@t>",
		"committer-time 1700000001",
		"committer-tz +0000",
		"summary turn",
		"previous " + sha1 + " f.txt",
		"filename f.txt",
		"\tX",
		sha2 + " 3 3",
		"\tY",
		sha1 + " 4 4 2",
		"\td",
		sha1 + " 5 5",
		"\te",
	}, "\n")
	want := map[int]string{1: sha1, 2: sha2, 3: sha2, 4: sha1, 5: sha1}
	if got := blameLines(porcelain); !reflect.DeepEqual(got, want) {
		t.Errorf("blameLines = %v, want %v", got, want)
	}

	// Lines that are not a commit header are skipped: content (tab), the
	// metadata, a short or non-hex id, a line number that is not a number.
	for name, in := range map[string]string{
		"empty":       "",
		"content":     "\t" + sha1,
		"short id":    "abc123 1 1",
		"non-hex id":  strings.Repeat("z", 40) + " 1 1",
		"bad line no": sha1 + " 1 x",
		"metadata":    "author t <t@t> 1 1",
	} {
		if got := blameLines(in); len(got) != 0 {
			t.Errorf("%s: blameLines = %v, want empty", name, got)
		}
	}

	// A SHA-256 repository's 64-char ids parse too.
	sha256 := strings.Repeat("ab", 32)
	if got := blameLines(sha256 + " 1 1 1\n\tline"); got[1] != sha256 {
		t.Errorf("SHA-256 id: %v", got)
	}
}
