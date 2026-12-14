package attention

import (
	"fmt"
	"sort"
	"strings"
)

// Rollup returns the most urgent state (§7.2); "" for no states.
func Rollup(states []string) string {
	best := ""
	for _, s := range states {
		if s == "" {
			continue
		}
		if best == "" || rank(s) < rank(best) {
			best = s
		}
	}
	return best
}

func rank(s string) int {
	if p, ok := Priority[s]; ok {
		return p
	}
	return len(Priority)
}

// counterLabels in display order.
var counterLabels = []struct{ state, label string }{
	{Running, "running"},
	{NeedsApproval, "approval"},
	{AwaitingInput, "waiting"},
	{RateLimited, "rate-limited"},
	{Stalled, "stalled"},
	{Error, "error"},
	{SetupFailed, "setup failed"},
	{External, "external"},
}

// CountLabel renders counters like "3 running · 1 approval · 1 waiting".
func CountLabel(states []string) string {
	n := map[string]int{}
	for _, s := range states {
		n[s]++
	}
	var parts []string
	for _, c := range counterLabels {
		if n[c.state] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[c.state], c.label))
		}
	}
	return strings.Join(parts, " · ")
}

// InboxItem is the minimal shape needed for ordering.
type InboxItem interface {
	InboxState() string
	InboxSince() int64
}

// SortInbox orders by priority, then longest waiting first (§7.3).
func SortInbox[T InboxItem](items []T) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := rank(items[i].InboxState()), rank(items[j].InboxState())
		if ri != rj {
			return ri < rj
		}
		return items[i].InboxSince() < items[j].InboxSince()
	})
}
