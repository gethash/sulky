package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/workspace"
)

// An edit's lines can be named only when it is its finished turn's one
// edit of its one file, and the turn's start is in view.
func TestEditCalls(t *testing.T) {
	edit := func(seq int64, id string, files ...string) attention.Entry {
		e := attention.Entry{Seq: seq, Kind: kT, ToolKind: "edit", ToolCallID: id, ToolStatus: "completed"}
		for _, f := range files {
			e.Files = append(e.Files, acp.Location{Path: f})
		}
		return e
	}
	failed := edit(8, "failed", "/r/d.go")
	failed.ToolStatus = "failed"
	entries := []attention.Entry{
		edit(1, "cut", "/r/a.go"), // its turn began before the entries
		{Seq: 2, Kind: kTE},
		{Seq: 3, Kind: kP},
		edit(4, "one", "/r/a.go"),
		edit(5, "twice-1", "/r/b.go"),
		edit(6, "twice-2", "/r/b.go"),
		edit(7, "two-files", "/r/c.go", "/r/e.go"),
		failed,
		edit(9, "one", "/r/a.go"), // the same call again
		{Seq: 10, Kind: kTE},
		{Seq: 11, Kind: kP},
		edit(12, "errored", "/r/a.go"),
		{Seq: 13, Kind: attention.KindError},
		{Seq: 14, Kind: kP},
		edit(15, "running", "/r/a.go"),
	}
	want := map[string]editCall{"one": {turn: 10, path: "/r/a.go"}}
	if got := editCalls(entries); !reflect.DeepEqual(got, want) {
		t.Fatalf("edit calls %+v, want %+v", got, want)
	}
	if !hasCounts("Edit a.go +3 −1") || !hasCounts("Edit a.go -2") || hasCounts("Edit a.go") || hasCounts("Edit +") {
		t.Fatal("hasCounts")
	}
}

// The trail's edits show the lines the daemon counted for their turn and
// file ("+12 −3"), fetched once per finished turn and again once a turn
// ended; another session's turn or another turn of the file shows nothing.
func TestEditLineCounts(t *testing.T) {
	m, r := conceptModel(t, rewindDay())
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	_, turns := stagedRun(roundTaxTurns, time.Hour)
	r.galleryConn.diffs["shop/round-tax"] = []workspace.RepoDiff{{Repo: "shop", TurnLines: []workspace.TurnLines{
		{Path: "src/cart/tax.ts", Turn: turns[6].Seq, Session: "r1", Added: 12, Deleted: 3},
		{Path: "test/cart/cart.test.ts", Turn: turns[6].Seq, Session: "r1", Deleted: 2},
		{Path: "src/cart/total.ts", Turn: turns[6].Seq, Session: "r0", Added: 9},   // another session's seq
		{Path: "test/fixtures/totals.json", Turn: turns[5].Seq + 1, Session: "r1"}, // not the turn that edited it
	}}}
	pick(m, "inbox", "shop/round-tax")
	drive(t, m, m.afterSelection(), 0)
	v := plain(m)
	for _, want := range []string{"Edit src/cart/tax.ts +12 −3", "Edit test/cart/cart.test.ts −2"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q:\n%s", want, v)
		}
	}
	for _, line := range strings.Split(v, "\n") {
		if (strings.Contains(line, "Edit src/cart/total.ts") || strings.Contains(line, "totals.json")) && strings.ContainsAny(line, "+−") {
			t.Fatalf("counts that are not the edit's: %q", line)
		}
	}
	p := r.find(api.MWorkspaceDiff)
	if len(p) != 1 || !strings.Contains(p[0], `"scope":"session"`) || !strings.Contains(p[0], `"session":"r1"`) || !strings.Contains(p[0], `"provenance":true`) {
		t.Fatalf("workspace.diff calls %v", p)
	}
	drive(t, m, m.afterSelection(), 0)
	if p := r.find(api.MWorkspaceDiff); len(p) != 1 {
		t.Fatalf("asked again without a new turn: %v", p)
	}
	// A turn ends: asked again once its end snapshot is in.
	var timers []time.Duration
	var fire []func(time.Time) tea.Msg
	m.after = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		timers, fire = append(timers, d), append(fire, fn)
		return nil
	}
	last := m.transcripts["r1"].lastSeq
	m.Update(eventMsg{api.Event{Type: bus.SessionEvent, SessionID: "r1", Data: supervisor.SessionEventData{Seq: last + 1, Kind: attention.KindTurnEnd, Text: "end_turn"}}})
	if !slices.Equal(timers, []time.Duration{time.Second, turnsLate}) {
		t.Fatalf("reloads after a turn end: %v", timers)
	}
	for i, fn := range fire {
		_, cmd := m.Update(fn(time.Now()))
		drive(t, m, cmd, 0)
		if p := r.find(api.MWorkspaceDiff); len(p) != 2+i {
			t.Fatalf("reload %d: workspace.diff calls %v", i+1, p)
		}
	}
}

// Behind a symlink the harness names an edit's file under the resolved
// folder (/private/tmp/… for /tmp/…): the counts key both forms.
func TestTurnLinesBehindSymlink(t *testing.T) {
	got := turnLinesOf([]workspace.RepoDiff{{Path: "/tmp/shop", RealPath: "/private/tmp/shop", TurnLines: []workspace.TurnLines{
		{Path: "a.txt", Turn: 4, Session: "s1", Added: 2, Deleted: 1},
	}}}, "s1")
	for _, p := range []string{"/tmp/shop/a.txt", "/private/tmp/shop/a.txt"} {
		if got[4][p] != [2]int{2, 1} {
			t.Fatalf("%s: %v", p, got)
		}
	}
}
