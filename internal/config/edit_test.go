package config

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

const editBase = `# my sulky config
[daemon]
stalled_after = "5m" # keep

[project.web]
name = "Web"   # the shop
harness = "claude"
copy_files = [
  ".env",      # secrets
  "config/local.yml",
]
setup = """
npm ci
# not a comment for TOML
"""

# repos of web

[[project.web.repo]]
name = "site"
path = "/src/site"   # main repo

# the API comes second
[[project.web.repo]]
name = "api"
path = "/src/api"

[project.ops]
name = "Ops"
harness = "claude"
[[project.ops.repo]]
name = "infra"
path = "/src/infra"
`

func mustParse(t *testing.T, b []byte) *Config {
	t.Helper()
	c, err := Parse(b)
	if err != nil {
		t.Fatalf("does not parse: %v\n%s", err, b)
	}
	return c
}

func TestKeyEdits(t *testing.T) {
	// a multi-line array is replaced whole; comments elsewhere stay
	out, err := SetKeyText([]byte(editBase), "project.web", "copy_files", []string{".env"})
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, out)
	if !slices.Equal(c.Project["web"].CopyFiles, []string{".env"}) || strings.Contains(string(out), "local.yml") {
		t.Fatalf("copy_files:\n%s", out)
	}
	for _, keep := range []string{"# my sulky config", "# the shop", "# repos of web", "# main repo", `stalled_after = "5m" # keep`} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("lost %q", keep)
		}
	}
	// a multi-line string is one value; "#" inside it is no comment
	out, _ = DeleteKeyText([]byte(editBase), "project.web", "setup")
	c = mustParse(t, out)
	if c.Project["web"].Setup != "" || strings.Contains(string(out), "npm ci") || c.Project["web"].Harness != "claude" {
		t.Fatalf("delete setup:\n%s", out)
	}
	// the same key in another table is not touched
	out, _ = SetKeyText([]byte(editBase), "project.ops", "name", "Operations")
	c = mustParse(t, out)
	if c.Project["ops"].Name != "Operations" || c.Project["web"].Name != "Web" {
		t.Fatalf("name: %+v", c.Project)
	}
	// a new key goes below the header, a missing table is appended
	out, _ = SetKeyText([]byte(editBase), "project.ops", "model", "haiku")
	if c = mustParse(t, out); c.Project["ops"].Model != "haiku" {
		t.Fatalf("new key:\n%s", out)
	}
	out, _ = SetKeyText([]byte(editBase), "notify", "macos", false)
	if c = mustParse(t, out); c.Notify.MacOSEnabled() {
		t.Fatalf("new table:\n%s", out)
	}
	if same, _ := DeleteKeyText([]byte(editBase), "project.web", "nope"); string(same) != editBase {
		t.Fatal("deleting a missing key changed the file")
	}
	// a commented-out assignment is neither a key nor the start of a value
	commented := strings.Replace(editBase, `harness = "claude"`+"\ncopy_files", "# effort = [ later\nharness = \"claude\"\ncopy_files", 1)
	out, _ = SetKeyText([]byte(commented), "project.web", "harness", "opencode")
	if c = mustParse(t, out); c.Project["web"].Harness != "opencode" || !strings.Contains(string(out), "# effort = [ later") {
		t.Fatalf("comment with a bracket:\n%s", out)
	}
}

