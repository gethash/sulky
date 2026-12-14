package config

import (
	"strings"
	"testing"
)

const sidebarProjects = `[project.a]
name = "A"
harness = "claude"
[[project.a.repo]]
name = "r"
path = "/src/a"

[project.b]
name = "B"
harness = "claude"
[[project.b.repo]]
name = "r"
path = "/src/b"

[project.c]
name = "C"
harness = "claude"
[[project.c.repo]]
name = "r"
path = "/src/c"
`

func layoutOf(t *testing.T, cfg string) Sidebar {
	t.Helper()
	return mustParse(t, []byte(cfg)).Layout()
}

func groupsText(l Sidebar) string {
	s := strings.Join(l.Projects, ",")
	for _, g := range l.Group {
		s += " | " + g.Name + ":" + strings.Join(g.Projects, ",")
	}
	return s
}

func TestLayoutReadingRules(t *testing.T) {
	for _, c := range []struct{ name, sidebar, want string }{
		{"no sidebar is the id order", ``, "a,b,c"},
		{"listed ones first, the rest by id", "[sidebar]\nprojects = [\"c\"]\n", "c,a,b"},
		{"unknown ids are skipped", "[sidebar]\nprojects = [\"x\", \"b\", \"y\"]\n", "b,a,c"},
		{"an id listed twice counts at its first place", "[sidebar]\nprojects = [\"b\", \"a\", \"b\"]\n", "b,a,c"},
		{"groups come after the ungrouped ones", "[sidebar]\nprojects = [\"c\"]\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"b\", \"a\"]\n", "c | G:b,a"},
		{"a group takes what the ungrouped list named first", "[sidebar]\nprojects = [\"a\"]\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"a\", \"b\"]\n", "a,c | G:b"},
		{"a group with no known project is dropped", "[[sidebar.group]]\nname = \"Ghost\"\nprojects = [\"x\"]\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"c\"]\n", "a,b | G:c"},
		{"the first group wins an id both name", "[[sidebar.group]]\nname = \"One\"\nprojects = [\"b\"]\n[[sidebar.group]]\nname = \"Two\"\nprojects = [\"b\", \"c\"]\n", "a | One:b | Two:c"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := groupsText(layoutOf(t, sidebarProjects+"\n"+c.sidebar))
			if got != c.want {
				t.Fatalf("layout %q, want %q", got, c.want)
			}
		})
	}
	cfg := mustParse(t, []byte(sidebarProjects+"[sidebar]\nprojects = [\"c\"]\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"b\"]\n"))
	if got := strings.Join(cfg.ProjectOrder(), ","); got != "c,a,b" {
		t.Fatalf("ProjectOrder %q", got)
	}
	if cfg.Layout().GroupOf("b") != "G" || cfg.Layout().GroupOf("a") != "" {
		t.Fatalf("GroupOf: %+v", cfg.Layout())
	}
}

