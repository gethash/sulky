package doccheck

import (
	"os/exec"
	"strings"
	"testing"
)

// TestRepoLinks checks every Markdown file of the repository that git
// tracks or would track, so a new document is checked before its commit.
func TestRepoLinks(t *testing.T) {
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("not in a git checkout: %v", err)
	}
	dir := strings.TrimSpace(string(root))
	out, err := exec.Command("git", "-C", dir, "ls-files", "--cached", "--others", "--exclude-standard", "--", "*.md").Output()
	if err != nil {
		t.Fatal(err)
	}
	files := strings.Fields(string(out))
	if len(files) == 0 {
		t.Fatal("no Markdown files found")
	}
	problems, err := Check(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Install, update, uninstall":           "install-update-uninstall",
		"Mode, model and effort":               "mode-model-and-effort",
		"`[[project.<id>.repo]]`":              "projectidrepo",
		"sulky ws new":                         "sulky-ws-new",
		"10. Workspaces":                       "10-workspaces",
		"Übergabe an Terminal / VS Code":       "übergabe-an-terminal--vs-code",
		"[AGENTS.md](AGENTS.md) and the_rules": "agentsmd-and-the_rules",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLinksAndAnchors(t *testing.T) {
	text := "# Title\n\n## Part\n\n## Part\n\nSee [a](b.md#part-1), `[not](x.md)`, [web](https://x.y).\n\n```\n[code](y.md)\n```\n"
	links := Links("a.md", text)
	if len(links) != 1 || links[0].Target != "b.md#part-1" || links[0].Line != 7 {
		t.Fatalf("links = %+v", links)
	}
	a := Anchors(text)
	for _, want := range []string{"title", "part", "part-1"} {
		if !a[want] {
			t.Errorf("no anchor %q in %v", want, a)
		}
	}
}
