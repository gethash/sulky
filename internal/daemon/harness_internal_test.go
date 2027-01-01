package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/eventlog"
	"github.com/gethash/sulky/internal/store"
)

// optionsUpdate appends the agent's config_option_update with mode as the
// current mode and n as the effort's name, so each one differs.
func (l *synthLog) optionsUpdate(tb testing.TB, mode string, n int) {
	l.update(tb, map[string]any{"sessionUpdate": "config_option_update", "configOptions": []map[string]any{
		{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": mode,
			"options": []map[string]any{{"value": "default", "name": "Default"}, {"value": "plan", "name": "Plan"}, {"value": "auto", "name": "Auto"}}},
		{"id": "effort", "name": fmt.Sprintf("Effort %d", n), "category": "thought_level", "type": "select", "currentValue": "high",
			"options": []map[string]any{{"value": "low", "name": "Low"}, {"value": "high", "name": "High"}}},
	}})
}

func asksPlan(mode string) bool { return mode == "plan" }

// freshOptions is what harness.list returned before the fold was kept: a
// fold of the whole log.
func freshOptions(tb testing.TB, id, path string) []attention.SessionOption {
	tb.Helper()
	st := attention.New(id, 1)
	if err := eventlog.Read(path, 0, func(e eventlog.Envelope) error { st.Fold(e); return nil }); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		tb.Fatal(err)
	}
	return attention.Views(st.Options, asksPlan)
}

func checkOptions(t *testing.T, f *optionsFold, id, path string) {
	t.Helper()
	got, err := f.options(id, 1, path, asksPlan)
	want := freshOptions(t, id, path)
	if err != nil && want != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Fatalf("continued options differ from a full fold:\n%+v\n%+v", got, want)
	}
}

// TestOptionsFoldContinues: harness.list's fold, continued after each
// append, across a partial last line, a new process epoch, a replaced
// file and the next session, gives what a full fold gives.
func TestOptionsFoldContinues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	const id = "sess"
	var f optionsFold
	if _, err := f.options(id, 1, path, asksPlan); !os.IsNotExist(err) {
		t.Fatalf("missing log: %v", err)
	}
	l := newSynthLog(t, path, id)
	for n := range 8 {
		l.turn(t, n, 3, 1)
		l.optionsUpdate(t, []string{"default", "plan", "auto"}[n%3], n)
		checkOptions(t, &f, id, path)
		l.update(t, map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": "plan"})
		checkOptions(t, &f, id, path)
	}
	off := f.off

	// a crash mid-write: the partial line is not folded, and the next
	// writer cuts it off and continues at the same offset
	l.w.Close()
	w, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(`{"seq":9999,"dir":"in","fra`)
	w.Close()
	checkOptions(t, &f, id, path)
	if f.off != off {
		t.Fatalf("a partial line moved the offset: %d → %d", off, f.off)
	}
	l = newSynthLog(t, path, id)
	l.sys(t, eventlog.Sys{Event: eventlog.SysHarnessExit})
	l.sys(t, eventlog.Sys{Event: eventlog.SysStarted, PID: 2}) // reclaim: options start over
	checkOptions(t, &f, id, path)
	l.optionsUpdate(t, "auto", 100)
	checkOptions(t, &f, id, path)
	l.w.Close()

	// replaced by a shorter file, then by a longer one
	other := filepath.Join(dir, "other.jsonl")
	o := newSynthLog(t, other, id)
	o.optionsUpdate(t, "default", 200)
	o.w.Close()
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	checkOptions(t, &f, id, path)
	o = newSynthLog(t, other, id)
	for n := range 12 {
		o.turn(t, 300+n, 4, 2)
		o.optionsUpdate(t, "plan", 300+n)
	}
	o.w.Close()
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	checkOptions(t, &f, id, path)

	// the harness's next session has a log of its own
	next := filepath.Join(dir, "next.jsonl")
	n := newSynthLog(t, next, "next")
	n.optionsUpdate(t, "default", 400)
	checkOptions(t, &f, "next", next)
	if f.id != "next" {
		t.Fatalf("fold of %q after the next session", f.id)
	}

	// removed
	os.Remove(next)
	if _, err := f.options("next", 1, next, asksPlan); err == nil || f.st != nil {
		t.Fatalf("removed log: err %v, fold kept %v", err, f.st != nil)
	}
}

