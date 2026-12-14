package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/store"
)

func writeFile(t *testing.T, root, p, body string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(p))
	os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A search ranks paths like the app's palette (a run of letters in the
// base name first, a shorter name before a longer one), lifts what the
// diff changes and what the agent read, lists untracked files and leaves
// ignored and deleted ones out.
func TestSearchFiles(t *testing.T) {
	t.Parallel()
	// the main workspace: its diff is what is not committed
	repo, _ := worktreeRepo(t)
	r := store.WorkspaceRepo{RepoID: "p/r", Path: repo, Base: "trunk"}
	for _, p := range []string{"web/src/cart/total.ts", "api/internal/order/totals.go", "api/internal/order/totals_test.go",
		"docs/img/checkout-total.png", "web/src/lib/format.ts", "gone.txt", ".gitignore"} {
		writeFile(t, r.Path, p, "x\n")
	}
	writeFile(t, r.Path, ".gitignore", "node_modules/\n")
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-qm", "files")
	writeFile(t, r.Path, "node_modules/tot/index.js", "ignored\n")
	writeFile(t, r.Path, "notes/todo.md", "untracked\n")
	os.Remove(filepath.Join(r.Path, "gone.txt"))
	// Old times, so nothing counts as recent but what the test touches.
	old := time.Now().Add(-48 * time.Hour)
	filepath.Walk(r.Path, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			os.Chtimes(p, old, old)
		}
		return nil
	})
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	ix, err := BuildIndex(w, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := func(es []FileEntry) string {
		var s []string
		for _, e := range es {
			s = append(s, e.Path)
		}
		return strings.Join(s, " ")
	}
	got := ix.Search(SearchOptions{Query: "tot"})
	if want := "web/src/cart/total.ts api/internal/order/totals.go api/internal/order/totals_test.go docs/img/checkout-total.png"; names(got) != want {
		t.Fatalf("tot:\n%s\nwant\n%s", names(got), want)
	}
	if got[0].Repo != "r" || got[0].Name != "total.ts" || got[0].Size != 2 || got[0].Score <= got[1].Score || got[0].Why != "" {
		t.Fatalf("entry: %+v", got[0])
	}
	if es := ix.Search(SearchOptions{Query: "gone"}); len(es) != 0 {
		t.Fatalf("a deleted file was found: %+v", es)
	}
	if es := ix.Search(SearchOptions{Query: "index"}); len(es) != 0 {
		t.Fatalf("an ignored file was found: %+v", es)
	}
	// scattered letters at word starts; a "/" matches the whole path
	if es := ix.Search(SearchOptions{Query: "fmt"}); len(es) == 0 || es[0].Path != "web/src/lib/format.ts" {
		t.Fatalf("fmt: %s", names(es))
	}
	if es := ix.Search(SearchOptions{Query: "order/tt"}); len(es) == 0 || es[0].Path != "api/internal/order/totals_test.go" {
		t.Fatalf("order/tt: %s", names(es))
	}

	// Changed (the diff), read (the agent) and recent lift a file.
	writeFile(t, r.Path, "api/internal/order/totals_test.go", "changed\n")
	ix, _ = BuildIndex(w, nil)
	read := map[string]bool{Key(r.RepoID, "docs/img/checkout-total.png"): true}
	got = ix.Search(SearchOptions{Query: "tot", Read: read})
	if names(got) != "api/internal/order/totals_test.go docs/img/checkout-total.png web/src/cart/total.ts api/internal/order/totals.go" {
		t.Fatalf("lifted: %s", names(got))
	}
	if got[0].Why != "changed" || got[0].Status != "M" || got[1].Why != "read" {
		t.Fatalf("why: %+v %+v", got[0], got[1])
	}
	// "x" became "changed": one line in, one out; unchanged files say nothing.
	if got[0].Added != 1 || got[0].Deleted != 1 || got[1].Added != 0 || got[1].Deleted != 0 {
		t.Fatalf("line counts: %+v %+v", got[0], got[1])
	}
	// No query: what lifts a file alone, then the newest.
	// (the untracked notes/todo.md is changed too; totals_test.go is also
	// recent, so it comes first)
	got = ix.Search(SearchOptions{Read: read, Limit: 4})
	if len(got) != 4 || got[0].Path != "api/internal/order/totals_test.go" || got[1].Path != "notes/todo.md" || got[2].Why != "read" || got[3].Why != "" {
		t.Fatalf("no query: %+v", got)
	}
	if es := ix.Search(SearchOptions{Query: "tot", Repo: "other"}); len(es) != 0 {
		t.Fatalf("another repo: %+v", es)
	}
}

