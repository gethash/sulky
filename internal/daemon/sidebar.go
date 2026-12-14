package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// The order of the projects and their groups is config.toml's [sidebar]
// (internal/config/sidebar.go). The store stays free of it: it lists
// projects by id, and the daemon puts what it hands to clients in layout
// order.

// layoutResult is the layout as clients get it.
func layoutResult(cfg *config.Config) api.ProjectLayout {
	l := cfg.Layout()
	out := api.ProjectLayout{Projects: l.Projects, Groups: make([]api.ProjectGroup, 0, len(l.Group))}
	for _, g := range l.Group {
		out.Groups = append(out.Groups, api.ProjectGroup{Name: g.Name, Projects: g.Projects})
	}
	return out
}

// projectRank gives each project id its place in the layout; an id the
// config does not know (a reload in between) ranks after all of them.
func projectRank(cfg *config.Config) func(id string) int {
	order := cfg.ProjectOrder()
	return func(id string) int {
		if i := slices.Index(order, id); i >= 0 {
			return i
		}
		return len(order)
	}
}

// projects lists the active projects in layout order.
func (d *Daemon) projects() ([]store.Project, error) {
	ps, err := d.store.Projects()
	if err != nil {
		return nil, err
	}
	rank := projectRank(d.config())
	slices.SortStableFunc(ps, func(a, b store.Project) int { return rank(a.ID) - rank(b.ID) })
	return ps, nil
}

// board lists the workspaces with their sessions, projects in layout order
// and each project's workspaces as the store has them.
func (d *Daemon) board() ([]store.BoardRow, error) {
	rows, err := d.store.Board()
	if err != nil {
		return nil, err
	}
	rank := projectRank(d.config())
	slices.SortStableFunc(rows, func(a, b store.BoardRow) int { return rank(a.Project.ID) - rank(b.Project.ID) })
	return rows, nil
}

// projectArrange replaces [sidebar] with the layout a client sends.
func (d *Daemon) projectArrange(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectArrangeParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	err := config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		parsed, err := config.Parse(cfg)
		if err != nil {
			return nil, err
		}
		layout, err := checkArrange(parsed, q)
		if err != nil {
			return nil, err
		}
		return config.SetSidebarText(cfg, layout)
	})
	if err != nil {
		return nil, err
	}
	reloadErr := d.reload()
	return layoutResult(d.config()), reloadErr
}

// checkArrange refuses what no layout can be made of and returns what to
// write.
func checkArrange(cfg *config.Config, q api.ProjectArrangeParams) (config.Sidebar, error) {
	refuse := func(text string, m *msg.Message) error {
		return &api.Error{Code: acp.CodeInvalidParams, Message: text, Msg: m}
	}
	seen := map[string]bool{}
	check := func(ids []string) error {
		for _, id := range ids {
			_, known := cfg.Project[id]
			switch {
			case !known:
				return refuse(fmt.Sprintf("no project %q", id), msg.New(msg.ArrangeUnknownProject, "project", id))
			case seen[id]:
				return refuse(fmt.Sprintf("project %q is in the layout twice", id), msg.New(msg.ArrangeProjectTwice, "project", id))
			}
			seen[id] = true
		}
		return nil
	}
	if err := check(q.Projects); err != nil {
		return config.Sidebar{}, err
	}
	out := config.Sidebar{Projects: q.Projects}
	names := map[string]bool{}
	for _, g := range q.Groups {
		name := strings.TrimSpace(g.Name)
		switch {
		case name == "":
			return out, refuse("a group needs a name", msg.New(msg.ArrangeGroupEmpty))
		case utf8.RuneCountInString(name) > config.MaxGroupName:
			return out, refuse(fmt.Sprintf("group name %q is longer than %d characters", name, config.MaxGroupName), msg.New(msg.ArrangeGroupTooLong, "name", name, "max", fmt.Sprint(config.MaxGroupName)))
		case names[name]:
			return out, refuse(fmt.Sprintf("there are two groups named %q", name), msg.New(msg.ArrangeGroupTwice, "name", name))
		}
		names[name] = true
		if err := check(g.Projects); err != nil {
			return out, err
		}
		out.Group = append(out.Group, config.SidebarGroup{Name: name, Projects: g.Projects})
	}
	return out, nil
}
