package tui

import (
	"cmp"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// Starting several at once (issue #21, boards 917 and 928): Y starts all
// of a planner's proposals; N takes a sidebar group or the marked
// projects.

// acceptMany is workspace.accept_proposals as the daemon answers it: an
// agent that is not installed and a project that asks before edits fail
// their own item.
func (g *galleryConn) acceptMany(b []byte) api.WorkspaceAcceptProposalsResult {
	var q api.WorkspaceAcceptProposalsParams
	json.Unmarshal(b, &q)
	ids := q.Proposals
	if q.From != "" {
		for _, e := range g.inbox {
			if e.Workspace == q.From && e.Review != nil && e.Review.Kind == api.ReviewWorkspaceProposed {
				ids = append(ids, e.Review.Proposal)
			}
		}
	}
	res := api.WorkspaceAcceptProposalsResult{Items: []api.WorkspaceAcceptProposalsItem{}}
	for _, id := range ids {
		item := api.WorkspaceAcceptProposalsItem{Proposal: id}
		for _, e := range g.inbox {
			if e.Review == nil || e.Review.Proposal != id {
				continue
			}
			if st := e.Review.Stop; g.configs[e.ProjectID].Approvals == "ask" && (st == "edits" || st == "auto") {
				item.Error = e.ProjectID + " asks before edits and commands"
				item.ErrorMsg = msg.New(msg.ProjectAsks, "project", e.ProjectID)
				break
			}
			b, _ := json.Marshal(api.WorkspaceAcceptProposalParams{Proposal: id})
			w, err := g.accept(b)
			if err != nil {
				item.Error = err.Error()
				break
			}
			item.Workspace, item.Done = w.Ref(), true
		}
		if !item.Done && item.Error == "" {
			item.Error = "no workspace proposal " + id
		}
		res.Items = append(res.Items, item)
	}
	return res
}

// manyBases are the default branches the staged projects branch from.
var manyBases = map[string]string{"docs": "develop"}

// createMany is workspace.create_many as the daemon answers it: a name an
// active workspace holds and a repo without commits fail their own item.
func (g *galleryConn) createMany(b []byte) (api.WorkspaceCreateManyResult, error) {
	var q api.WorkspaceCreateManyParams
	json.Unmarshal(b, &q)
	ids := q.Projects
	if q.Group != "" {
		for _, p := range g.status.Projects {
			if p.Group == q.Group {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) == 0 {
			return api.WorkspaceCreateManyResult{}, &api.Error{Code: api.CodeNotFound, Message: "no sidebar group " + q.Group}
		}
	}
	// The daemon's slug of the prompt's first words, shortened to two.
	name := cmp.Or(q.Name, strings.Join(strings.Split(workspaceName(q.Prompt), "-")[:2], "-"))
	res := api.WorkspaceCreateManyResult{Name: name, Items: []api.WorkspaceCreateManyItem{}, Applied: !q.DryRun}
	for _, id := range ids {
		item := api.WorkspaceCreateManyItem{Project: id}
		switch free := g.freeName(api.WorkspaceCreateParams{Project: id, Name: name}); {
		case free != "":
			item.Error = "workspace " + id + "/" + name + " exists"
			item.ErrorMsg = msg.New(msg.WorkspaceNameTaken, "name", name, "suggestion", free)
		case g.noCommits[id]:
			item.Error = id + " has no commits yet"
			item.ErrorMsg = msg.New(msg.RepoNoCommits)
		default:
			w := g.preview(api.WorkspaceCreateParams{Project: id, Name: name})
			w.Repos[0].Base = cmp.Or(manyBases[id], "main")
			item.Workspace, item.Done = &w, !q.DryRun
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// staged is the scene's gallery connection.
func staged(t *testing.T, m *Model) *galleryConn {
	t.Helper()
	switch c := m.conn.(type) {
	case *galleryConn:
		return c
	case *recConn:
		return c.galleryConn
	}
	t.Fatalf("no staged connection: %T", m.conn)
	return nil
}

// startAllDay is the planner with three open proposals: the coupon tests
// on OpenCode in Plan, the rounding fix on Codex in Edits and the facet
// docs on Claude Code; no pull request proposal, as board 917 draws it.
func startAllDay() []projSpec {
	ps := planDay()
	ps[0].ws[0].proposal = nil
	coupon := couponProposal()
	coupon.Stop = "plan"
	rounding := api.InboxReview{Kind: api.ReviewWorkspaceProposed, Proposal: "p9", Title: "Fix cart rounding", Harness: "codex", Model: "gpt-5.5-codex", Stop: "edits",
		Place: api.PlaceNew, Base: api.SpawnBaseParent, Body: "Round once per order in src/cart and fix the call sites; run npm test -- cart."}
	docs := api.InboxReview{Kind: api.ReviewWorkspaceProposed, Proposal: "p10", Title: "Facet docs", Harness: "claude", Model: "haiku",
		Place: api.PlaceNew, Base: api.SpawnBaseParent, Body: "Document the facet panel props in docs/facets.md."}
	ps[0].ws[4].wsProposals = []api.InboxReview{docs, rounding, coupon} // staged newest first
	return ps
}

// startAllOpen is Y's question, shop not asking first.
func startAllOpen(t *testing.T, m *Model) {
	projectConfig(t, m, func(c *api.ProjectConfig) { c.Approvals = "" })
	pickEntry(m, "wsproposal:p7")
	drive(t, m, m.afterSelection(), 0)
	key(t, m, "Y")
}

// manyDay is conceptDay with the group sites (blog, website, docs) and
// Work (infra, api).
func manyDay() []projSpec {
	ps := conceptDay()
	idle := func(id string) projSpec {
		return projSpec{id: id, name: id, ws: []wsSpec{
			{name: "main", kind: "main", port: 10300, repos: []store.WorkspaceRepo{conceptRepo(id, "main", "main", 0, 0, 0)}},
		}}
	}
	for i := range ps {
		switch ps[i].id {
		case "blog":
			ps[i].group = "sites"
		case "infra":
			ps[i].group = "Work"
		}
	}
	website, docs, api := idle("website"), idle("docs"), idle("api")
	website.group, docs.group, api.group = "sites", "sites", "Work"
	return append(ps, website, docs, api)
}

// manyTaken is manyDay where blog already has an active workspace named
// like the shared one.
func manyTaken() []projSpec {
	ps := manyDay()
	for i := range ps {
		if ps[i].id == "blog" {
			ps[i].ws = append(ps[i].ws, wsSpec{name: "round-shipping", title: "Round shipping", kind: "worktree", port: 10350,
				repos: []store.WorkspaceRepo{conceptRepo("blog", "round-shipping", "sulky/round-shipping", 0, 4, 0)}})
		}
	}
	return ps
}

// manyConfigs stages the agents of the projects the rows name.
func manyConfigs(g *galleryConn) {
	cfg := func(id, harness, model, stop string) {
		g.configs[id] = api.ProjectConfig{ID: id, Name: id, Harness: harness, Model: model, DefaultStop: stop, Branching: "new", Notify: true, CommitTrailer: true, SulkyTools: true, AgentPRs: "propose", AgentWorkspaces: "propose"}
	}
	cfg("blog", "codex", "gpt-5.5-codex", "")
	cfg("website", "opencode", "sonnet-5.5", "plan")
	cfg("docs", "claude", "opus", "")
}

// manyForm opens N on the projects and walks the field to the stop named.
func manyForm(t *testing.T, m *Model, field string) {
	t.Helper()
	manyConfigs(staged(t, m))
	pickHeader(m, "docs")
	key(t, m, "N")
	for range 12 {
		if m.form.targetField() == field {
			break
		}
		key(t, m, "right")
	}
	if got := m.form.targetField(); got != field {
		t.Fatalf("the project field never showed %q, last %q", field, got)
	}
}

// markProjects marks the project lines, the others folded.
func markProjects(t *testing.T, m *Model, ids ...string) {
	t.Helper()
	for _, id := range []string{"blog", "website", "docs", "infra", "api"} {
		pickHeader(m, id)
		key(t, m, "space")
	}
	for _, id := range ids {
		pickHeader(m, id)
		key(t, m, "M")
	}
}

func init() {
	typePrompt := func(t *testing.T, m *Model) {
		typeText(m, "Round shipping per order too, the same way as tax.")
		formSettle(t, m)
	}
	scenes = append(scenes,
		scene{id: "wsproposal-start-all", group: "Start several", title: "Y on a PROPOSED row: one question lists every open proposal of the planner, y starts all of them (board 917)", cols: 100, rows: 17, data: startAllDay, concept: true,
			setup: startAllOpen},
		scene{id: "wsproposal-start-all-skip", group: "Start several", title: "A row that cannot start says why and stays out: “start 2, skip 1?” (board 917)", cols: 100, rows: 17, data: startAllDay, concept: true,
			setup: func(t *testing.T, m *Model) { notInstalled(m, "codex"); startAllOpen(t, m) }},
		scene{id: "wsproposal-start-all-done", group: "Start several", title: "y: one status line (board 917)", cols: 100, rows: 8, data: startAllDay, concept: true,
			setup: func(t *testing.T, m *Model) { startAllOpen(t, m); key(t, m, "y") }},
		scene{id: "wsproposal-start-all-80", group: "Start several", title: "At 80 columns the footer offers Y while two or more are open (board 917)", cols: 80, rows: 14, data: startAllDay, concept: true,
			setup: func(t *testing.T, m *Model) { pickEntry(m, "wsproposal:p9") }},
		scene{id: "marks-projects", group: "Start several", title: "M marks a project line, as it marks workspaces; the footer says what N does with marks (board 928)", cols: 100, rows: 15, data: manyDay, concept: true,
			setup: func(t *testing.T, m *Model) { markProjects(t, m, "blog", "website") }},
		scene{id: "new-many-group", group: "Start several", title: "N: ← → walk the projects, then the sidebar groups (board 928)", cols: 100, rows: 13, data: manyDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				manyConfigs(staged(t, m))
				pickHeader(m, "docs")
				key(t, m, "N")
				formSettle(t, m)
			}},
		scene{id: "new-many-marked", group: "Start several", title: "N with marks: the marked projects, the place fixed, one row per project (board 928)", cols: 100, rows: 17, data: manyDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				manyConfigs(staged(t, m))
				markProjects(t, m, "blog", "website")
				key(t, m, "N")
				typePrompt(t, m)
			}},
		scene{id: "new-many-conflicts", group: "Start several", title: "A group: a name an active workspace holds (!) and a repo without commits (✕) are skipped, enter starts the ready one (board 928)", cols: 100, rows: 18, data: manyTaken, concept: true,
			setup: func(t *testing.T, m *Model) {
				staged(t, m).noCommits["docs"] = true
				manyForm(t, m, "group sites (3)")
				typePrompt(t, m)
			}},
		scene{id: "new-many-ready", group: "Start several", title: "All ready: enter starts in all three (board 928)", cols: 100, rows: 18, data: manyDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				manyForm(t, m, "group sites (3)")
				m.form.name = "round-shipping-2"
				typePrompt(t, m)
			}},
		scene{id: "new-many-started", group: "Start several", title: "enter: one status line per project, what was skipped says why (board 928)", cols: 100, rows: 6, data: manyTaken, concept: true,
			setup: func(t *testing.T, m *Model) {
				staged(t, m).noCommits["docs"] = true
				manyForm(t, m, "group sites (3)")
				typePrompt(t, m)
				key(t, m, "enter")
			}},
		scene{id: "new-many-started-all", group: "Start several", title: "…or one line when every project started (board 928)", cols: 100, rows: 4, data: manyDay, concept: true,
			setup: func(t *testing.T, m *Model) {
				manyForm(t, m, "group sites (3)")
				m.form.name = "round-shipping-2"
				typePrompt(t, m)
				key(t, m, "enter")
			}},
	)
}
