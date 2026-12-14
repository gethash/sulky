package main

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

func layoutText(l api.ProjectLayout) string {
	s := strings.Join(l.Projects, ",")
	for _, g := range l.Groups {
		s += " | " + g.Name + ":" + strings.Join(g.Projects, ",")
	}
	return s
}

// The move commands build the whole new layout from the current one; the
// current one stays as it was.
func TestMoveProject(t *testing.T) {
	start := api.ProjectLayout{Projects: []string{"a", "b", "c"}, Groups: []api.ProjectGroup{
		{Name: "Work", Projects: []string{"d", "e"}}, {Name: "Fun", Projects: []string{"f"}}}}
	const same = "a,b,c | Work:d,e | Fun:f"
	for _, c := range []struct {
		name                  string
		id, before, after, in string
		noGroup               bool
		want                  string // "" means refused
	}{
		{"before in the same list", "c", "a", "", "", false, "c,a,b | Work:d,e | Fun:f"},
		{"after in the same list", "a", "", "c", "", false, "b,c,a | Work:d,e | Fun:f"},
		{"before a grouped project joins its group", "a", "e", "", "", false, "b,c | Work:d,a,e | Fun:f"},
		{"after a grouped project, group named", "a", "", "d", "Work", false, "b,c | Work:d,a,e | Fun:f"},
		{"into a group at its end", "a", "", "", "Fun", false, "b,c | Work:d,e | Fun:f,a"},
		{"into a new group at the end of the groups", "a", "", "", "New", false, "b,c | Work:d,e | Fun:f | New:a"},
		{"out of a group", "d", "", "", "", true, "a,b,c,d | Work:e | Fun:f"},
		{"the last one out of a group leaves it empty", "f", "", "", "", true, "a,b,c,f | Work:d,e | Fun:"},
		{"nowhere", "a", "", "", "", false, ""},
		{"unknown project", "x", "a", "", "", false, ""},
		{"unknown anchor", "a", "x", "", "", false, ""},
		{"itself", "a", "a", "", "", false, ""},
		{"both anchors", "a", "b", "c", "", false, ""},
		{"group and no-group", "a", "", "", "Work", true, ""},
		{"anchor in another place than asked", "a", "d", "", "Fun", false, ""},
		{"anchor in a group, no-group asked", "a", "d", "", "", true, ""},
	} {
		got, err := moveProject(start, c.id, c.before, c.after, c.in, c.noGroup)
		if (err != nil) != (c.want == "") || (err == nil && layoutText(got) != c.want) {
			t.Errorf("%s: %s, %v; want %q", c.name, layoutText(got), err, c.want)
		}
		if layoutText(start) != same {
			t.Fatalf("%s changed the layout it was given: %s", c.name, layoutText(start))
		}
	}
}

func TestGroupEdits(t *testing.T) {
	start := api.ProjectLayout{Projects: []string{"a"}, Groups: []api.ProjectGroup{
		{Name: "Work", Projects: []string{"d", "e"}}, {Name: "Fun", Projects: []string{"f"}}}}
	got, err := renameGroup(start, "Work", " Job ")
	if err != nil || layoutText(got) != "a | Job:d,e | Fun:f" || layoutText(start) != "a | Work:d,e | Fun:f" {
		t.Fatalf("rename: %s %v", layoutText(got), err)
	}
	for _, bad := range [][2]string{{"Nope", "X"}, {"Work", "Fun"}, {"Work", "  "}} {
		if _, err := renameGroup(start, bad[0], bad[1]); err == nil {
			t.Errorf("rename %v was allowed", bad)
		}
	}
	if got, err = renameGroup(start, "Work", "Work"); err != nil || layoutText(got) != layoutText(start) {
		t.Fatalf("rename to itself: %v", err)
	}
	got, err = removeGroup(start, "Work")
	if err != nil || layoutText(got) != "a,d,e | Fun:f" || layoutText(start) != "a | Work:d,e | Fun:f" {
		t.Fatalf("rm: %s %v", layoutText(got), err)
	}
	if _, err := removeGroup(start, "Nope"); err == nil {
		t.Fatal("rm of a missing group")
	}
}
