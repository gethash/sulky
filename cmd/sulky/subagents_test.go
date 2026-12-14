package main

import (
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// TestOrderSubagents: a child comes directly after its parent, in start
// order, whatever order the list has; subagents without a known parent
// come last.
func TestOrderSubagents(t *testing.T) {
	sub := func(id, parent string, depth int) api.Subagent {
		return api.Subagent{ID: id, Parent: parent, Depth: depth}
	}
	in := []api.Subagent{
		sub("a", "", 1), sub("b", "", 1), sub("a1", "a", 2), sub("b1", "b", 2),
		sub("a2", "a", 2), sub("a1x", "a1", 3), sub("lost", "gone", 2),
	}
	var ids []string
	for _, a := range orderSubagents(in) {
		ids = append(ids, a.ID)
	}
	if got, want := strings.Join(ids, " "), "a a1 a1x a2 b b1 lost"; got != want {
		t.Fatalf("order %s, want %s", got, want)
	}
	if len(orderSubagents(nil)) != 0 {
		t.Fatal("nothing in, nothing out")
	}
}
