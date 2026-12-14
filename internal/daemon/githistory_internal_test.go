package daemon

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/workspace"
)

// commitURLPrefix: each forge's commit page, the web port of an http
// remote kept, ssh's dropped, and nothing for a host sulky knows no forge
// for.
func TestCommitURLPrefix(t *testing.T) {
	for _, c := range []struct{ remote, kind, want string }{
		{"git@github.com:acme/site.git", config.ForgeGitHub, "https://github.com/acme/site/commit/"},
		{"https://gitlab.example.com/group/sub/site.git", config.ForgeGitLab, "https://gitlab.example.com/group/sub/site/-/commit/"},
		{"http://127.0.0.1:3000/acme/site", config.ForgeForgejo, "http://127.0.0.1:3000/acme/site/commit/"},
		{"ssh://git@codeberg.org:2222/acme/site.git", "", "https://codeberg.org/acme/site/commit/"},
		{"git@gitlab.com:acme/site.git", "", "https://gitlab.com/acme/site/-/commit/"},
		{"git@git.example.org:acme/site.git", "", ""},
	} {
		repo, ok := forge.ParseRemote(c.remote)
		if !ok {
			t.Fatalf("%s: not parsed", c.remote)
		}
		if got := commitURLPrefix(c.remote, repo, c.kind); got != c.want {
			t.Errorf("%s (%s): %q, want %q", c.remote, c.kind, got, c.want)
		}
	}
}

// timelinePage: edits go between the commits by time (a commit in the
// same second as an edit counts as the newer), under the file's path at
// that point (the old path below a rename), and pages split the edits at
// their oldest commit so that each edit comes on exactly one page.
func TestTimelinePage(t *testing.T) {
	commits := []workspace.FileLogEntry{
		{SHA: "c3", Time: 30_000, Path: "new", Status: "M"},
		{SHA: "c2", Time: 20_000, Path: "new", OldPath: "old", Status: "R"},
		{SHA: "c1", Time: 10_000, Path: "old", Status: "A"},
	}
	edits := []fileEdit{
		{session: "s", turn: 6, rel: "new", time: 40_000},
		{session: "s", turn: 5, rel: "new", time: 30_400}, // the same second as c3: older
		{session: "s", turn: 4, rel: "old", time: 25_000}, // old after the rename: another file
		{session: "s", turn: 3, rel: "new", time: 22_000},
		{session: "s", turn: 2, rel: "old", time: 15_000}, // the file before its rename
		{session: "s", turn: 1, rel: "old", time: 5_000},  // before the add: made it
	}
	names := func(items []timelineItem) []string {
		var out []string
		for _, x := range items {
			if x.commit != nil {
				out = append(out, x.commit.SHA+":"+x.path)
			} else {
				out = append(out, fmt.Sprintf("t%d:%s", x.edit.turn, x.path))
			}
		}
		return out
	}
	want := []string{"t6:new", "c3:new", "t5:new", "t3:new", "c2:new", "t2:old", "c1:old", "t1:old"}
	all := timelinePage(commits, edits, math.MaxInt64, true, "new")
	if got := names(all.items); !slices.Equal(got, want) {
		t.Fatalf("one page: %v, want %v", got, want)
	}
	// A page per commit, the bound and the path carried from one to the next.
	var paged []string
	hi, at := int64(math.MaxInt64), "new"
	for i := range commits {
		p := timelinePage(commits[i:i+1], edits, hi, i == len(commits)-1, at)
		paged = append(paged, names(p.items)...)
		hi, at = p.lo, p.at
	}
	if !slices.Equal(paged, want) {
		t.Fatalf("paged: %v, want %v", paged, want)
	}
	// Commits out of time order: the bound only goes down, so no edit
	// comes twice.
	odd := []workspace.FileLogEntry{{SHA: "a", Time: 20_000, Path: "f"}, {SHA: "b", Time: 30_000, Path: "f"}, {SHA: "c", Time: 10_000, Path: "f"}}
	ev := []fileEdit{{turn: 2, rel: "f", time: 25_000}, {turn: 1, rel: "f", time: 15_000}}
	seen := map[int]int{}
	hi = math.MaxInt64
	for i := range odd {
		p := timelinePage(odd[i:i+1], ev, hi, i == len(odd)-1, "f")
		for _, x := range p.items {
			if x.edit != nil {
				seen[x.edit.turn]++
			}
		}
		hi = p.lo
	}
	if seen[1] != 1 || seen[2] != 1 {
		t.Fatalf("edits shown %v, want each once", seen)
	}
}