// TestOptionsFoldReadsOnlyTheDelta: a call after an append reads from the
// offset the last one reached, not the whole log.
func TestOptionsFoldReadsOnlyTheDelta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	l := newSynthLog(t, path, "s")
	for n := range 20 {
		l.turn(t, n, 5, 1)
	}
	l.optionsUpdate(t, "default", 0)
	var f optionsFold
	if _, err := f.options("s", 1, path, asksPlan); err != nil {
		t.Fatal(err)
	}
	st, seq := f.st, f.st.LastSeq
	l.optionsUpdate(t, "plan", 1)
	got, err := f.options("s", 1, path, asksPlan)
	if err != nil {
		t.Fatal(err)
	}
	if f.st != st || f.st.LastSeq != seq+1 {
		t.Fatalf("folded again from the start (last seq %d, was %d)", f.st.LastSeq, seq)
	}
	if got[0].Current != "plan" {
		t.Fatalf("mode after the update: %+v", got[0])
	}
}

// TestPresenceCache: an answer is used again for keychainTTL, looked up
// again after it, and at once after forget; keys do not mix.
func TestPresenceCache(t *testing.T) {
	now := time.Unix(1000, 0)
	c := presenceCache{now: func() time.Time { return now }}
	looks := map[string]int{}
	found := map[string]bool{"a": true}
	has := func(k string) bool {
		return c.has(k, func() (bool, bool) { looks[k]++; return found[k], true })
	}
	if !has("a") || has("b") || !has("a") || has("b") {
		t.Fatal("answers")
	}
	if looks["a"] != 1 || looks["b"] != 1 {
		t.Fatalf("lookups within the TTL: %v", looks)
	}
	found["a"], found["b"] = false, true
	now = now.Add(keychainTTL - time.Second)
	if !has("a") || has("b") {
		t.Fatal("an answer changed within the TTL")
	}
	now = now.Add(time.Second)
	if has("a") || !has("b") || looks["a"] != 2 || looks["b"] != 2 {
		t.Fatalf("after the TTL: %v", looks)
	}
	found["a"] = true
	c.forget("a")
	if !has("a") || looks["a"] != 3 {
		t.Fatalf("after forget: %v", looks)
	}
	if keyStoredKey("x") == loginItemKey("x") {
		t.Fatal("an API key and a login item share a cache key")
	}
}

// TestPresenceCacheDoesNotSerialiseKeys: while the lookup of one key hangs
// (a keychain dialog), another key is answered and forget returns; the
// hanging lookup's answer, from before the forget, is not kept.
func TestPresenceCacheDoesNotSerialiseKeys(t *testing.T) {
	var c presenceCache
	release := make(chan struct{})
	started := make(chan struct{})
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		c.has("a", func() (bool, bool) { close(started); <-release; return true, true })
	}()
	<-started
	done := make(chan bool)
	go func() {
		found := c.has("b", func() (bool, bool) { return true, true })
		c.forget("a")
		done <- found
	}()
	select {
	case found := <-done:
		if !found {
			t.Fatal("b not found")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a slow lookup held up another key or forget")
	}
	close(release)
	<-slowDone
	if c.has("a", func() (bool, bool) { return false, true }) {
		t.Fatal("a lookup from before forget was kept")
	}
}

// TestPresenceCacheKeepsNoUnsureAnswer: a lookup whose store failed is
// asked again; a store's ErrNotFound is a sure "no".
func TestPresenceCacheKeepsNoUnsureAnswer(t *testing.T) {
	var c presenceCache
	looks := 0
	for range 2 {
		if c.has("a", func() (bool, bool) { looks++; return false, false }) {
			t.Fatal("found")
		}
	}
	if looks != 2 {
		t.Fatalf("looks = %d, want 2: an unsure answer was kept", looks)
	}
	fk := &failingKeychain{}
	if found, sure := storedLook(fk, "x")(); found || sure {
		t.Fatalf("a failed read: found %v sure %v", found, sure)
	}
	if found, sure := storedLook(&countingKeychain{}, "x")(); found || !sure {
		t.Fatalf("not found: found %v sure %v", found, sure)
	}
	if found, sure := storedLook(&countingKeychain{token: "k"}, "x")(); !found || !sure {
		t.Fatalf("stored: found %v sure %v", found, sure)
	}
}

