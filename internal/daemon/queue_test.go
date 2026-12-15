package daemon_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
)

// resetEnv starts a daemon with a project "web" on the fake agent and a
// session in its workspace, the reset grace set to grace ("" keeps the
// daemon's 10 s). prompt sends a prompt, held for the rate limit's end
// with after.
func resetEnv(t *testing.T, grace string) (e *env, repo string, prompt func(text string, after bool) store.Session) {
	e = newEnv(t)
	repo = filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %q
`, fakeBin, repo))
	if grace != "" {
		e.extraEnv = []string{"SULKY_TEST_RESET_GRACE=" + grace}
	}
	e.startDaemon()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, nil)
	e.waitSummary("web", "echo: hi") // the first turn is over, not yet begun
	prompt = func(text string, after bool) store.Session {
		t.Helper()
		var s store.Session
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web"}, Text: text, AfterReset: after}, &s)
		return s
	}
	return e, repo, prompt
}

// heldUntil watches the session until shortly before due and fails if
// its last answer is summary while due has not come: the held prompt
// went out early. The clock is read after each look, so a slow call
// cannot make a prompt sent on time look early.
func (e *env) heldUntil(due int64, summary string) {
	e.t.Helper()
	at := time.Unix(due, 0)
	for {
		got := e.session("web")
		now := time.Now()
		if got.LastSummary == summary && now.Before(at) {
			e.t.Fatalf("%q went out before %s (seen at %s)", summary, at.Format(time.TimeOnly), now.Format("15:04:05.000"))
		}
		if !now.Before(at.Add(-200 * time.Millisecond)) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestPromptAfterReset: a prompt with after_reset waits while the session
// is rate limited and goes out when the limit has ended (plus the grace),
// several in order; without a limit it goes at once.
func TestPromptAfterReset(t *testing.T) {
	e, _, prompt := resetEnv(t, "3s")

	// not rate limited: at once
	if s := prompt("right away", true); s.PromptQueuedFor != 0 {
		t.Fatalf("queued without a limit: %+v", s)
	}
	e.waitSummary("web", "echo: right away")

	// the limit ended a second ago: due in about 2 s
	prompt("RATELIMIT:-1", false)
	e.waitState("web", attention.RateLimited)
	s := prompt("after the limit", true)
	if s.PromptQueuedFor == 0 || s.PromptQueuedFor < time.Now().Unix() {
		t.Fatalf("not held back: %+v", s)
	}
	inbox := e.inbox()
	if len(inbox) != 1 || inbox[0].PromptQueuedFor != s.PromptQueuedFor {
		t.Fatalf("inbox: %+v", inbox)
	}
	e.heldUntil(s.PromptQueuedFor, "echo: after the limit")
	e.waitSummary("web", "echo: after the limit")
	if got := e.session("web"); got.PromptQueuedFor != 0 {
		t.Fatalf("still queued after sending: %+v", got)
	}

	// both go out, in order: due 1–2 s after they are held, so the second
	// is held behind the first, not sent past it
	prompt("RATELIMIT:-1", false)
	e.waitState("web", attention.RateLimited)
	prompt("first version", true)
	prompt("second version", true)
	e.waitSummary("web", "echo: second version")
}

// TestPromptReleaseHeld: "Send Now Anyway" (release_held) sends despite
// the limit, but after the prompts held for its end, in their order;
// nothing held, it goes at once. A released prompt whose turn ends in a
// new limit holds the rest until that ends.
func TestPromptReleaseHeld(t *testing.T) {
	e, _, prompt := resetEnv(t, "")
	target := api.Target{Workspace: "web"}
	release := func(text string) store.Session {
		t.Helper()
		var s store.Session
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: text, ReleaseHeld: true}, &s)
		return s
	}
	prompts := func() []string {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: target}, &tr)
		var ps []string
		for _, x := range tr.Entries {
			if x.Kind == attention.KindPrompt {
				ps = append(ps, x.Text)
			}
		}
		return ps
	}

	// nothing held: at once, despite the limit
	prompt("RATELIMIT:120", false)
	e.waitState("web", attention.RateLimited)
	release("alone")
	e.waitSummary("web", "echo: alone")

	// two held for the limit's end go first, in order
	prompt("RATELIMIT:120", false)
	e.waitState("web", attention.RateLimited)
	prompt("first held", true)
	prompt("second held", true)
	release("now anyway")
	e.waitSummary("web", "echo: now anyway")
	ps := prompts()
	if got := strings.Join(ps[len(ps)-3:], " | "); got != "first held | second held | now anyway" {
		t.Fatalf("order: %q", ps)
	}
	if s := e.session("web"); len(s.PromptsQueued) != 0 {
		t.Fatalf("still held: %+v", s.PromptsQueued)
	}

	// the first released runs into a new limit: the rest wait for its end
	prompt("RATELIMIT:120", false)
	e.waitState("web", attention.RateLimited)
	prompt("RATELIMIT:300", true)
	prompt("after the new limit", true)
	release("last")
	e.eventually(10*time.Second, "held for the new limit", func() bool {
		s := e.session("web")
		return s.State == attention.RateLimited && s.RateLimitResetsAt > time.Now().Unix()+200 &&
			len(s.PromptsQueued) == 2 && s.PromptsQueued[0].Text == "after the new limit" && s.PromptQueuedFor > time.Now().Unix()+200
	})
	e.must(api.MSessionUnqueue, target, nil)
	e.must(api.MSessionUnqueue, target, nil)
}

// TestPromptAfterResetBusy: a held prompt that is due while a turn runs
// waits for the turn; one limited again before it is due waits for the
// new end.
func TestPromptAfterResetBusy(t *testing.T) {
	// Due 1–2 s after it is held (the limit ended 2 s ago): a margin for
	// the prompt sent in between, also on a loaded machine.
	e, _, prompt := resetEnv(t, "4s")
	target := api.Target{Workspace: "web"}

	// busy when it is due (the person started a turn): it waits for the turn
	prompt("RATELIMIT:-2", false)
	e.waitState("web", attention.RateLimited)
	held := prompt("after the busy turn", true)
	prompt("HANG", false)
	e.waitState("web", attention.Running)
	// The queue looks at a due prompt at once, and every 2 s while the
	// session is busy: past due and a moment more, it had its chance.
	due := time.Unix(held.PromptQueuedFor, 0).Add(500 * time.Millisecond)
	e.eventually(10*time.Second, "past the due time", func() bool { return time.Now().After(due) })
	if got := e.session("web"); got.PromptQueuedFor == 0 || got.LastSummary == "echo: after the busy turn" {
		t.Fatalf("the held prompt did not wait for the turn: %+v", got)
	}
	e.must(api.MSessionCancel, target, nil)
	e.waitSummary("web", "echo: after the busy turn")

	// limited again before it is due: it waits for the new end
	prompt("RATELIMIT:-2", false)
	e.waitState("web", attention.RateLimited)
	prompt("after the second limit", true)
	prompt("RATELIMIT:120", false)
	e.eventually(10*time.Second, "moved to the new end", func() bool { return e.session("web").PromptQueuedFor > time.Now().Unix()+100 })
	e.must(api.MSessionUnqueue, target, nil)
}

// TestPromptAfterResetRestart: attachments are checked when a prompt is
// held; a held prompt can be dropped and then never goes out; one still
// held survives a daemon restart.
func TestPromptAfterResetRestart(t *testing.T) {
	// Due 3–4 s after it is held: still held when the restarted daemon is up.
	e, repo, prompt := resetEnv(t, "5s")
	target := api.Target{Workspace: "web"}

	// files are checked when it is held, not hours later
	prompt("RATELIMIT:300", false)
	e.waitState("web", attention.RateLimited)
	if err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "x", AfterReset: true,
		Attachments: []api.Attachment{{Path: filepath.Join(repo, "missing.png")}}}, nil); err == nil {
		t.Fatal("a missing attachment was accepted")
	}

	// dropped
	if s := prompt("never", true); s.PromptQueuedFor == 0 {
		t.Fatal("not held back")
	}
	var dropped store.Session
	if e.must(api.MSessionUnqueue, target, &dropped); dropped.PromptQueuedFor != 0 {
		t.Fatalf("unqueue: %+v", dropped)
	}
	if err := e.call(api.MSessionUnqueue, target, nil); err == nil {
		t.Fatal("unqueue without a held prompt")
	}

	// a restart keeps it
	prompt("RATELIMIT:-1", false)
	// It was rate limited before: wait for the new limit, not the old one.
	e.eventually(5*time.Second, "new limit", func() bool {
		s := e.session("web")
		return s.State == attention.RateLimited && s.RateLimitResetsAt < time.Now().Unix()+100
	})
	if s := prompt("survives the restart", true); s.PromptQueuedFor == 0 {
		t.Fatalf("not held back: %+v", s)
	}
	e.stopDaemon()
	e.startDaemon()
	if got := e.session("web"); got.PromptQueuedFor == 0 {
		t.Fatalf("lost in the restart: %+v", got)
	}
	e.waitSummary("web", "echo: survives the restart")
	if got := e.session("web"); got.LastSummary == "echo: never" {
		t.Fatal("the dropped prompt went out")
	}
}

// TestPromptAfterResetStop: a prompt is held for the limit's end plus
// 10 s; stopping the session drops it, and an ended session holds nothing.
func TestPromptAfterResetStop(t *testing.T) {
	e, _, prompt := resetEnv(t, "")
	target := api.Target{Workspace: "web"}

	prompt("RATELIMIT:300", false)
	limited := e.waitState("web", attention.RateLimited)
	if s := prompt("gone with the stop", true); s.PromptQueuedFor != limited.RateLimitResetsAt+10 {
		t.Fatalf("held until %d, want the limit's end %d plus 10 s", s.PromptQueuedFor, limited.RateLimitResetsAt)
	}
	e.must(api.MSessionStop, target, nil)
	e.waitEnded("web")
	if got := e.session("web"); got.PromptQueuedFor != 0 {
		t.Fatalf("still held after the stop: %+v", got)
	}
	if err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "x", AfterReset: true}, nil); err == nil {
		t.Fatal("held back for an ended session")
	}
}

// TestPromptQueue: held prompts form a list per session. They can be
// edited, moved and dropped by id (an older client's unqueue drops the
// first); the list and its order survive a restart; when the turn ends
// the first goes out, the next when its turn ends, and so on.
func TestPromptQueue(t *testing.T) {
	e := turnsEnv(t)
	target := api.Target{Workspace: "web"}
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web", Prompt: "hi"}, &s)
	// Awaiting input alone can be the moment after the handshake, before
	// the first prompt's turn: wait for its answer.
	e.waitSummary("web", "echo: hi")
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + s.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	hold := func(text string) store.Session {
		t.Helper()
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: text, AfterTurn: true}, &s)
		return s
	}
	texts := func(s store.Session) string {
		var out []string
		for _, q := range s.PromptsQueued {
			out = append(out, q.Text)
		}
		return strings.Join(out, " | ")
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: target, Text: "HANG"}, nil)
	e.waitState("web", attention.Running)
	hold("queued one")
	hold("queued two")
	s = hold("queued three")
	if texts(s) != "queued one | queued two | queued three" || s.PromptQueued != "queued one" || !s.PromptQueuedAfterTurn {
		t.Fatalf("held: %+v", s)
	}
	id := map[string]string{}
	for _, q := range s.PromptsQueued {
		if q.ID == "" || q.After != api.QueueAfterTurn || q.QueuedAt == 0 || q.QueuedFor != 0 || id[q.ID] != "" {
			t.Fatalf("held prompt: %+v", q)
		}
		id[q.Text] = q.ID
	}
	// the event carries the list
	e.eventually(5*time.Second, "session.queued with three prompts", func() bool {
		for {
			select {
			case ev := <-c.Events:
				var q api.SessionQueued
				if ev.Type == bus.SessionQueued && decode(ev.Data, &q) == nil && len(q.Prompts) == 3 && q.Text == "queued one" && q.AfterTurn {
					return true
				}
			default:
				return false
			}
		}
	})

	// edited and moved in place
	requeue := func(p api.SessionRequeueParams) store.Session {
		t.Helper()
		p.Target = target
		e.must(api.MSessionRequeue, p, &s)
		return s
	}
	ptr := func(s string) *string { return &s }
	requeue(api.SessionRequeueParams{ID: id["queued two"], Text: ptr("queued two, edited")})
	requeue(api.SessionRequeueParams{ID: id["queued three"], Before: ptr(id["queued one"])})
	if s = requeue(api.SessionRequeueParams{ID: id["queued one"], Before: ptr("")}); texts(s) != "queued three | queued two, edited | queued one" || s.PromptQueued != "queued three" {
		t.Fatalf("after edit and moves: %s (first %q)", texts(s), s.PromptQueued)
	}
	for name, p := range map[string]api.SessionRequeueParams{
		"unknown id":     {ID: "nope", Text: ptr("x")},
		"unknown before": {ID: id["queued one"], Before: ptr("nope")},
		"empty text":     {ID: id["queued one"], Text: ptr("")},
		"no id":          {Text: ptr("x")},
	} {
		p.Target = target
		if err := e.call(api.MSessionRequeue, p, nil); err == nil {
			t.Errorf("requeue, %s: accepted", name)
		}
	}

	// dropped by id; an older client's unqueue (a target alone) drops the
	// first
	s = hold("queued never")
	never := s.PromptsQueued[3].ID
	e.must(api.MSessionUnqueue, api.SessionUnqueueParams{Target: target, ID: never}, &s)
	if texts(s) != "queued three | queued two, edited | queued one" {
		t.Fatalf("after dropping by id: %s", texts(s))
	}
	if err := e.call(api.MSessionUnqueue, api.SessionUnqueueParams{Target: target, ID: never}, nil); err == nil {
		t.Fatal("dropped twice")
	}
	s = hold("queued first and dropped")
	requeue(api.SessionRequeueParams{ID: s.PromptsQueued[3].ID, Before: ptr(id["queued three"])})
	e.must(api.MSessionUnqueue, target, &s)
	if texts(s) != "queued three | queued two, edited | queued one" {
		t.Fatalf("after an older client's unqueue: %s", texts(s))
	}

	// a restart keeps the list and its order
	before := s.PromptsQueued
	e.stopDaemon()
	e.startDaemon()
	if got := e.session("web").PromptsQueued; fmt.Sprint(got) != fmt.Sprint(before) {
		t.Fatalf("after a restart:\n%+v\nwant\n%+v", got, before)
	}

	// the turn ends: one after the other, each when the turn before ended
	e.must(api.MSessionCancel, target, nil)
	e.waitSummary("web", "echo: queued one")
	if got := e.session("web"); len(got.PromptsQueued) != 0 || got.PromptQueued != "" {
		t.Fatalf("still held: %+v", got.PromptsQueued)
	}
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: target}, &tr)
	var order []string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindPrompt || x.Kind == attention.KindMessage {
			order = append(order, x.Text)
		}
	}
	want := "hi | echo: hi | HANG | queued three | echo: queued three | queued two, edited | echo: queued two, edited | queued one | echo: queued one"
	if got := strings.Join(order, " | "); got != want {
		t.Fatalf("transcript:\n%s\nwant\n%s", got, want)
	}
}