func TestMatchPath(t *testing.T) {
	t.Parallel()
	score := func(q, p string) int {
		s, ok := matchPath(q, p, strings.ToLower(p), strings.LastIndexByte(p, '/')+1)
		if !ok {
			return -1 << 30
		}
		return s
	}
	for _, c := range [][3]string{
		{"tot", "a/total.ts", "a/totals.go"},
		{"tot", "a/totals.go", "a/checkout-total.png"},
		{"tot", "a/checkout-total.png", "a/btotal.png"},
		{"cart", "src/cart/x.ts", "src/c/a/r/t.ts"},
		{"fb", "a/fooBar.go", "a/fxxb.go"},
		{"readme", "README.md", "docs/README.md"},
	} {
		if a, b := score(c[0], c[1]), score(c[0], c[2]); a <= b {
			t.Errorf("%q: %s (%d) should rank above %s (%d)", c[0], c[1], a, c[2], b)
		}
	}
	if _, ok := matchPath("xyz", "a/total.ts", "a/total.ts", 2); ok {
		t.Error("no match expected")
	}
}

func TestGrep(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	writeFile(t, r.Path, ".gitignore", "build/\n")
	writeFile(t, r.Path, "src/tax.ts", "return round(exact, 2)\namount: Round(exact, 2),\n")
	writeFile(t, r.Path, "src/money.ts", "export function round(n: number) {\n")
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-qm", "src")
	writeFile(t, r.Path, "new.ts", "const x = round(1)\n") // untracked
	writeFile(t, r.Path, "build/out.js", "round(\n")       // ignored
	os.WriteFile(filepath.Join(r.Path, "bin.dat"), []byte("round(\x00\x01"), 0o644)
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}

	hits, more, err := Grep(w, w.Repos, GrepOptions{Query: "round("})
	if err != nil || more {
		t.Fatal(err, more)
	}
	var got []string
	for _, h := range hits {
		got = append(got, fmt.Sprintf("%s:%d:%d", h.Path, h.Line, h.Column))
	}
	if want := "new.ts:1:11 src/money.ts:1:17 src/tax.ts:1:8 src/tax.ts:2:9"; strings.Join(got, " ") != want {
		t.Fatalf("hits %s, want %s", strings.Join(got, " "), want)
	}
	if hits[0].Repo != "r" || hits[0].Text != "const x = round(1)" {
		t.Fatalf("hit: %+v", hits[0])
	}
	if hits, _, _ := Grep(w, w.Repos, GrepOptions{Query: "Round(", MatchCase: true}); len(hits) != 1 || hits[0].Line != 2 {
		t.Fatalf("match case: %+v", hits)
	}
	if hits, _, _ := Grep(w, w.Repos, GrepOptions{Query: `round\(n`, Regex: true}); len(hits) != 1 || hits[0].Path != "src/money.ts" {
		t.Fatalf("regex: %+v", hits)
	}
	if hits, more, _ := Grep(w, w.Repos, GrepOptions{Query: "round(", Limit: 2}); len(hits) != 2 || !more {
		t.Fatalf("limit: %d %v", len(hits), more)
	}
	if hits, _, _ := Grep(w, w.Repos, GrepOptions{Query: "round(", Paths: map[string][]string{r.RepoID: {"src/tax.ts"}}}); len(hits) != 2 {
		t.Fatalf("paths: %+v", hits)
	}
	if hits, _, _ := Grep(w, w.Repos, GrepOptions{Query: "round(", Paths: map[string][]string{}}); len(hits) != 0 {
		t.Fatalf("no paths: %+v", hits)
	}
	if hits, more, err := Grep(w, w.Repos, GrepOptions{Query: "nothing here"}); err != nil || len(hits) != 0 || more {
		t.Fatalf("no hit: %v %v %v", hits, more, err)
	}
	if _, _, err := Grep(w, w.Repos, GrepOptions{Query: "(", Regex: true}); err == nil {
		t.Fatal("a broken regex gave no error")
	}
	if _, _, err := Grep(w, w.Repos, GrepOptions{}); err == nil {
		t.Fatal("an empty query gave no error")
	}
}

