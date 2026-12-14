package daemon

import (
	"errors"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// summarize lists every project it is given, in that order and with its
// group, also one that has no workspace row.
func TestSummarizeListsEveryProject(t *testing.T) {
	shop, blog, empty := store.Project{ID: "shop", Name: "Shop"}, store.Project{ID: "blog", Name: "Blog"}, store.Project{ID: "empty", Name: "Empty"}
	rows := []store.BoardRow{
		{Project: blog, Workspace: store.Workspace{ProjectID: "blog", Name: "main"}},
		{Project: shop, Workspace: store.Workspace{ProjectID: "shop", Name: "main"}},
	}
	layout := config.Sidebar{Projects: []string{"empty"}, Group: []config.SidebarGroup{{Name: "Work", Projects: []string{"blog", "shop"}}}}
	sum := summarize([]store.Project{empty, blog, shop}, rows, nil, layout)
	if len(sum) != 3 || sum[0].ID != "empty" || sum[0].Group != "" || sum[0].Counts == nil || sum[1].ID != "blog" || sum[1].Group != "Work" || sum[2].Group != "Work" {
		t.Fatalf("summary: %+v", sum)
	}
}

// checkArrange refuses with the message ids a client can say itself.
func TestCheckArrangeMessages(t *testing.T) {
	cfg := &config.Config{Project: map[string]config.Project{"a": {}, "b": {}}}
	group := func(name string, ids ...string) api.ProjectGroup { return api.ProjectGroup{Name: name, Projects: ids} }
	for _, c := range []struct {
		q    api.ProjectArrangeParams
		want string
		args map[string]string
	}{
		{api.ProjectArrangeParams{Projects: []string{"x"}}, msg.ArrangeUnknownProject, map[string]string{"project": "x"}},
		{api.ProjectArrangeParams{Projects: []string{"a"}, Groups: []api.ProjectGroup{group("G", "a")}}, msg.ArrangeProjectTwice, map[string]string{"project": "a"}},
		{api.ProjectArrangeParams{Groups: []api.ProjectGroup{group(" ", "a")}}, msg.ArrangeGroupEmpty, nil},
		{api.ProjectArrangeParams{Groups: []api.ProjectGroup{group(strings.Repeat("x", 65), "a")}}, msg.ArrangeGroupTooLong, map[string]string{"max": "64"}},
		{api.ProjectArrangeParams{Groups: []api.ProjectGroup{group("G", "a"), group("G ", "b")}}, msg.ArrangeGroupTwice, map[string]string{"name": "G"}},
	} {
		_, err := checkArrange(cfg, c.q)
		var ae *api.Error
		if !errors.As(err, &ae) || ae.Msg == nil || ae.Msg.ID != c.want {
			t.Errorf("%+v: %v", c.q, err)
			continue
		}
		for k, v := range c.args {
			if ae.Msg.Args[k] != v {
				t.Errorf("%s: arg %s = %q, want %q", c.want, k, ae.Msg.Args[k], v)
			}
		}
	}
	l, err := checkArrange(cfg, api.ProjectArrangeParams{Projects: []string{"b"}, Groups: []api.ProjectGroup{group(" G ", "a")}})
	if err != nil || len(l.Group) != 1 || l.Group[0].Name != "G" {
		t.Fatalf("valid layout: %+v %v", l, err)
	}
}
