package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// groupsDay is conceptDay with the person's order and groups (board 112):
// shop, blog and website ungrouped; Work holds infra and api; Private
// holds recipes.
func groupsDay() []projSpec {
	ps := conceptDay()
	for i := range ps {
		if ps[i].id == "infra" {
			ps[i].group = "Work"
		}
	}
	idle := func(id string) projSpec {
		return projSpec{id: id, name: id, ws: []wsSpec{
			{name: "main", kind: "main", port: 10300, repos: []store.WorkspaceRepo{conceptRepo(id, "main", "main", 0, 0, 0)}},
		}}
	}
	api := named(sess("g1", "claude", "subscription", attention.Running, time.Minute, "⚙ Run go test ./..."), "Sonnet 5.5", time.Hour)
	apiProj := projSpec{id: "api", name: "api", group: "Work", ws: []wsSpec{
		{name: "main", kind: "main", port: 10400, repos: []store.WorkspaceRepo{conceptRepo("api", "main", "main", 0, 0, 0)}, sess: api,
			transcript: tr(kP, "Run the tests.", kT, "Run go test ./...")},
	}}
	recipes := idle("recipes")
	recipes.group = "Private"
	return append(ps, idle("website"), apiProj, recipes)
}

// foldedProjects folds every project but shop, as the boards draw them.
func foldedProjects(t *testing.T, m *Model) {
	for _, id := range []string{"blog", "website", "infra", "api", "recipes"} {
		pickHeader(m, id)
		key(t, m, "space")
	}
	pickHeader(m, "shop")
}

func pickGroup(m *Model, name string) {
	for i, it := range m.items {
		if it.groupHead && it.group == name {
			m.sel = i
			return
		}
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "overview-groups", group: "Groups", title: "Projects: the ungrouped projects, then each group under its header; Private folded (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickHeader(m, "shop")
			}},
		scene{id: "overview-groups-open", group: "Groups", title: "Every group open: a group's projects stand two cells in, with their workspaces (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) { pickHeader(m, "api") }},
		scene{id: "overview-groups-folded", group: "Groups", title: "Both groups folded to their header line (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				for _, g := range []string{"Work", "Private"} {
					pickGroup(m, g)
					key(t, m, "space")
				}
				pickHeader(m, "shop")
			}},
		scene{id: "overview-move", group: "Groups", title: "J on the last ungrouped project: it crosses Work's header and is the group's first (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickHeader(m, "website")
				key(t, m, "J")
			}},
		scene{id: "overview-move-last", group: "Groups", title: "K on the last project of Private: it goes up into Work, and Private is gone (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickHeader(m, "recipes")
				key(t, m, "K")
			}},
		scene{id: "overview-group-name", group: "Groups", title: "G on a project: the group's name is asked for in the footer's place (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickHeader(m, "blog")
				key(t, m, "G")
			}},
		scene{id: "overview-group-made", group: "Groups", title: "enter: the group stands first among the groups, with the project (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickHeader(m, "blog")
				key(t, m, "G")
				typeText(m, "Content")
				key(t, m, "enter")
			}},
		scene{id: "overview-group-selected", group: "Groups", title: "A group's header selected: its own keys lead the footer (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickGroup(m, "Work")
			}},
		scene{id: "overview-group-rename", group: "Groups", title: "e on a group's header: the name is asked for, the old one in the field (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickGroup(m, "Work")
				key(t, m, "e")
			}},
		scene{id: "overview-group-ungrouped", group: "Groups", title: "G on a header: the group goes, its projects join the ungrouped ones (board 112)", cols: 80, rows: 44,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) {
				foldedProjects(t, m)
				pickGroup(m, "Private")
				key(t, m, "space")
				pickGroup(m, "Work")
				key(t, m, "G")
			}},
		scene{id: "overview-groups-wide", group: "Groups", title: "A group's header at 140 columns: its pane lists the projects (board 112)", cols: 140, rows: 40,
			data: groupsDay, concept: true, setup: func(t *testing.T, m *Model) { pickGroup(m, "Work") }},
	)
}