func TestEditBlocks(t *testing.T) {
	names := func(b []byte) []string {
		var out []string
		for _, r := range mustParse(t, b).Project["web"].Repo {
			out = append(out, r.Name)
		}
		return out
	}
	edit := func(cfg []byte, name, scope string, fn func([]string) []string) []byte {
		t.Helper()
		out, err := EditBlocksText(cfg, name, scope, func(b []string) ([]string, error) { return fn(b), nil })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// add one: after the last block, the others untouched
	out := edit([]byte(editBase), "project.web.repo", "project.web", func(b []string) []string {
		return append(b, RepoBlock("web", Repo{Name: "docs", Path: "/src/docs", DefaultBranch: "trunk"}))
	})
	if got := names(out); !slices.Equal(got, []string{"site", "api", "docs"}) {
		t.Fatalf("add: %v\n%s", got, out)
	}
	if !strings.Contains(string(out), "# main repo") || mustParse(t, out).Project["ops"].Repo[0].Name != "infra" {
		t.Fatalf("add lost something:\n%s", out)
	}
	// remove the first: its inline comment goes with it, the one between stays
	out = edit([]byte(editBase), "project.web.repo", "project.web", func(b []string) []string { return b[1:] })
	if got := names(out); !slices.Equal(got, []string{"api"}) || strings.Contains(string(out), "# main repo") || !strings.Contains(string(out), "# repos of web") {
		t.Fatalf("remove: %v\n%s", got, out)
	}
	// move: swap the two; the comment right above a block goes with it, a
	// heading set apart by a blank line stays
	out = edit([]byte(editBase), "project.web.repo", "project.web", func(b []string) []string { return []string{b[1], b[0]} })
	if got := names(out); !slices.Equal(got, []string{"api", "site"}) {
		t.Fatalf("move: %v\n%s", got, out)
	}
	if !strings.Contains(string(out), "# repos of web\n\n# the API comes second\n[[project.web.repo]]\nname = \"api\"") {
		t.Fatalf("move left a comment behind:\n%s", out)
	}
	// remove the second: its comment goes too
	out = edit([]byte(editBase), "project.web.repo", "project.web", func(b []string) []string { return b[:1] })
	if strings.Contains(string(out), "API comes second") {
		t.Fatalf("a removed block's comment stayed:\n%s", out)
	}
	// a "#" line at the end of a multi-line string is not a comment of the block below
	str := "[project.x]\nname = \"x\"\nsetup = \"\"\"\nnpm ci\n# run\"\"\"\n[[project.x.repo]]\nname = \"a\"\npath = \"/a\"\n"
	out = edit([]byte(str), "project.x.repo", "project.x", func(b []string) []string {
		if strings.Contains(b[0], "# run") {
			t.Fatalf("the string's line became part of the block: %q", b[0])
		}
		return b
	})
	if string(out) != str {
		t.Fatalf("unchanged blocks changed the file:\n%s", out)
	}
	// the first block of a kind goes after the project's last table
	out = edit([]byte(editBase), "project.ops.policy", "project.ops", func(b []string) []string {
		if len(b) != 0 {
			t.Fatalf("ops has no policies: %v", b)
		}
		return []string{PolicyBlock("ops", Policy{Kind: "execute", Command: `^git (status|diff)`, Action: "allow"})}
	})
	c := mustParse(t, out)
	if len(c.Project["ops"].Policy) != 1 || c.Project["ops"].Policy[0].Command != `^git (status|diff)` || c.Project["ops"].Repo[0].Name != "infra" {
		t.Fatalf("first policy:\n%s", out)
	}
	if _, err := EditBlocksText([]byte(editBase), "project.nope.repo", "project.nope", func(b []string) ([]string, error) {
		return []string{RepoBlock("nope", Repo{Name: "x", Path: "/x"})}, nil
	}); err == nil {
		t.Fatal("blocks for a missing project")
	}
}

// FuzzEditText: the text editors never panic, and on a file that is
// valid TOML, setting a key leaves valid TOML in which exactly that key
// changed (checked without sulky's schema, so any table name counts).
func FuzzEditText(f *testing.F) {
	f.Add(editBase, "project.web", "name")
	f.Add("[a]\nx = [\n[1],\n]\n[[a.b]]\ny = 1\n", "a", "x")
	f.Add("[a]\nx = '''\n[b]\n'''\n", "a", "x")
	f.Add("x = \"\\\"\n[a]", "a", "")
	f.Fuzz(func(t *testing.T, cfg, table, key string) {
		DeleteKeyText([]byte(cfg), table, key)
		EditBlocksText([]byte(cfg), table+".repo", table, func(b []string) ([]string, error) { return append(b[min(1, len(b)):], "[[x]]"), nil })
		var before map[string]any
		if toml.Unmarshal([]byte(cfg), &before) != nil || !keyName.MatchString(key) || !tableName.MatchString(table) {
			return
		}
		lines := strings.Split(cfg, "\n")
		for _, l := range lines {
			if k, _, ok := strings.Cut(l, "="); ok && keyLine.MatchString(l) && strings.Contains(k, ".") {
				return // dotted keys define tables the editor does not model (Edit's validation catches a clash)
			}
			for _, seg := range append(strings.Split(table, "."), key) {
				if assigns(l, seg) {
					return // the name is also a plain key somewhere: a clash, whatever the editor does
				}
			}
		}
		hs, err := headers(lines)
		if err != nil {
			return // a header the editor does not understand: it refuses
		}
		for _, h := range hs {
			if full := table + "." + key; h.name == full || strings.HasPrefix(h.name, full+".") || h.array && (h.name == table || strings.HasPrefix(table, h.name+".")) {
				return // a table of that name, or one under an array of tables
			}
		}
		out, err := SetKeyText([]byte(cfg), table, key, "v")
		if err != nil {
			return
		}
		var after map[string]any
		if err := toml.Unmarshal(out, &after); err != nil {
			t.Fatalf("set %s.%s broke the file: %v\n--- before\n%s\n--- after\n%s", table, key, err, cfg, out)
		}
		if got := lookup(after, table)[key]; got != "v" {
			t.Fatalf("set %s.%s: value %v\n--- after\n%s", table, key, got, out)
		}
		// everything else is as it was
		delete(lookup(after, table), key)
		if old, ok := lookup(before, table)[key]; ok {
			lookup(after, table)[key] = old
		}
		prune(after)
		prune(before)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("set %s.%s changed more:\n--- before\n%s\n--- after\n%s", table, key, cfg, out)
		}
	})
}

