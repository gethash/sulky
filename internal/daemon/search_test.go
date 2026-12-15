package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// TestTranscriptSearch: a session's transcript is searchable once its
// turn ends, also after it stopped; project and workspace narrow the
// search; the index is rebuilt from events.jsonl when it is gone.
func TestTranscriptSearch(t *testing.T) {
	e := newEnv(t)
	repos := t.TempDir()
	gitRepo(t, filepath.Join(repos, "site"))
	gitRepo(t, filepath.Join(repos, "infra"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q

[project.ops]
harness = "fake"
[[project.ops.repo]]
name = "infra"
path = %q
`, fakeBin, filepath.Join(repos, "site"), filepath.Join(repos, "infra")))
	e.startDaemon()

	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "remember the zebra protocol"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "ops", Prompt: "zebra crossing for giraffes"}, nil)
	e.waitState("web", attention.AwaitingInput)
	e.waitState("ops", attention.AwaitingInput)

	search := func(q api.SessionSearchParams) []store.SearchHit {
		t.Helper()
		var r api.SessionSearchResult
		e.must(api.MSessionSearch, q, &r)
		return r.Hits
	}
	var hits []store.SearchHit
	e.eventually(10*time.Second, "both sessions indexed", func() bool {
		hits = search(api.SessionSearchParams{Query: "zebr"})
		return len(hits) >= 4 // prompt and echoed reply of each
	})
	kinds := map[string]bool{}
	for _, h := range hits {
		kinds[h.Workspace+" "+h.Kind] = true
		if h.Seq == 0 || h.TS == 0 || len(h.Highlights) == 0 {
			t.Fatalf("hit without position or highlight: %+v", h)
		}
	}
	for _, want := range []string{"web/main prompt", "web/main message", "ops/main prompt", "ops/main message"} {
		if !kinds[want] {
			t.Errorf("no %s hit: %v", want, kinds)
		}
	}
	if h := search(api.SessionSearchParams{Query: "zebra", Project: "ops"}); len(h) != 2 || h[0].ProjectID != "ops" {
		t.Fatalf("project filter: %+v", h)
	}
	if h := search(api.SessionSearchParams{Query: "zebra", Workspace: "web"}); len(h) != 2 || h[0].Workspace != "web/main" {
		t.Fatalf("workspace filter: %+v", h)
	}
	if h := search(api.SessionSearchParams{Query: `"zebra protocol"`, Limit: 1}); len(h) != 1 || !strings.Contains(h[0].Snippet, "zebra protocol") {
		t.Fatalf("phrase, limit: %+v", h)
	}
	if h := search(api.SessionSearchParams{Query: "giraffes protocol"}); len(h) != 0 {
		t.Fatalf("words from two sessions matched one entry: %+v", h)
	}

	// later turns and a stopped session are found too, nothing twice
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "now the okapi part"}, nil)
	e.waitSummary("web", "echo: now the okapi part")
	e.must(api.MSessionStop, api.Target{Workspace: "web"}, nil)
	e.waitEnded("web")
	e.eventually(10*time.Second, "second turn indexed", func() bool { return len(search(api.SessionSearchParams{Query: "okapi"})) == 2 })
	count := func(q string) int { return len(search(api.SessionSearchParams{Query: q})) }
	if n := count("zebra"); n != 4 {
		t.Fatalf("zebra after more turns: %d hits", n)
	}

	// kinds: only the person's prompts (the composer's ⌃R), also before a
	// word is typed: the newest first
	if h := search(api.SessionSearchParams{Query: "zebra", Kinds: []string{"prompt"}}); len(h) != 2 || h[0].Kind != "prompt" || h[1].Kind != "prompt" {
		t.Fatalf("kinds: %+v", h)
	}
	if h := search(api.SessionSearchParams{Kinds: []string{"prompt"}, Project: "web"}); len(h) != 2 ||
		h[0].Snippet != "now the okapi part" || h[1].Snippet != "remember the zebra protocol" || h[0].Seq == 0 || len(h[0].Highlights) != 0 ||
		h[0].Turn != 2 || h[1].Turn != 1 {
		t.Fatalf("prompt history: %+v", h)
	}
	if h := search(api.SessionSearchParams{Query: "okapi", Kinds: []string{"prompt"}}); len(h) != 1 || h[0].Turn != 2 {
		t.Fatalf("a prompt hit's turn: %+v", h)
	}
	if h := search(api.SessionSearchParams{Kinds: []string{"prompt"}, Limit: 1}); len(h) != 1 || h[0].Snippet != "now the okapi part" {
		t.Fatalf("prompt history, limit: %+v", h)
	}

	for name, q := range map[string]api.SessionSearchParams{
		"no words":          {Query: " -- "},
		"unknown project":   {Query: "zebra", Project: "nope"},
		"unknown workspace": {Query: "zebra", Workspace: "web/nope"},
	} {
		if err := e.call(api.MSessionSearch, q, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	// work the agent does after its turn (a background subagent) is found
	// once that run ends
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "ops"}, Text: "SUBAGENT"}, nil)
	e.eventually(10*time.Second, "the subagent's reply indexed", func() bool { return count(`"subagent done"`) == 1 })

	// a restart continues where the index stopped; a reclaim's replay of
	// history is not new work
	e.stopDaemon()
	e.startDaemon()
	e.must(api.MSessionReclaim, api.Target{Workspace: "web"}, nil)
	e.waitState("web", attention.AwaitingInput)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: "and the tapir"}, nil)
	e.waitSummary("web", "echo: and the tapir")
	e.eventually(10*time.Second, "turn after reclaim indexed", func() bool { return count("tapir") == 2 })
	if z, o, r := count("zebra"), count("okapi"), count("replayed"); z != 4 || o != 2 || r != 0 {
		t.Fatalf("after restart and reclaim: zebra %d, okapi %d, replayed history %d", z, o, r)
	}

	// a restart in the middle of a turn: the message is indexed whole
	// once the turn ends, not in two parts
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "ops"}, Text: "SLOW"}, nil)
	e.waitState("ops", attention.Running)
	ops := e.layout.Events(e.session("ops").ID)
	e.eventually(5*time.Second, "some chunks in the log", func() bool {
		b, _ := os.ReadFile(ops)
		return strings.Contains(string(b), "chunk 1")
	})
	e.stopDaemon()
	e.startDaemon()
	e.waitState("ops", attention.AwaitingInput)
	e.eventually(10*time.Second, "the slow reply indexed", func() bool { return count(`"chunk 9"`) == 1 })
	if n := count("chunk"); n != 1 {
		t.Fatalf("the slow reply is %d entries, not one", n)
	}

	// an archived workspace's sessions stay searchable, also by its ref
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "old"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/old", Prompt: "a lemur story"}, nil)
	e.waitSummary("web/old", "echo: a lemur story")
	e.waitState("web/old", attention.AwaitingInput)
	e.must(api.MSessionStop, api.Target{Workspace: "web/old"}, nil)
	e.waitEnded("web/old")
	e.eventually(10*time.Second, "lemur indexed", func() bool { return count("lemur") == 2 })
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/old"}, nil)
	if h := search(api.SessionSearchParams{Query: "lemur", Workspace: "web/old"}); len(h) != 2 || !h[0].Archived || h[0].WorkspaceID == "" {
		t.Fatalf("archived workspace: %+v", h)
	}

	// the index is derived: gone, it is built again from the logs
	e.stopDaemon()
	st, err := store.Open(e.layout.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ResetSearch(); err != nil {
		t.Fatal(err)
	}
	st.Close()
	e.startDaemon()
	e.eventually(10*time.Second, "index rebuilt", func() bool {
		return count("zebra") == 4 && count("okapi") == 2 && count("tapir") == 2 && count("chunk") == 1 && count("lemur") == 2
	})
	if n := count("replayed"); n != 0 {
		t.Fatalf("the rebuild indexed a replay: %d", n)
	}
}

// TestLongTranscript: a long turn (LONG:n) gives the transcript one entry
// per tool call and per line, and a hit far back in it lies before the
// last entries a client fetches first (the app reaches back for it).
func TestLongTranscript(t *testing.T) {
	e := turnsEnv(t)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "LONG:300"}, nil)
	// 601 updates, each its own store transaction while the session is
	// live: under -race on a shared CI runner that takes well over the
	// usual 10 s, and indexing them afterwards about as long.
	e.waitSummaryWithin("web", "long 300", 60*time.Second)

	var tail, all api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Limit: 500}, &tail)
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web"}, Limit: 10000}, &all)
	if len(tail.Entries) != 500 || len(all.Entries) < 602 { // prompt, 300 steps, 300 lines, done, reply
		t.Fatalf("transcript: tail %d, all %d entries", len(tail.Entries), len(all.Entries))
	}
	var hits []store.SearchHit
	e.eventually(30*time.Second, "the long turn indexed", func() bool {
		var r api.SessionSearchResult
		e.must(api.MSessionSearch, api.SessionSearchParams{Query: `"line 3"`}, &r)
		hits = r.Hits
		return len(hits) == 1
	})
	if hits[0].Seq >= tail.Entries[0].Seq {
		t.Fatalf("the hit at seq %d is within the last 500 entries (from seq %d)", hits[0].Seq, tail.Entries[0].Seq)
	}
}
