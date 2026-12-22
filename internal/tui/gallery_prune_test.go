package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// The Prune screen (W; board 927): workspace.prune as a report across
// the staged projects, and workspace.purge listing the archives that are
// old enough. The report is the same one whatever the age: the fake does
// not read the ages, only the project, stop and apply.

// pruneStaged is the report: four workspaces go (the fourth stops its
// agent), two stay.
func pruneStaged() []api.PruneItem {
	return []api.PruneItem{
		{Workspace: "shop/coupon-api", Reason: "pull request merged"},
		{Workspace: "blog/old-banner", Reason: "branch merged into base"},
		{Workspace: "shop/spike-x", Reason: "never committed, unused for 21d"},
		{Workspace: "shop/search-ui", Reason: "pull request merged", Stops: true},
		{Workspace: "shop/cart-tax", Reason: "branch merged", Keep: "agent working"},
		{Workspace: "infra/promo", Keep: "commits not merged in web"},
	}
}

// pruneReport is workspace.prune: nothing without an age (the Git view's
// read of the orphans), else the staged report of the project asked for,
// with stop off keeping the agent that waits, with only just those refs,
// and with apply done.
func (g *galleryConn) pruneReport(q api.WorkspacePruneParams) api.WorkspacePruneResult {
	if q.OlderThan == "" {
		return api.WorkspacePruneResult{}
	}
	res := api.WorkspacePruneResult{Applied: q.Apply, Orphans: []string{"~/.sulky/worktrees/shop/tmp-1/web"}}
	for _, it := range pruneStaged() {
		if q.Project != "" && !strings.HasPrefix(it.Workspace, q.Project+"/") {
			continue
		}
		if len(q.Only) > 0 && !slices.Contains(q.Only, it.Workspace) {
			continue
		}
		if it.Stops && !q.Stop {
			it.Stops, it.Keep = false, "session active"
		}
		if q.Apply && it.Keep == "" {
			it.Done = true
		}
		res.Items = append(res.Items, it)
	}
	return res
}

// purgeStaged are the archives a purge can list: three of shop's.
func purgeStaged() []api.PurgeItem {
	return []api.PurgeItem{
		{ID: "shop-arch-checkout-v1", Workspace: "shop/checkout-v1", Title: "Checkout page v1", ArchivedAt: archivedOn(11, 14, 12, 0), Runs: 2,
			Branches: []api.PurgeBranch{{Repo: "shop/site", Branch: "sulky/checkout-v1", State: "deleted"}}},
		{ID: "shop-arch-price-fix", Workspace: "shop/price-fix", Title: "Fix rounded prices", ArchivedAt: archivedOn(11, 10, 12, 0), Runs: 1,
			Branches: []api.PurgeBranch{{Repo: "shop/site", Branch: "sulky/price-fix", State: "kept"}}},
		{ID: "shop-arch-cart-icons", Workspace: "shop/cart-icons", Title: "Cart icons", ArchivedAt: archivedOn(11, 2, 12, 0), Runs: 3,
			Branches: []api.PurgeBranch{{Repo: "shop/site", Branch: "sulky/cart-icons", State: "unknown"}}},
	}
}

// purgeList is workspace.purge without confirm: the staged archives still
// archived that match the filter, the most recently archived first.
func (g *galleryConn) purgeList(q api.WorkspacePurgeParams) []api.PurgeItem {
	out := []api.PurgeItem{}
	for _, it := range purgeStaged() {
		if q.Project != "" && !strings.HasPrefix(it.Workspace, q.Project+"/") {
			continue
		}
		if !q.All && it.ArchivedAt >= q.ArchivedBefore {
			continue
		}
		if !slices.ContainsFunc(g.archived["shop"], func(w store.Workspace) bool { return w.ID == it.ID }) { // purged since
			continue
		}
		out = append(out, it)
	}
	return out
}

// pruneScene opens the screen from the Git view across every project, on
// the day the staged archives are 30 days old or more (board 927); keys
// go on from there.
func pruneScene(keys ...string) func(t *testing.T, m *Model) {
	return func(t *testing.T, m *Model) {
		m.now = func() time.Time { return galleryNow.AddDate(0, 0, 7) }
		key(t, m, "3", "W")
		key(t, m, keys...)
	}
}

func init() {
	scenes = append(scenes,
		scene{id: "prune", group: "Prune", title: "W: the Prune screen, the app's report; the purge section off, the default (board 927)", cols: 100, rows: 20,
			data: conceptDay, concept: true, archive: true, setup: pruneScene()},
		scene{id: "prune-purge", group: "Prune", title: "u: also purge old archives, each listed with its day, runs and branches (board 927)", cols: 100, rows: 24,
			data: conceptDay, concept: true, archive: true, setup: pruneScene("u")},
		scene{id: "prune-confirm", group: "Prune", title: "enter with the purge on: a line for each step, then one question; only y confirms (board 927)", cols: 100, rows: 24,
			data: conceptDay, concept: true, archive: true, setup: pruneScene("u", "enter")},
		scene{id: "prune-confirm-off", group: "Prune", title: "enter with the purge off: one line, y or enter (board 927)", cols: 100, rows: 20,
			data: conceptDay, concept: true, archive: true, setup: pruneScene("enter")},
		scene{id: "prune-age", group: "Prune", title: "a: the age 14d to 30d, stop off keeps the agent that waits (board 927)", cols: 100, rows: 20,
			data: conceptDay, concept: true, archive: true, setup: pruneScene("a", "s")},
		scene{id: "prune-none", group: "Prune", title: "b to 90d: no archive that old, enter only prunes (board 927)", cols: 100, rows: 20,
			data: conceptDay, concept: true, archive: true, setup: pruneScene("u", "b")},
	)
}
