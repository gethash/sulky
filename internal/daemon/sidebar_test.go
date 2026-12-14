package daemon_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// TestProjectArrange: project.arrange writes [sidebar] as text (comments
// stay), status and project.list follow in layout order with each project's
// group, a project added later joins the end of the ungrouped ones, a bad layout is refused
// and changes nothing, and removing a project takes its id out of
// [sidebar].
func TestProjectArrange(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	var cfg strings.Builder
	fmt.Fprintf(&cfg, "# my projects\n[harness.fake]\ncommand = [%q]\nauth = \"provider\"\n", fakeBin)
	for _, id := range []string{"api", "blog", "notes", "shop"} {
		gitRepo(t, filepath.Join(repos, id))
		fmt.Fprintf(&cfg, "\n# %s\n[project.%s]\nname = %q\nharness = \"fake\"\n[[project.%s.repo]]\nname = %q\npath = %q\n", id, id, strings.ToUpper(id), id, id, filepath.Join(repos, id))
	}
	e.writeConfig(cfg.String())
	e.startDaemon()

	order := func() (ids []string, groups []string) {
		t.Helper()
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, p := range st.Projects {
			ids = append(ids, p.ID)
			groups = append(groups, p.Group)
		}
		var ps []store.Project
		e.must(api.MProjectList, nil, &ps)
		var listed []string
		for _, p := range ps {
			listed = append(listed, p.ID)
		}
		if fmt.Sprint(listed) != fmt.Sprint(ids) {
			t.Fatalf("project.list %v and status %v differ", listed, ids)
		}
		var rows []string
		for _, r := range st.Rows {
			rows = append(rows, r.Workspace.Ref())
		}
		if len(rows) != len(ids) {
			t.Fatalf("rows %v", rows)
		}
		for i, r := range rows { // one main each, in the projects' order
			if r != ids[i]+"/main" {
				t.Fatalf("rows %v follow %v", rows, ids)
			}
		}
		return ids, groups
	}
	if ids, groups := order(); fmt.Sprint(ids) != "[api blog notes shop]" || fmt.Sprint(groups) != "[   ]" {
		t.Fatalf("without [sidebar]: %v %q", ids, groups)
	}

	var res api.ProjectLayout
	e.must(api.MProjectArrange, api.ProjectArrangeParams{
		Projects: []string{"shop"},
		Groups:   []api.ProjectGroup{{Name: " Work ", Projects: []string{"notes", "api"}}},
	}, &res)
	if fmt.Sprint(res.Projects) != "[shop blog]" || len(res.Groups) != 1 || res.Groups[0].Name != "Work" || fmt.Sprint(res.Groups[0].Projects) != "[notes api]" {
		t.Fatalf("result %+v", res)
	}
	ids, groups := order()
	if fmt.Sprint(ids) != "[shop blog notes api]" || fmt.Sprint(groups) != "[  Work Work]" {
		t.Fatalf("after arrange: %v %q", ids, groups)
	}
	var again api.ProjectLayout
	e.must(api.MProjectLayout, nil, &again)
	if fmt.Sprint(again) != fmt.Sprint(res) {
		t.Fatalf("project.layout %+v, want %+v", again, res)
	}
	text, _ := os.ReadFile(e.layout.Config())
	if !strings.Contains(string(text), "[sidebar]\nprojects = [\"shop\", \"blog\"]\n\n[[sidebar.group]]\nname = \"Work\"\nprojects = [\"notes\", \"api\"]\n") ||
		!strings.Contains(string(text), "# my projects\n") || !strings.Contains(string(text), "# blog\n[project.blog]") ||
		strings.Index(string(text), "[sidebar]") > strings.Index(string(text), "[project.api]") {
		t.Fatalf("config.toml:\n%s", text)
	}

	// refused: nothing changes
	for name, q := range map[string]api.ProjectArrangeParams{
		"unknown id":     {Projects: []string{"ghost"}},
		"id twice":       {Projects: []string{"shop"}, Groups: []api.ProjectGroup{{Name: "G", Projects: []string{"shop"}}}},
		"id twice in 1":  {Projects: []string{"shop", "shop"}},
		"empty name":     {Groups: []api.ProjectGroup{{Name: "  ", Projects: []string{"shop"}}}},
		"name too long":  {Groups: []api.ProjectGroup{{Name: strings.Repeat("x", 65), Projects: []string{"shop"}}}},
		"names twice":    {Groups: []api.ProjectGroup{{Name: "G", Projects: []string{"shop"}}, {Name: "G ", Projects: []string{"blog"}}}},
		"unknown in grp": {Groups: []api.ProjectGroup{{Name: "G", Projects: []string{"ghost"}}}},
	} {
		var ae *api.Error
		if err := e.call(api.MProjectArrange, q, nil); err == nil || (!errors.As(err, &ae) && !strings.Contains(err.Error(), "-32602")) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after, _ := os.ReadFile(e.layout.Config()); string(after) != string(text) {
		t.Fatalf("a refused layout changed config.toml:\n%s", after)
	}

	// an added project goes to the end of the ungrouped ones
	extra := filepath.Join(repos, "extra")
	gitRepo(t, extra)
	e.must(api.MProjectAdd, api.ProjectAddParams{ID: "aaa", Harness: "fake", Repos: []api.ProjectRepo{{Name: "extra", Path: extra}}}, nil)
	if ids, groups := order(); fmt.Sprint(ids) != "[shop blog aaa notes api]" || fmt.Sprint(groups) != "[   Work Work]" {
		t.Fatalf("after add: %v %q", ids, groups)
	}

	// removing a project takes its id out of [sidebar], and an empty group goes
	e.must(api.MProjectRemove, api.ProjectRemoveParams{Project: "notes", Confirm: true}, nil)
	e.must(api.MProjectRemove, api.ProjectRemoveParams{Project: "api", Confirm: true}, nil)
	if ids, groups := order(); fmt.Sprint(ids) != "[shop blog aaa]" || fmt.Sprint(groups) != "[  ]" {
		t.Fatalf("after remove: %v %q", ids, groups)
	}
	text, _ = os.ReadFile(e.layout.Config())
	if strings.Contains(string(text), "notes") || strings.Contains(string(text), `"api"`) || strings.Contains(string(text), "Work") || !strings.Contains(string(text), "projects = [\"shop\", \"blog\", \"aaa\"]") {
		t.Fatalf("config.toml after remove:\n%s", text)
	}

	// back to the default order: the section goes
	e.must(api.MProjectArrange, api.ProjectArrangeParams{Projects: []string{"aaa", "blog", "shop"}}, &res)
	if text, _ = os.ReadFile(e.layout.Config()); strings.Contains(string(text), "sidebar") {
		t.Fatalf("default layout left a section:\n%s", text)
	}
}