func TestSidebarValidate(t *testing.T) {
	for name, sidebar := range map[string]string{
		"empty name":      "[[sidebar.group]]\nname = \"  \"\nprojects = [\"a\"]\n",
		"no name":         "[[sidebar.group]]\nprojects = [\"a\"]\n",
		"name used twice": "[[sidebar.group]]\nname = \"G\"\n[[sidebar.group]]\nname = \" G \"\n",
		"name too long":   "[[sidebar.group]]\nname = \"" + strings.Repeat("x", MaxGroupName+1) + "\"\n",
	} {
		if _, err := Parse([]byte(sidebarProjects + sidebar)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	long := strings.Repeat("ü", MaxGroupName) // characters, not bytes
	if _, err := Parse([]byte(sidebarProjects + "[[sidebar.group]]\nname = \"" + long + "\"\nprojects = [\"zz\"]\n")); err != nil {
		t.Fatalf("a name of %d characters and an unknown id are fine: %v", MaxGroupName, err)
	}
}

func TestSetSidebarText(t *testing.T) {
	arranged := Sidebar{Projects: []string{"c"}, Group: []SidebarGroup{{Name: "Work", Projects: []string{"b", "a"}}}}

	// no section yet, a comment above the first project stays with it
	base := "# my config\n[daemon]\nstalled_after = \"5m\" # keep\n\n# the shop\n" + sidebarProjects
	out, err := SetSidebarText([]byte(base), arranged)
	if err != nil {
		t.Fatal(err)
	}
	want := "# my config\n[daemon]\nstalled_after = \"5m\" # keep\n\n[sidebar]\nprojects = [\"c\"]\n\n[[sidebar.group]]\nname = \"Work\"\nprojects = [\"b\", \"a\"]\n\n# the shop\n" + sidebarProjects
	if string(out) != want {
		t.Fatalf("inserted:\n%s\nwant:\n%s", out, want)
	}
	if got := groupsText(mustParse(t, out).Layout()); got != "c | Work:b,a" {
		t.Fatalf("reads %q", got)
	}

	// replaced where it stands, with the comments around it
	moved, err := SetSidebarText(out, Sidebar{Projects: []string{"a", "b"}, Group: []SidebarGroup{{Name: "Other", Projects: []string{"c"}}}})
	if err != nil {
		t.Fatal(err)
	}
	wantMoved := strings.Replace(want, "projects = [\"c\"]\n\n[[sidebar.group]]\nname = \"Work\"\nprojects = [\"b\", \"a\"]", "projects = [\"a\", \"b\"]\n\n[[sidebar.group]]\nname = \"Other\"\nprojects = [\"c\"]", 1)
	if string(moved) != wantMoved {
		t.Fatalf("replaced:\n%s\nwant:\n%s", moved, wantMoved)
	}

	// the default layout removes the section and leaves no gap
	gone, err := SetSidebarText(out, Sidebar{Projects: []string{"a", "b", "c"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gone), "sidebar") {
		t.Fatalf("removed (not): %s", gone)
	}
	if string(gone) != "# my config\n[daemon]\nstalled_after = \"5m\" # keep\n\n# the shop\n"+sidebarProjects {
		t.Fatalf("removed:\n%s", gone)
	}

	// a section after the projects (written by hand) is replaced there; so
	// is one in the middle, with unknown ids, an empty group and an empty list
	tail := sidebarProjects + "\n# order\n[sidebar]\nprojects = [\"x\"]\n[[sidebar.group]]\nname = \"E\"\nprojects = [\"y\"]\n"
	out, err = SetSidebarText([]byte(tail), Sidebar{Projects: []string{"x"}, Group: []SidebarGroup{{Name: "E", Projects: []string{"y"}}, {Name: "G", Projects: []string{"b", "a", "c"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := sidebarProjects + "\n[sidebar]\n\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"b\", \"a\", \"c\"]\n"; string(out) != want {
		t.Fatalf("tail:\n%s\nwant:\n%s", out, want)
	}

	// no project tables, nothing at all
	out, err = SetSidebarText([]byte("[daemon]\nstalled_after = \"5m\"\n"), Sidebar{Projects: []string{"x"}})
	if err != nil || string(out) != "[daemon]\nstalled_after = \"5m\"\n" {
		t.Fatalf("no projects: %q %v", out, err)
	}
	if out, err = SetSidebarText(nil, arranged); err != nil || len(out) != 0 {
		t.Fatalf("empty file, unknown ids: %q %v", out, err)
	}
	mid := "[daemon]\nstalled_after = \"5m\"\n" + sidebarProjects
	out, err = SetSidebarText([]byte(mid), arranged)
	if err != nil || !strings.Contains(string(out), "[daemon]\nstalled_after = \"5m\"\n\n[sidebar]\n") {
		t.Fatalf("mid: %q %v", out, err)
	}

	// without a trailing newline, and a section at the very end
	out, err = SetSidebarText([]byte(strings.TrimRight(sidebarProjects, "\n")), Sidebar{Projects: []string{"b"}})
	if err != nil {
		t.Fatal(err)
	}
	mustParse(t, out)
	if !strings.HasPrefix(string(out), "[sidebar]\nprojects = [\"b\", \"a\", \"c\"]\n\n[project.a]") {
		t.Fatalf("before the first project: %q", out)
	}
	out, err = SetSidebarText([]byte(tail), Sidebar{Projects: []string{"b"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := sidebarProjects + "\n[sidebar]\nprojects = [\"b\", \"a\", \"c\"]\n"; string(out) != want {
		t.Fatalf("section at the end:\n%s\nwant:\n%s", out, want)
	}
}

func TestRemoveFromSidebarText(t *testing.T) {
	cfg := sidebarProjects + "[sidebar]\nprojects = [\"c\"]\n[[sidebar.group]]\nname = \"G\"\nprojects = [\"b\"]\n[[sidebar.group]]\nname = \"H\"\nprojects = [\"a\"]\n"
	out, err := RemoveFromSidebarText([]byte(cfg), "b")
	if err != nil {
		t.Fatal(err)
	}
	// project b's own tables are still in cfg here: the result is read as the project gone
	if strings.Contains(string(out), `"b"`) || strings.Contains(string(out), "name = \"G\"") {
		t.Fatalf("b and its empty group stay:\n%s", out)
	}
	if got := groupsText(mustParse(t, out).Layout()); got != "c,b | H:a" {
		t.Fatalf("reads %q", got)
	}
	same, err := RemoveFromSidebarText([]byte(sidebarProjects), "b")
	if err != nil || string(same) != sidebarProjects {
		t.Fatalf("no sidebar: %v\n%s", err, same)
	}
}