var tableName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

// lookup walks the dotted table path, creating what is missing.
func lookup(m map[string]any, table string) map[string]any {
	for _, seg := range strings.Split(table, ".") {
		next, ok := m[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[seg] = next
		}
		m = next
	}
	return m
}

// prune drops empty tables, which setting and unsetting a key may leave.
func prune(m map[string]any) {
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			prune(sub)
			if len(sub) == 0 {
				delete(m, k)
			}
		}
	}
}

// Deleting a project's tables takes its repos and the comments right above
// their headers along; other tables and set-apart comments stay.
func TestDeleteTables(t *testing.T) {
	out, err := DeleteTablesText([]byte(editBase), "project.web")
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, out)
	if _, ok := c.Project["web"]; ok {
		t.Fatalf("web still there:\n%s", out)
	}
	if ops := c.Project["ops"]; ops.Name != "Ops" || len(ops.Repo) != 1 {
		t.Fatalf("ops changed: %+v\n%s", ops, out)
	}
	for _, keep := range []string{"# my sulky config", `stalled_after = "5m" # keep`, "# repos of web"} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("lost %q:\n%s", keep, out)
		}
	}
	for _, gone := range []string{"the shop", "/src/site", "# the API comes second", "npm ci"} {
		if strings.Contains(string(out), gone) {
			t.Errorf("kept %q:\n%s", gone, out)
		}
	}
	// a project name that is a prefix of another stays apart
	out, err = DeleteTablesText([]byte("[project.web]\nname = \"w\"\n\n[project.webshop]\nname = \"s\"\n[[project.webshop.repo]]\nname = \"a\"\npath = \"/a\"\n"), "project.web")
	if err != nil || mustParse(t, out).Project["webshop"].Name != "s" || strings.Contains(string(out), "[project.web]") {
		t.Fatalf("prefix: %q %v", out, err)
	}
}

var keyName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Headers the editor cannot read for sure make it refuse rather than guess
// a table; quoted keys are found.
func TestEditRefusesWhatItCannotRead(t *testing.T) {
	for name, cfg := range map[string]string{
		"bracket in a quoted name": "[project.web]\nname = \"w\"\n[harness.\"x]y\"]\nmodel = \"z\"\n",
		"dot in a quoted name":     "[project.\"my.app\"]\nname = \"a\"\n",
	} {
		if _, err := SetKeyText([]byte(cfg), "project.web", "model", "m"); err == nil {
			t.Errorf("%s: set accepted", name)
		}
		if _, err := DeleteKeyText([]byte(cfg), "project.web", "name"); err == nil {
			t.Errorf("%s: delete accepted", name)
		}
		if _, err := EditBlocksText([]byte(cfg), "project.web.repo", "project.web", func(b []string) ([]string, error) { return b, nil }); err == nil {
			t.Errorf("%s: blocks accepted", name)
		}
	}
	out, err := DeleteKeyText([]byte("[project.web]\n'model' = \"m\"\nname = \"w\"\n"), "project.web", "model")
	if err != nil || strings.Contains(string(out), "model") {
		t.Fatalf("single-quoted key: %q %v", out, err)
	}
}

// A config.toml that is a symlink stays one.
func TestWriteFileKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := dir + "/dotfiles-config.toml"
	link := dir + "/config.toml"
	if err := os.WriteFile(real, []byte("[daemon]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Symlink(real, link)
	if err := SetKey(link, "daemon", "path", "/bin"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v", err)
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), `path = '/bin'`) {
		t.Fatalf("target: %s", b)
	}
}