// An ignored directory is one counted row; asked for by name, its contents
// are listed, all ignored.
func TestFilesIgnoredCount(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	writeFile(t, r.Path, ".gitignore", "node_modules/\n")
	run(t, r.Path, "add", ".")
	run(t, r.Path, "commit", "-qm", "ignore")
	for i := range 5 {
		writeFile(t, r.Path, fmt.Sprintf("node_modules/pkg%d/index.js", i), "x\n")
	}
	writeFile(t, r.Path, "node_modules/README", "r\n")
	l, err := Files(r, "", true)
	if err != nil {
		t.Fatal(err)
	}
	var nm *FileEntry
	for i := range l.Entries {
		if l.Entries[i].Name == "node_modules" {
			nm = &l.Entries[i]
		}
	}
	if nm == nil || !nm.Dir || !nm.Ignored || nm.Count != 6 || nm.Status != "!" {
		t.Fatalf("ignored row: %+v", l.Entries)
	}
	in, err := Files(r, "node_modules", true)
	if err != nil || len(in.Entries) != 6 || !in.Entries[0].Dir || in.Entries[0].Path != "node_modules/pkg0" || !in.Entries[5].Ignored || in.Entries[5].Name != "README" || in.Entries[5].Size != 2 {
		t.Fatalf("inside: %+v %v", in, err)
	}
	if in, err := Files(r, "node_modules/pkg1", true); err != nil || len(in.Entries) != 1 || in.Entries[0].Path != "node_modules/pkg1/index.js" {
		t.Fatalf("deeper: %+v %v", in, err)
	}
	// without ignored, nothing of it shows
	if l, _ := Files(r, "", false); slices.ContainsFunc(l.Entries, func(e FileEntry) bool { return e.Name == "node_modules" }) {
		t.Fatalf("ignored dir listed: %+v", l.Entries)
	}
}

func TestHashFile(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	writeFile(t, r.Path, "src/a.txt", "hello\n")
	w := store.Workspace{ID: "w", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	h, err := HashFile(w, filepath.Join(r.Path, "src", "a.txt"))
	sum := sha256.Sum256([]byte("hello\n"))
	if err != nil || h.Hash != hex.EncodeToString(sum[:]) || h.RepoID != "p/r" || h.Rel != "src/a.txt" || h.Size != 6 || h.MTime == 0 {
		t.Fatalf("hash: %+v %v", h, err)
	}
	big := filepath.Join(r.Path, "big.bin")
	os.WriteFile(big, make([]byte, MaxHashBytes+1), 0o644)
	if h, err := HashFile(w, big); err != nil || h.Hash != "" || h.Size != MaxHashBytes+1 {
		t.Fatalf("big: %+v %v", h, err)
	}
	os.Symlink("/etc/hosts", filepath.Join(r.Path, "hosts"))
	if h, err := HashFile(w, filepath.Join(r.Path, "hosts")); err != nil || h.Hash != "" {
		t.Fatalf("link: %+v %v", h, err)
	}
	for _, p := range []string{"/etc/hosts", filepath.Join(r.Path, ".git")} {
		if _, err := HashFile(w, p); err == nil {
			t.Errorf("%s hashed", p)
		}
	}
}

// Which turn last wrote each line of a file, from blame over the turn
// snapshots: the person's lines and those of other commits are left out.
func TestFileTurns(t *testing.T) {
	t.Parallel()
	_, r := worktreeRepo(t)
	w := store.Workspace{ID: "ws1", ProjectID: "p", Repos: []store.WorkspaceRepo{r}}
	snap := func() string {
		t.Helper()
		c, err := Snapshot(w, "snap", nil)
		if err != nil {
			t.Fatal(err)
		}
		return c[r.RepoID]
	}
	writeFile(t, r.Path, "a.txt", "one\n")
	snap() // before the first turn
	writeFile(t, r.Path, "a.txt", "one\ntwo\nthree\n")
	t1 := snap()
	writeFile(t, r.Path, "a.txt", "one\nTWO\nthree\nfour\n")
	t2 := snap()
	writeFile(t, r.Path, "a.txt", "one\nTWO\nthree\nfour\nperson\n")
	turnOf := map[string]TurnRef{t1: {Seq: 10, Session: "s1"}, t2: {Seq: 20, Session: "s1"}}
	got := FileTurns(w.ID, r, "a.txt", turnOf)
	want := []LineTurns{{2, 2, 20, "s1"}, {3, 3, 10, "s1"}, {4, 4, 20, "s1"}}
	if !slices.Equal(got, want) {
		t.Fatalf("turns %+v, want %+v", got, want)
	}
	if got := FileTurns(w.ID, r, "missing.txt", turnOf); got != nil {
		t.Fatalf("missing file: %+v", got)
	}
	if got := FileTurns("other", r, "a.txt", turnOf); got != nil {
		t.Fatalf("no snapshots: %+v", got)
	}
}
