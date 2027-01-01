package daemon

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
	_ "modernc.org/sqlite"
)

// TestIndexPassCutAnywhere: the turns the index passes record do not
// depend on where one pass stopped and the next began. In particular a
// context report the agent sends after a turn ended, with no point at
// rest after it, reaches that turn although the pass that recorded the
// turn did not see it.
func TestIndexPassCutAnywhere(t *testing.T) {
	home := t.TempDir()
	st, err := store.Open(filepath.Join(home, "sulky.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(store.Project{ID: "p", Name: "p", Harness: "fake"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkspace(store.Workspace{ID: "w", ProjectID: "p", Name: "w", Kind: store.KindWorktree, Path: home, State: store.WSReady}); err != nil {
		t.Fatal(err)
	}
	const id = "sess"
	if err := st.CreateSession(store.Session{ID: id, WorkspaceID: "w", Harness: "fake"}); err != nil {
		t.Fatal(err)
	}
	layout := paths.Layout{Home: home}
	d := &Daemon{store: st, opts: Options{Layout: layout}, bus: bus.New(), log: slog.New(slog.DiscardHandler)}

	// The whole log, written once: two turns, each followed by the
	// agent's late report of context and cost.
	whole := filepath.Join(t.TempDir(), "events.jsonl")
	l := newSynthLog(t, whole, id)
	report := func(used, size int, cost float64) {
		l.update(t, map[string]any{"sessionUpdate": "usage_update", "used": used, "size": size,
			"cost": map[string]any{"amount": cost, "currency": "USD"}})
	}
	l.turn(t, 1, 2, 1)
	report(1200, 200000, 0.25)
	l.turn(t, 2, 2, 1)
	report(5000, 200000, 0.5)
	data, err := os.ReadFile(whole)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte("\n")) // line k holds seq k
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}

	path := layout.Events(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	pass := func(lines [][]byte) {
		t.Helper()
		if err := os.WriteFile(path, bytes.Join(lines, nil), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.indexSession(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	turns := func() []store.Turn {
		t.Helper()
		got, err := st.Turns(id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	pass(lines)
	want := turns()
	if len(want) != 2 || want[0].ContextUsed != 1200 || want[0].Cost != 0.25 || want[1].ContextUsed != 5000 || want[1].Cost != 0.5 {
		t.Fatalf("one pass over the whole log: %+v", want)
	}
	for k := 1; k < len(lines); k++ {
		if err := st.ResetSearch(); err != nil {
			t.Fatal(err)
		}
		pass(lines[:k])
		pass(lines)
		if got := turns(); !reflect.DeepEqual(got, want) {
			t.Fatalf("passes cut after seq %d:\n%+v\nwant\n%+v", k, got, want)
		}
	}
}

// TestIndexPassStateAtomicWithProgress: a pass whose last write fails
// leaves the pass state where the progress is. Were the state written
// apart from the progress, the next pass would seed its builder with a
// state from a later point than the offset it reads from.
func TestIndexPassStateAtomicWithProgress(t *testing.T) {
	home := t.TempDir()
	dbPath := filepath.Join(home, "sulky.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(store.Project{ID: "p", Name: "p", Harness: "fake"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkspace(store.Workspace{ID: "w", ProjectID: "p", Name: "w", Kind: store.KindWorktree, Path: home, State: store.WSReady}); err != nil {
		t.Fatal(err)
	}
	const id = "sess"
	if err := st.CreateSession(store.Session{ID: id, WorkspaceID: "w", Harness: "fake"}); err != nil {
		t.Fatal(err)
	}
	layout := paths.Layout{Home: home}
	d := &Daemon{store: st, opts: Options{Layout: layout}, bus: bus.New(), log: slog.New(slog.DiscardHandler)}
	path := layout.Events(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	l := newSynthLog(t, path, id)
	l.turn(t, 1, 2, 1)

	// A second connection makes the progress write fail, the last write of
	// the pass.
	other, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.Exec(`CREATE TRIGGER no_progress BEFORE INSERT ON search_progress BEGIN SELECT RAISE(ABORT, 'no progress'); END`); err != nil {
		t.Fatal(err)
	}
	if err := d.indexSession(context.Background(), id); err == nil {
		t.Fatal("the pass did not fail")
	}
	if p, err := st.IndexPassState(id); err != nil || p != (store.PassState{}) {
		t.Fatalf("pass state after a failed pass: %+v %v", p, err)
	}

	// The next pass, with the write working again, records both.
	if _, err := other.Exec(`DROP TRIGGER no_progress`); err != nil {
		t.Fatal(err)
	}
	if err := d.indexSession(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if p, err := st.IndexPassState(id); err != nil || p.Status == "" {
		t.Fatalf("pass state after the pass: %+v %v", p, err)
	}
	if turns, err := st.Turns(id); err != nil || len(turns) != 1 {
		t.Fatalf("turns: %+v %v", turns, err)
	}
}
