package tui

import (
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// Projects in the sidebar rethink: a fresh main is no row, a main with a
// session is "your folder", and a resting row says the first fact that
// applies (boards 205 and 206 of the Mac canvas, TUI README "The sidebar
// rethink").

// rest is a session that ended d ago and left a summary: its workspace
// rests, so its row carries a fact instead of a state word.
func rest(id string, d time.Duration, summary string) *store.Session {
	s := named(sess(id, "claude", "subscription", attention.Stopped, d, summary), "Sonnet 5.5", d+30*time.Minute)
	s.EndedAt = before(d)
	return s
}

// folderDay is the concept day with a conversation in shop's folder, so
// its row shows (blog's main stays fresh and hidden).
func folderDay() []projSpec {
	ps := conceptDay()
	for pi := range ps {
		for wi := range ps[pi].ws {
			w := &ps[pi].ws[wi]
			if ps[pi].id == "shop" && w.name == "main" {
				w.sess = rest("m1", 26*time.Hour, "Bumped the lockfile and ran the cart tests.")
				w.transcript = tr(kP, "Bump the lockfile and run the cart tests.", kT, "Run npm test -- cart", kM, "Bumped the lockfile and ran the cart tests.", kTE, "end_turn", kS, "harness exited (0)")
				w.repos[0].Changed = 3
			}
		}
	}
	return ps
}

// factsDay is one project with a row for every fact a resting row can say,
// in the order of the priority: your folder with its change, an open pull
// request with each checks word, overlaps, landed, the size of the change,
// the age alone, and a row nobody touched for nine days.
func factsDay() []projSpec {
	folder := conceptRepo("shop", "main", "main", 0, 36, 7)
	folder.Changed = 4
	pr := func(ws string, n int, checks string, add, del int) []store.WorkspaceRepo {
		return []store.WorkspaceRepo{withPR(conceptRepo("shop", ws, "sulky/"+ws, 2, add, del), n, "open", checks)}
	}
	running := named(sess("f1", "claude", "subscription", attention.Running, 40*time.Second, "⚙ Run go test ./cart/..."), "Sonnet 5.5", 20*time.Minute)
	return []projSpec{{id: "shop", name: "shop", ws: []wsSpec{
		{name: "main", kind: "main", port: 10000, repos: []store.WorkspaceRepo{folder},
			sess: rest("f0", 12*time.Minute, "Bumped the lockfile and ran the cart tests.")},
		{name: "cart-tax", title: "Tax on discounted items", kind: "worktree", port: 10010, repos: []store.WorkspaceRepo{conceptRepo("shop", "cart-tax", "sulky/cart-tax", 1, 8, 2)}, sess: running},
		{name: "pr-ok", title: "Round tax per order", kind: "worktree", port: 10020, repos: pr("pr-ok", 44, "success", 48, 6),
			sess: rest("f2", 2*time.Hour, "Rounding happens once in orderTotal() now.")},
		{name: "pr-failing", title: "New facet panel", kind: "worktree", port: 10030, repos: pr("pr-failing", 45, "failure", 41, 17),
			sess: rest("f3", 5*time.Hour, "The facet panel is in place.")},
		{name: "pr-pending", title: "Instant search", kind: "worktree", port: 10040, repos: pr("pr-pending", 46, "pending", 120, 33),
			sess: rest("f4", 20*time.Minute, "Pushed the search page.")},
		{name: "overlap", title: "Shipping rates", kind: "worktree", port: 10050, repos: []store.WorkspaceRepo{conceptRepo("shop", "overlap", "sulky/overlap", 3, 10, 2)},
			sess: rest("f5", time.Hour, "Added the rate table."), overlapsWith: "shop/diff-only"},
		{name: "landed", title: "Coupon endpoint", kind: "worktree", port: 10060,
			repos: []store.WorkspaceRepo{landed(withPR(conceptRepo("shop", "landed", "sulky/coupon-api", 0, 0, 0), 41, "merged", ""))},
			sess:  rest("f6", 3*time.Hour, "The coupon endpoint is in and covered by tests.")},
		{name: "diff-only", title: "Tax on gift cards", kind: "worktree", port: 10070, repos: []store.WorkspaceRepo{conceptRepo("shop", "diff-only", "sulky/diff-only", 2, 212, 40)},
			sess: rest("f7", 3*time.Hour, "Gift cards are taxed at the order's rate.")},
		{name: "quiet", title: "Spike: cart cache", kind: "worktree", port: 10080, repos: []store.WorkspaceRepo{conceptRepo("shop", "quiet", "sulky/quiet", 0, 0, 0)}, age: 2 * 24 * time.Hour},
		{name: "stale", title: "Old banner experiment", kind: "worktree", port: 10090, repos: []store.WorkspaceRepo{conceptRepo("shop", "stale", "sulky/stale", 1, 8, 2)},
			sess: rest("f8", 9*24*time.Hour, "Tried a sticky banner.")},
	}}}
}

func init() {
	scenes = append(scenes,
		scene{id: "overview-folder-hidden", group: "Overview", title: "A project whose folder nothing ran in: no main row, only the facts line (on main · clean) under the project", cols: 100, rows: 30,
			data: conceptDay, concept: true, setup: func(t *testing.T, m *Model) { pickHeader(m, "shop") }},
		scene{id: "overview-folder", group: "Overview", title: "Once an agent has talked in the folder its row shows, first, named your folder; the facts line says on main · 3 changed", cols: 100, rows: 30,
			data: folderDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/main") }},
		scene{id: "overview-facts", group: "Overview", title: "What a resting row says first: an open pull request with its checks (ok, failing, pending), overlaps, landed, the size of the change, the age alone; a row untouched for a week is dim (its title)", cols: 100, rows: 30,
			data: factsDay, concept: true, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/pr-ok") }},
	)
}
