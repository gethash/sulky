package tui

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// m on a project's line opens its options: agent workspaces cycles
// propose, start and off with a hint each; start where the project asks
// for approvals is allowed and says who still proposes; enter writes it
// with project.update as `sulky project set` does; esc and an unchanged
// enter send nothing.
func TestProjectForm(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickHeader(m, "shop")
	if v := plain(m); !strings.Contains(v, "m options") {
		t.Errorf("the project's line offers m:\n%s", v)
	}
	key(t, m, "m")
	if m.view != viewOptions || m.picker == nil || m.picker.project == nil {
		t.Fatalf("m on a project's line opens its options: view %v", m.view)
	}
	steps := []struct {
		key  string
		want []string
	}{
		{"", []string{"Project options · shop", "agent Claude Code · approvals = \"ask\"", "Agent workspaces  ‹ propose ›", "waits in Needs you until you start it (y) or decline it (x)", "enter save"}},
		{"l", []string{"‹ start ›", "with approvals = \"ask\", an agent whose tools run without asking (OpenCode) still proposes"}},
		{"l", []string{"‹ off ›", "agents get no tools to start workspaces"}},
		{"l", []string{"‹ propose ›"}},
		{"h", []string{"‹ off ›"}},
	}
	for _, s := range steps {
		if s.key != "" {
			key(t, m, s.key)
		}
		v := plain(m)
		for _, want := range s.want {
			if !strings.Contains(v, want) {
				t.Errorf("after %q: missing %q:\n%s", s.key, want, v)
			}
		}
	}
	key(t, m, "esc")
	if m.view != viewOverview || len(r.find(api.MProjectUpdate)) != 0 {
		t.Fatalf("esc closes without a write: view %v", m.view)
	}

	key(t, m, "m", "enter")
	if m.flash != "nothing changed" || len(r.find(api.MProjectUpdate)) != 0 {
		t.Errorf("an unchanged enter writes nothing: flash %q", m.flash)
	}

	key(t, m, "m", "l", "enter")
	var q api.ProjectUpdateParams
	if !lastRec(r, api.MProjectUpdate, &q) {
		t.Fatal("enter sent no project.update")
	}
	if q.Project != "shop" || q.AgentWorkspaces == nil || *q.AgentWorkspaces != "start" || q.Approvals != nil || q.Confirm {
		t.Errorf("project.update %+v", q)
	}
	if m.view != viewOverview || m.flash != "shop: agent_workspaces = start – an agent whose tools run without asking still proposes" {
		t.Errorf("view %v, flash %q", m.view, m.flash)
	}

	// Without approvals = "ask", start says nothing more.
	c := r.configs["shop"]
	c.Approvals, c.AgentWorkspaces = "", "start"
	r.configs["shop"] = c
	key(t, m, "m")
	if v := plain(m); !strings.Contains(v, "‹ start ›") || !strings.Contains(v, "an agent starts its workspaces at once") || strings.Contains(v, "still proposes") {
		t.Errorf("start without approvals = \"ask\":\n%s", v)
	}
	key(t, m, "esc")
}

// The second row is max_agent_workspaces: its hint follows the first
// row's value, the last value is no limit (0), and a limit set by hand
// joins the values.
func TestProjectFormLimit(t *testing.T) {
	m, r := conceptModel(t, planDay())
	pickHeader(m, "shop")
	key(t, m, "m")
	steps := []struct {
		key  string
		want []string
	}{
		{"", []string{"Workspace limit   ‹ 3 ›", "counts under start only: with propose"}},
		{"l", []string{"an agent starts at most 3 at once; the next waits in Needs you"}}, // agent_workspaces → start
		{"j", nil},
		{"l", []string{"‹ 4 ›", "at most 4 at once"}},
		{"l", nil},
		{"l", []string{"‹ 10 ›"}},
		{"l", []string{"‹ no limit ›", "as many workspaces at once as it likes"}},
	}
	for _, s := range steps {
		if s.key != "" {
			key(t, m, s.key)
		}
		v := plain(m)
		for _, want := range s.want {
			if !strings.Contains(v, want) {
				t.Errorf("after %q: missing %q:\n%s", s.key, want, v)
			}
		}
	}
	key(t, m, "enter")
	var q api.ProjectUpdateParams
	if !lastRec(r, api.MProjectUpdate, &q) {
		t.Fatal("enter sent no project.update")
	}
	if q.MaxAgentWorkspaces == nil || *q.MaxAgentWorkspaces != 0 || q.AgentWorkspaces == nil || *q.AgentWorkspaces != "start" {
		t.Errorf("project.update %+v", q)
	}
	if !strings.Contains(m.flash, "max_agent_workspaces = 0") {
		t.Errorf("flash %q", m.flash)
	}

	c := r.configs["shop"]
	c.MaxAgentWorkspaces = 7
	r.configs["shop"] = c
	key(t, m, "m")
	if v := plain(m); !strings.Contains(v, "‹ 7 ›") || !strings.Contains(v, "5 · 7 · 10") {
		t.Errorf("a limit set by hand:\n%s", v)
	}
}