// optionsBenchLog is benchLog with an options update after every few
// turns, so the fold has options to keep.
func optionsBenchLog(b *testing.B, dir string) string {
	b.Helper()
	path := filepath.Join(dir, "events.jsonl")
	if os.Getenv("SULKY_BENCH_LOG") != "" {
		return benchLog(b, dir)
	}
	l := newSynthLog(b, path, "s")
	for n := 0; ; n++ {
		l.turn(b, n, 40, 2)
		if n%5 == 0 {
			l.optionsUpdate(b, "default", n)
		}
		if fi, _ := os.Stat(path); fi.Size() >= 7<<20 {
			break
		}
	}
	l.w.Close()
	return path
}

// BenchmarkHarnessOptionsFull is harness.list's options before the fold
// was kept: during an active session the log had grown since the last
// call, so the whole log was folded again.
func BenchmarkHarnessOptionsFull(b *testing.B) {
	path := optionsBenchLog(b, b.TempDir())
	fi, _ := os.Stat(path)
	b.SetBytes(fi.Size())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		freshOptions(b, "s", path)
	}
}

// BenchmarkHarnessOptionsDelta is one call on a warm fold after one turn
// (about 50 envelopes) was appended. Bytes are the appended ones.
func BenchmarkHarnessOptionsDelta(b *testing.B) {
	dir := b.TempDir()
	base := optionsBenchLog(b, dir)
	data, err := os.ReadFile(base)
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(dir, "live.jsonl")
	var f optionsFold
	var l *synthLog
	turn := 1
	// a fresh copy of the base log and a warm fold, so the log does not
	// grow without bound over b.N
	reset := func() {
		if l != nil {
			l.w.Close()
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			b.Fatal(err)
		}
		f = optionsFold{}
		if _, err := f.options("s", 1, path, asksPlan); err != nil {
			b.Fatal(err)
		}
		l = newSynthLog(b, path, "s")
	}
	appendTurn := func() int64 {
		before, _ := os.Stat(path)
		l.turn(b, turn, 42, 2)
		turn += 3
		after, _ := os.Stat(path)
		return after.Size() - before.Size()
	}
	reset()
	b.SetBytes(appendTurn())
	if _, err := f.options("s", 1, path, asksPlan); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if i%200 == 199 {
			reset()
		}
		appendTurn()
		b.StartTimer()
		if _, err := f.options("s", 1, path, asksPlan); err != nil {
			b.Fatal(err)
		}
	}
}

// TestSortHarnesses: the pickers offer the built-in agents in one order
// on every client, the person's own after them by name.
func TestSortHarnesses(t *testing.T) {
	names := []string{"ghost", "antigravity", "opencode", "aider", "codex", "claude"}
	sortHarnesses(names)
	want := []string{"claude", "codex", "opencode", "antigravity", "aider", "ghost"}
	if !slices.Equal(names, want) {
		t.Fatalf("order %v, want %v", names, want)
	}
}

// A second account of a built-in adapter (a harness of one's own running
// the Claude adapter, pinned to another version) is an account of that
// agent: it sorts with it, and is not named silent for having no windows,
// since the adapter reports them itself. A harness of an unknown adapter
// sorts after the built-in ones, and is silent without limits.
func TestPlanAccountsCustomClaude(t *testing.T) {
	cfg, err := config.Parse([]byte(`
[harness.claude-work]
command = ["npx", "-y", "@agentclientprotocol/claude-agent-acp@0.1.0"]

[harness.other]
command = ["/bin/other-agent"]
`))
	if err != nil {
		t.Fatal(err)
	}
	win := func(h string) store.PlanWindow {
		return store.PlanWindow{Harness: h, Window: "five_hour", Status: "allowed"}
	}
	res := planAccounts([]store.PlanWindow{win("other"), win("codex"), win("claude-work"), win("claude")},
		cfg.Harness, []string{"claude-work", "other"}, time.Now())
	var got []string
	for _, a := range res.Accounts {
		got = append(got, a.Harness)
	}
	if want := []string{"claude", "claude-work", "codex", "other"}; !slices.Equal(got, want) {
		t.Errorf("account order %v, want %v", got, want)
	}
	// Ran lately, no window yet.
	res = planAccounts(nil, cfg.Harness, []string{"claude-work", "other", "claude"}, time.Now())
	if want := []string{"other"}; !slices.Equal(res.Silent, want) {
		t.Errorf("silent %v, want %v", res.Silent, want)
	}
}
