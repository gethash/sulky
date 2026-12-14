package doccheck

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// notCode lists what docs/MAP.md leaves out: it maps "every file of
// sulky's code", so the files that are not code, or are made from it, need
// no row. Everything else git tracks (or would track) must be named.
func notCode(f string) bool {
	switch {
	case !strings.Contains(f, "/"):
		return true // the root's files: Makefile, go.mod, README.md, …
	case strings.HasPrefix(f, ".github/"), strings.HasPrefix(f, ".claude/"):
		return true // CI and the agents' settings
	case strings.HasPrefix(f, "docs/"), strings.HasSuffix(f, ".md"):
		return true // documents; docs/README.md lists them
	case strings.Contains("/"+f, "/testdata/"):
		return true // golden files and fuzz corpora, named by the test that reads them
	case strings.HasPrefix(f, "macos/Sulky/Assets.xcassets/"):
		return true // icons, and colorsets made by `make app-design`
	case strings.HasSuffix(f, ".xcstrings"):
		return true // string catalogs, checked by `make app-l10n`
	case path.Base(f) == ".gitignore":
		return true
	}
	return false
}

// TestCodeMap checks docs/MAP.md both ways: every path a row names exists,
// and every file of the code is named by a row.
func TestCodeMap(t *testing.T) {
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("not in a git checkout: %v", err)
	}
	dir := strings.TrimSpace(string(root))
	out, err := exec.Command("git", "-C", dir, "ls-files", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		// A file deleted but not yet staged is still in the index.
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			files = append(files, f)
		}
	}
	text, err := os.ReadFile(filepath.Join(dir, "docs", "MAP.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range CheckMap(string(text), files, func(f string) bool { return !notCode(f) }) {
		t.Error(p)
	}
}

func TestCheckMap(t *testing.T) {
	text := "| Component | Where | Files | Tests |\n|---|---|---|---|\n" +
		"| A | `pkg/a/` | `a.go` – `session.fork`; `sub/b.go`; `gone.go`; `App.xcodeproj`; `AppModel+Board.go` | `pkg/x_test.go`; `migrations/*.sql`; `Live/` |\n" +
		"| B | `pkg/b/` | `e.go` – like `a.go`, see `refs/x/`; `none/` | – |\n"
	files := []string{
		"pkg/a/a.go", "pkg/a/sub/b.go", "pkg/a/deep/c.go", "pkg/a/App.xcodeproj/project.pbxproj",
		"pkg/x_test.go", "pkg/a/migrations/001_init.sql", "pkg/a/Live/d.go", "pkg/a/AppModel+Board.go",
		"pkg/b/e.go", "README.md",
	}
	got := CheckMap(text, files, func(f string) bool { return f != "README.md" })
	want := []string{
		`MAP.md, row "A": gone.go does not exist`,
		`MAP.md, row "B": none/ does not exist`,
		"MAP.md: no row names pkg/a/Live/d.go",
		"MAP.md: no row names pkg/a/deep/c.go",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("CheckMap =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
