package shim

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/eventlog"
)

// The turn file holds the number the store gives the running turn: counted
// over the whole log, a shim of a later process included, written when
// the prompt is logged and gone when the harness ended.
func TestTurnFile(t *testing.T) {
	dir := t.TempDir()
	events, path := filepath.Join(dir, "events.jsonl"), filepath.Join(dir, "x.turn")
	w, err := eventlog.OpenWriter(events)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	logger := log.New(io.Discard, "", 0)
	var tf *turnFile
	add := func(d, frame string) {
		t.Helper()
		e, err := w.Append(d, []byte(frame))
		if err != nil {
			t.Fatal(err)
		}
		tf.add(e, true)
	}
	started := func() {
		add(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysStarted, PID: 1, Shim: "test", Protocol: Protocol})))
	}
	prompt := func(id int) {
		add(eventlog.DirOut, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"session/prompt","params":{"sessionId":"a","prompt":[{"type":"text","text":"hi"}]}}`, id))
	}
	answer := func(id int) {
		add(eventlog.DirIn, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"stopReason":"end_turn"}}`, id))
	}
	turn := func() string {
		t.Helper()
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return "none"
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if newTurnFile("", "s", events, logger) != nil {
		t.Fatal("a turn file without SULKY_TURN_FILE")
	}
	if err := os.WriteFile(path, []byte("9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tf = newTurnFile(path, "s", events, logger)
	if got := turn(); got != "none" {
		t.Fatalf("an earlier process's number survived: %q", got)
	}
	started()
	prompt(1)
	if got := turn(); got != "1\n" {
		t.Fatalf("first turn: %q", got)
	}
	answer(1)
	if got := turn(); got != "1\n" {
		t.Fatalf("after the first turn: %q", got)
	}
	prompt(2)
	if got := turn(); got != "2\n" {
		t.Fatalf("second turn: %q", got)
	}
	// The process ends inside turn 2, which ends the turn.
	code := 1
	add(eventlog.DirSys, string(mustJSON(eventlog.Sys{Event: eventlog.SysHarnessExit, Code: &code})))
	tf.close()
	if got := turn(); got != "none" {
		t.Fatalf("after the harness ended: %q", got)
	}

	// A reclaim's shim folds the log so far: the exit ended turn 2.
	tf = newTurnFile(path, "s", events, logger)
	started()
	prompt(3)
	if got := turn(); got != "3\n" {
		t.Fatalf("after a reclaim: %q", got)
	}
	answer(3)
	prompt(4)
	if got := turn(); got != "4\n" {
		t.Fatalf("next turn: %q", got)
	}

	// A shim killed in turn 4 logged no exit: its turn runs on in the next
	// process, and the next prompt continues it.
	tf.close()
	tf = newTurnFile(path, "s", events, logger)
	started()
	prompt(5)
	if got := turn(); got != "4\n" {
		t.Fatalf("a turn a killed shim left: %q", got)
	}
	answer(5)
	prompt(6)
	if got := turn(); got != "5\n" {
		t.Fatalf("the turn after it: %q", got)
	}
}
