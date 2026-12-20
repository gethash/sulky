package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/gethash/sulky/internal/store"
)

// What a workspace row in Projects says about its workspace besides the
// state: the folder's own name, the fact in the accessory slot and the dim
// of a row nobody touched for a week. The app's sidebar follows the same
// priority.

// folderTitle is what main is called: it is the person's project folder,
// not an agent's workspace. A title the person gave it wins.
const folderTitle = "your folder"

// staleAfter is how long without activity dims a row's title.
const staleAfter = 7 * 24 * time.Hour

// freshMain is a main workspace nothing ever ran in: Projects leaves it
// out until an agent has talked there; the Board and Needs you keep it.
func freshMain(it item) bool { return it.ws.Kind == store.KindMain && it.session == nil }

// lastActivity is when something last happened in a workspace (unix ms):
// the latest of its session's state_since and ended_at, the workspace's
// state_since and created_at, and a pull request's pr_since.
func lastActivity(it item) int64 {
	t := max(it.ws.StateSince, it.ws.CreatedAt)
	if s := it.session; s != nil {
		t = max(t, s.StateSince, s.EndedAt)
	}
	for _, r := range it.ws.Repos {
		t = max(t, r.PRSince)
	}
	return t
}

// stale: nothing happened in the workspace for seven days. A row without
// any time is not stale.
func stale(it item, now time.Time) bool {
	t := lastActivity(it)
	if t == 0 {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	return now.Sub(time.UnixMilli(t)) >= staleAfter
}

// rowFact is the fact in a resting workspace's accessory slot, the first
// that applies: overlaps N, an open pull request with its checks, landed,
// the size of the change. "" when none does (the age stands alone). The
// text is plain; styled is the same with the checks word in its colour.
func rowFact(it item) (text, styled string) {
	if len(it.conflicts) > 0 {
		text = fmt.Sprintf("overlaps %d", len(it.conflicts))
		return text, sDim.Render(text)
	}
	if n, state, checks := openPR(it.ws); n > 0 {
		text = fmt.Sprintf("#%d", n)
		styled = sDim.Render(text)
		word, style := "", sDim
		switch {
		case state == "draft":
			word = "draft"
		case checks == "success":
			word, style = "ok", sOK
		case checks == "failure":
			word, style = "failing", sErr
		case checks == "pending":
			word, style = "pending", sWarn
		}
		if word != "" {
			text += " " + word
			styled += " " + style.Render(word)
		}
		return text, styled
	}
	if wsLanded(it.ws) {
		return "landed", sDim.Render("landed")
	}
	if a, d := changeSize(it.ws); a+d > 0 {
		text = fmt.Sprintf("+%d −%d", a, d)
		return text, sDim.Render(text)
	}
	return "", ""
}

// openPR is the workspace's first open or draft pull request: its number,
// state and checks (success, failure, pending or "").
func openPR(w store.Workspace) (n int, state, checks string) {
	for _, r := range w.Repos {
		if r.PRNumber > 0 && (r.PRState == "open" || r.PRState == "draft") {
			return r.PRNumber, r.PRState, r.PRChecks
		}
	}
	return 0, "", ""
}

// changeSize is the lines added and deleted against the base, over every
// repo.
func changeSize(w store.Workspace) (added, deleted int) {
	for _, r := range w.Repos {
		added += r.Added
		deleted += r.Deleted
	}
	return added, deleted
}

// folderFacts is the facts line's head for a project: the branch the
// folder stands on and how much of it changed. "" without a main row;
// "no git" for a folder without a git repo.
func folderFacts(main *item) string {
	if main == nil {
		return ""
	}
	var branches []string
	changed, git := 0, 0
	for _, r := range main.ws.Repos {
		if !r.HasGit() {
			continue
		}
		git++
		changed += r.Changed
		if b := cmp.Or(r.Branch, "detached"); !slices.Contains(branches, b) {
			branches = append(branches, b)
		}
	}
	switch {
	case git == 0:
		return "no git"
	case changed == 0:
		return onBranches(branches) + " · clean"
	}
	return onBranches(branches) + fmt.Sprintf(" · %d changed", changed)
}

// onBranches: "on main", or "on 2 branches" when the repos differ.
func onBranches(branches []string) string {
	if len(branches) == 1 {
		return "on " + branches[0]
	}
	return fmt.Sprintf("on %d branches", len(branches))
}

// accessory is a workspace row's trailing columns: the state word and how
// long it has held (a resting row has no word: "idle" is gone), or the
// fact in the word's place and the age of the last activity. The word's
// column is 12 cells wide, the age's 4.
func accessory(it item, st string, now time.Time) string {
	if st != stateIdle {
		return stateStyle(st).Render(cell(rowWord(it, st), 12)) + fmt.Sprintf("%4s", ago(rowSince(it), now))
	}
	_, styled := rowFact(it)
	pad := strings.Repeat(" ", max(0, 12-lipgloss.Width(styled)))
	return styled + pad + fmt.Sprintf("%4s", ago(lastActivity(it), now))
}
