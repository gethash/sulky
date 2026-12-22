package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/store"
)

// TestAgentWorkspaces covers sulky's orchestration tools: a planning agent
// proposes or starts workspaces with another harness, prompts them, waits
// for them and reads their answers; one level only.
func TestAgentWorkspaces(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	for _, name := range []string{"web", "go", "ask", "off"} {
		gitRepo(t, filepath.Join(tmp, name))
	}
	posted := filepath.Join(e.layout.Home, "osascript.log")
	fake := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+posted+"\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + fake, "SULKY_TEST_NOTIFY_SETTLE=300ms"}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = true

[harness.fake]
command = [%[1]q]
auth    = "provider"

[harness.fake2]
command = [%[1]q]
auth    = "provider"
env     = { FAKE_WHICH = "2" }

# Runs MCP tools without asking, like OpenCode.
[harness.oc]
command       = [%[1]q]
auth          = "provider"
ask_env       = { FAKE_ASK = "1" }
ask_skips_mcp = true

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %[2]q

[project.go]
harness          = "fake"
agent_workspaces = "start"
[[project.go.repo]]
name = "go"
path = %[3]q

[project.ask]
harness          = "oc"
approvals        = "ask"
agent_workspaces = "start"
[[project.ask.repo]]
name = "ask"
path = %[4]q

[project.off]
harness          = "fake"
agent_workspaces = "off"
[[project.off.repo]]
name = "off"
path = %[5]q
`, fakeBin, filepath.Join(tmp, "web"), filepath.Join(tmp, "go"), filepath.Join(tmp, "ask"), filepath.Join(tmp, "off")))
	e.startDaemon()

	// answer is the agent's whole last message (the summary is its last
	// line only).
	answer := func(ref string) string {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, Limit: 20}, &tr)
		for i := len(tr.Entries) - 1; i >= 0; i-- {
			if tr.Entries[i].Kind == "message" {
				return tr.Entries[i].Text
			}
		}
		return ""
	}
	// say prompts a workspace's agent and waits for its answer to hold want.
	say := func(ref, text, want string) string {
		t.Helper()
		before := e.session(ref).StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
		var s store.Session
		got := ""
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s = e.session(ref); s.State == attention.AwaitingInput && s.StateSince != before {
				if got = answer(ref); strings.Contains(got, want) {
					return got
				}
			}
		}
		t.Fatalf("%s: want %q in the answer, have %q (%s)", ref, want, got, s.State)
		return ""
	}
	waitSaid := func(ref, want string) store.Session {
		t.Helper()
		var s store.Session
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s = e.session(ref); s.State == attention.AwaitingInput && strings.Contains(s.LastSummary, want) {
				return s
			}
		}
		t.Fatalf("%s: want %q in the summary, have %q (%s)", ref, want, s.LastSummary, s.State)
		return s
	}
	start := func(ref string) store.Session {
		t.Helper()
		p, n, _ := strings.Cut(ref, "/")
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: p, Name: n}, nil)
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: ref, Prompt: "hello"}, nil)
		return e.waitSummary(ref, "echo: hello")
	}
	proposals := func() []api.InboxEntry {
		var out []api.InboxEntry
		for _, x := range e.inboxAll() {
			if x.Review != nil && x.Review.Kind == api.ReviewWorkspaceProposed {
				out = append(out, x)
			}
		}
		return out
	}

	// Propose (the default): the start waits in the inbox.
	planner := start("web/plan")
	say("web/plan", `MCPCALL:sulky.start_workspace {"harness":"nope","prompt":"x"}`, `mcp error: unknown harness "nope"`)
	say("web/plan", `MCPCALL:sulky.start_workspace {"harness":"fake","model":"zzz","prompt":"x"}`, `mcp error: harness fake offers no model "zzz" (it offers: a, m1)`)
	say("web/plan", `MCPCALL:sulky.start_workspace {"harness":"fake2","name":"kid","prompt":"hello child"}`, "mcp ok: Proposed (proposal ")
	ps := proposals()
	if len(ps) != 1 {
		t.Fatalf("proposals in the inbox: %+v", ps)
	}
	p := ps[0]
	if r := p.Review; p.ID != "wsproposal:"+r.Proposal || p.Workspace != "web/plan" || p.SessionID != planner.ID || r.Title != "kid" ||
		r.Body != "hello child" || r.Harness != "fake2" || r.Place != api.PlaceNew || p.Harness != "fake" {
		t.Fatalf("proposal entry %+v %+v", p, *r)
	}
	for _, x := range e.inbox() {
		if x.Review != nil && x.Review.Kind == api.ReviewWorkspaceProposed {
			t.Fatal("a workspace proposal in the waiting list")
		}
	}
	var kids api.WorkspaceChildrenResult
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: planner.ID}, &kids)
	if len(kids.Proposals) != 1 || kids.Proposals[0].Harness != "fake2" || len(kids.Children) != 0 || kids.Proposals[0].PlannerArchived {
		t.Fatalf("children before the accept: %+v", kids)
	}
	// The person hears of it, under the planner's workspace.
	toldKid := `display notification "Workspace proposed: kid" with title "sulky · web/plan"`
	e.eventually(10*time.Second, "a notification of the workspace proposal", func() bool {
		b, _ := os.ReadFile(posted)
		return strings.Contains(string(b), toldKid)
	})

	// Accepted: the workspace runs fake2 and knows who started it; the
	// planner hears of it.
	var w store.Workspace
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: p.Review.Proposal}, &w)
	if w.Ref() != "web/kid" || w.SpawnedBy != planner.ID {
		t.Fatalf("accepted workspace %+v", w)
	}
	kid := e.waitSummary("web/kid", "echo: hello child")
	if kid.Harness != "fake2" {
		t.Fatalf("child harness %q", kid.Harness)
	}
	// From here on a client watches the child's live events.
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"session:" + kid.ID}}, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.workspace("web/kid"); got.SpawnedBy != planner.ID || got.SpawnedByWorkspace != "web/plan" {
		t.Fatalf("spawned_by %q %q", got.SpawnedBy, got.SpawnedByWorkspace)
	}
	if len(proposals()) != 0 {
		t.Fatal("the proposal stays after the accept")
	}
	if err := e.call(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: p.Review.Proposal}, nil); err == nil {
		t.Fatal("a proposal was accepted twice")
	}
	waitSaid("web/plan", "echo: The person started the workspace web/kid you proposed (harness fake2)")

	// One level only: the child has no orchestration tools, and the
	// daemon refuses it too.
	say("web/kid", `MCPCALL:sulky.start_workspace {"prompt":"grandchild"}`, `mcp error: unknown tool "start_workspace"`)
	if err := e.call(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: kid.ID, Prompt: "grandchild"}, nil); err == nil || !strings.Contains(err.Error(), "one level only") {
		t.Fatalf("spawn from a child: %v", err)
	}

	// Prompt, wait, read.
	say("web/plan", `MCPCALL:sulky.workspaces {}`, "mcp ok: web/kid \"Fake session\" · fake2/a · branch sulky/kid · turn ended")
	say("web/plan", `MCPCALL:sulky.send_prompt {"workspace":"nope","text":"x"}`, "mcp error: nope is not a workspace you started (yours: web/kid)")
	say("web/plan", `MCPCALL:sulky.send_prompt {"workspace":"kid","text":"DELAY more work"}`, "mcp ok: Sent to web/kid")
	say("web/plan", `MCPCALL:sulky.wait {"timeout_s":30}`, "mcp ok: Changed:\nweb/kid: turn ended")
	say("web/plan", `MCPCALL:sulky.read_answer {"workspace":"web/kid"}`, "echo: DELAY more work")
	say("web/plan", `MCPCALL:sulky.wait {}`, "mcp ok: Nothing to wait for")

	// The child's transcript names the planner on the prompts it sent (the
	// first and send_prompt's, also one held for the turn), not on the
	// person's; a client cannot send as another agent; a restart folds the
	// log again and keeps it.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/kid"}, Text: "DELAY a turn of mine"}, nil)
	var held store.Session
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/kid"}, Text: "held from the plan", AfterTurn: true, From: planner.ID}, &held)
	if len(held.PromptsQueued) != 1 {
		t.Fatalf("not held behind the turn: %+v", held.PromptsQueued)
	}
	if f := held.PromptsQueued[0].From; f == nil || f.Session != planner.ID || f.Workspace != "web/plan" {
		t.Fatalf("a held prompt does not name its sender: %+v", held.PromptsQueued[0])
	}
	e.waitSummary("web/kid", "echo: held from the plan")
	// The live events named each prompt's sender as it went out.
	var live []string
	for timeout := time.After(10 * time.Second); len(live) < 4; {
		select {
		case ev := <-c.Events:
			var d struct {
				Kind, Method, Summary string
				From                  *attention.EntryFrom
			}
			if ev.Type != "session.event" || decode(ev.Data, &d) != nil || d.Kind != attention.KindPrompt || d.Method != "session/prompt" {
				continue
			}
			who := "person"
			if d.From != nil {
				who = d.From.Session + " " + d.From.Workspace
			}
			live = append(live, d.Summary+": "+who)
		case <-timeout:
			t.Fatalf("live prompts: %v", live)
		}
	}
	if got, want := strings.Join(live, "\n"), strings.Join([]string{
		`MCPCALL:sulky.start_workspace {"prompt":"grandchild"}: person`, "DELAY more work: " + planner.ID + " web/plan", "DELAY a turn of mine: person", "held from the plan: " + planner.ID + " web/plan",
	}, "\n"); got != want {
		t.Fatalf("live prompts:\n%s\nwant:\n%s", got, want)
	}
	for _, c := range []struct{ ref, from, want string }{
		{"web/kid", kid.ID, "is not in the workspace that started web/kid"},
		{"web/plan", planner.ID, "web/plan was not started by an agent"},
		{"web/kid", "nope", "no session nope"},
	} {
		err := e.call(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: c.ref}, Text: "x", From: c.from}, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("prompt to %s from %s: %v, want %q", c.ref, c.from, err, c.want)
		}
	}
	senders := func() string {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/kid"}}, &tr)
		var out []string
		for _, x := range tr.Entries {
			if x.Kind != attention.KindPrompt {
				continue
			}
			who := "person"
			if f := x.From; f != nil {
				who = f.Session + " " + f.Workspace + " " + f.Title
			}
			out = append(out, fmt.Sprintf("%.20s: %s", x.Text, strings.TrimSpace(who)))
		}
		return strings.Join(out, "\n")
	}
	pt := e.workspace("web/plan").Title
	from := strings.TrimSpace(planner.ID + " web/plan " + pt)
	want := strings.Join([]string{
		"hello child: " + from,
		"MCPCALL:sulky.start_: person",
		"DELAY more work: " + from,
		"DELAY a turn of mine: person",
		"held from the plan: " + from,
	}, "\n")
	if got := senders(); got != want {
		t.Fatalf("senders:\n%s\nwant:\n%s", got, want)
	}
	e.killDaemon()
	e.startDaemon()
	if got := senders(); got != want {
		t.Fatalf("senders after a restart:\n%s\nwant:\n%s", got, want)
	}

	// Declined with a reason: the planner is told.
	say("web/plan", `MCPCALL:sulky.start_workspace {"name":"later","prompt":"skip this"}`, "mcp ok: Proposed")
	ps = proposals()
	if len(ps) != 1 || ps[0].Review.Harness != "" {
		t.Fatalf("second proposal %+v", ps)
	}
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: ps[0].ID, Reason: "not now"}, nil)
	if len(proposals()) != 0 {
		t.Fatal("the declined proposal stays")
	}
	waitSaid("web/plan", `echo: I declined your proposal to start the workspace "later". Reason: not now`)

	// The planner's workspace archived: its proposal stays, decline only.
	say("web/plan", `MCPCALL:sulky.start_workspace {"name":"orphan","prompt":"after the plan"}`, "mcp ok: Proposed")
	e.must(api.MSessionStop, api.Target{Workspace: "web/plan"}, nil)
	e.waitEnded("web/plan")
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/plan", Force: true}, nil)
	ps = proposals()
	if len(ps) != 1 || !ps[0].Review.PlannerArchived || ps[0].Workspace != "web/plan" || ps[0].Review.Title != "orphan" {
		t.Fatalf("an archived planner's proposal: %+v", ps)
	}
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: planner.ID}, &kids)
	if len(kids.Proposals) != 1 || !kids.Proposals[0].PlannerArchived {
		t.Fatalf("children of an archived planner: %+v", kids.Proposals)
	}
	err = e.call(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: ps[0].Review.Proposal}, nil)
	if err == nil || !strings.Contains(err.Error(), "web/plan, which proposed this workspace, was archived: the proposal can only be declined") {
		t.Fatalf("accept with the planner archived: %v", err)
	}
	if ps = proposals(); len(ps) != 1 {
		t.Fatal("a refused accept dropped the proposal")
	}
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &wss)
	for _, w := range wss {
		if w.Name == "orphan" {
			t.Fatal("a refused accept made the workspace")
		}
	}
	e.must(api.MInboxAcknowledge, api.InboxEntryParams{Entry: ps[0].ID}, nil)
	if len(proposals()) != 0 {
		t.Fatal("the archived planner's proposal stays after the decline")
	}
	if b, _ := os.ReadFile(posted); strings.Count(string(b), toldKid) != 1 {
		t.Fatalf("the proposal was told more than once:\n%s", b)
	}

	// agent_workspaces = "start": at once, from the planner's branch.
	start("go/plan")
	gw := e.workspace("go/plan")
	os.WriteFile(filepath.Join(gw.Path, "plan.md"), []byte("the plan\n"), 0o644)
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "Plan"}} {
		if out, err := exec.Command("git", append([]string{"-C", gw.Path}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	say("go/plan", `MCPCALL:sulky.start_workspace {"harness":"fake2","name":"now","base":"parent","prompt":"right away"}`, "mcp ok: Started workspace go/now")
	e.waitSummary("go/now", "echo: right away")
	if _, err := os.Stat(filepath.Join(e.workspace("go/now").Path, "plan.md")); err != nil {
		t.Fatalf("base parent: the planner's commit is missing: %v", err)
	}
	if len(proposals()) != 0 {
		t.Fatal("a start that ran at once is in the inbox")
	}

	// approvals = "ask" with a harness that runs MCP tools unasked: start
	// still proposes.
	start("ask/plan")
	say("ask/plan", `MCPCALL:sulky.start_workspace {"prompt":"needs a yes"}`, "mcp ok: Proposed")
	if len(proposals()) != 1 {
		t.Fatal("no proposal under approvals = ask")
	}

	// agent_workspaces = "off": no tools, and the daemon refuses.
	off := start("off/plan")
	say("off/plan", `MCPCALL:sulky.start_workspace {"prompt":"x"}`, `mcp error: unknown tool "start_workspace"`)
	if err := e.call(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: off.ID, Prompt: "x"}, nil); err == nil || !strings.Contains(err.Error(), `agent_workspaces = "off"`) {
		t.Fatalf("spawn with off: %v", err)
	}

	// The setting through project.update.
	var pc api.ProjectConfig
	e.must(api.MProjectConfig, api.ProjectRef{Project: "web"}, &pc)
	if pc.AgentWorkspaces != "propose" {
		t.Fatalf("default agent_workspaces %q", pc.AgentWorkspaces)
	}
	v := "start"
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", AgentWorkspaces: &v}, &pc)
	if pc.AgentWorkspaces != "start" {
		t.Fatalf("updated agent_workspaces %q", pc.AgentWorkspaces)
	}
	bad := "maybe"
	if err := e.call(api.MProjectUpdate, api.ProjectUpdateParams{Project: "web", AgentWorkspaces: &bad}, nil); err == nil || !strings.Contains(err.Error(), "agent_workspaces") {
		t.Fatalf("invalid agent_workspaces: %v", err)
	}
}

// TestProposerHearsStartsTogether: proposals the person starts while the
// planner's turn runs reach it in one prompt after that turn, not in one
// turn each.
func TestProposerHearsStartsTogether(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/plan", Prompt: "hello"}, nil)
	planner := e.waitSummary("web/plan", "echo: hello")
	var props []string
	for _, name := range []string{"one", "two"} {
		var r api.WorkspaceSpawnResult
		e.must(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: planner.ID, Name: name, Prompt: "hello " + name}, &r)
		if r.Proposal == "" {
			t.Fatalf("%s was not proposed: %+v", name, r)
		}
		props = append(props, r.Proposal)
	}

	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/plan"}, Text: "HANG"}, nil)
	e.waitState("web/plan", attention.Running)
	for _, id := range props {
		e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: id}, nil)
	}
	held := e.session("web/plan").PromptsQueued
	if len(held) != 1 || !strings.Contains(held[0].Text, "workspace web/one you proposed") ||
		!strings.Contains(held[0].Text, "workspace web/two you proposed") {
		t.Fatalf("held for the planner: %+v", held)
	}

	e.must(api.MSessionCancel, api.Target{Workspace: "web/plan"}, nil)
	// The summary is the echo's last line: the second message.
	e.waitSummary("web/plan", "The person started the workspace web/two you proposed (harness fake). Follow it with sulky's tools workspaces, wait and read_answer.")
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/plan"}}, &tr)
	var prompts []string
	for _, x := range tr.Entries {
		if x.Kind == attention.KindPrompt {
			prompts = append(prompts, x.Text)
		}
	}
	if len(prompts) != 3 || prompts[1] != "HANG" || !strings.Contains(prompts[2], "web/one") || !strings.Contains(prompts[2], "web/two") {
		t.Fatalf("the planner's prompts: %q", prompts)
	}
	// The accepted workspaces' agents start after the call returns; wait
	// for them, so the teardown stops their sessions instead of missing
	// shims that come up after it looked.
	e.waitSummary("web/one", "echo: hello one")
	e.waitSummary("web/two", "echo: hello two")
}

// TestAgentWorkspaceLimit: under agent_workspaces = "start" a planner
// starts at most max_agent_workspaces workspaces that are not archived;
// the next becomes a proposal that says why, which the person may still
// start. Archiving one frees its place; 0 lifts the limit.
func TestAgentWorkspaceLimit(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "go")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.go]
harness              = "fake"
agent_workspaces     = "start"
max_agent_workspaces = 2
[[project.go.repo]]
name = "go"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "go", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "go/plan", Prompt: "hello"}, nil)
	planner := e.waitSummary("go/plan", "echo: hello")
	spawn := func(name string) api.WorkspaceSpawnResult {
		t.Helper()
		var res api.WorkspaceSpawnResult
		e.must(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: planner.ID, Name: name, Prompt: "task " + name}, &res)
		return res
	}
	for _, n := range []string{"one", "two"} {
		if res := spawn(n); !res.Started || res.Limit != 0 {
			t.Fatalf("%s under the limit: %+v", n, res)
		}
	}
	res := spawn("three")
	if res.Started || res.Proposal == "" || res.Limit != 2 ||
		!strings.Contains(res.Note, "at most 2 workspaces at once (max_agent_workspaces)") || !strings.Contains(res.Note, "waits in the inbox as a proposal") {
		t.Fatalf("over the limit: %+v", res)
	}
	// The agent's tool says why.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "go/plan"},
		Text: `MCPCALL:sulky.start_workspace {"name":"four","prompt":"task four"}`}, nil)
	e.eventually(10*time.Second, "the agent's tool says why it waits", func() bool {
		s := e.session("go/plan")
		return s.State == attention.AwaitingInput && strings.HasPrefix(s.LastSummary, "mcp ok: Proposed, not started") &&
			strings.Contains(answerOf(e, "go/plan"), "at most 2 workspaces at once (max_agent_workspaces)")
	})
	var kids api.WorkspaceChildrenResult
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: planner.ID}, &kids)
	if len(kids.Children) != 2 || len(kids.Proposals) != 2 {
		t.Fatalf("children %+v", kids)
	}

	// The person decides over the limit: an accepted proposal starts.
	var w store.Workspace
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: res.Proposal}, &w)
	if w.Ref() != "go/three" {
		t.Fatalf("accepted %+v", w)
	}
	e.waitSummary("go/three", "echo: task three")

	// Three run now; archiving two leaves one, so the next starts.
	e.waitSummary("go/one", "echo: task one")
	e.waitSummary("go/two", "echo: task two")
	for _, ref := range []string{"go/one", "go/two"} {
		e.must(api.MSessionStop, api.Target{Workspace: ref}, nil)
		e.waitEnded(ref)
		e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: ref, Force: true}, nil)
	}
	if res := spawn("five"); !res.Started {
		t.Fatalf("after archiving: %+v", res)
	}
	// A started workspace has its session once it is set up: wait for it,
	// or the teardown finds none to stop and its shim outlives the test.
	e.waitSummary("go/five", "echo: task five")
	if res := spawn("six"); res.Started || res.Limit != 2 {
		t.Fatalf("at the limit again: %+v", res)
	}

	// 0: no limit; a negative value removes the key (the default, 3).
	var pc api.ProjectConfig
	zero, unset := 0, -1
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "go", MaxAgentWorkspaces: &zero}, &pc)
	if pc.MaxAgentWorkspaces != 0 {
		t.Fatalf("max_agent_workspaces %d", pc.MaxAgentWorkspaces)
	}
	if res := spawn("seven"); !res.Started {
		t.Fatalf("without a limit: %+v", res)
	}
	e.waitSummary("go/seven", "echo: task seven")
	e.must(api.MProjectUpdate, api.ProjectUpdateParams{Project: "go", MaxAgentWorkspaces: &unset}, &pc)
	if pc.MaxAgentWorkspaces != 3 {
		t.Fatalf("default max_agent_workspaces %d", pc.MaxAgentWorkspaces)
	}
	if b, _ := os.ReadFile(e.layout.Config()); strings.Contains(string(b), "max_agent_workspaces") {
		t.Fatalf("the key stays:\n%s", b)
	}
	if res := spawn("eight"); res.Started || res.Limit != 3 {
		t.Fatalf("at the default limit: %+v", res)
	}
}

// TestPlannerWaitHoldsInbox: while a planner is inside sulky's wait, a
// workspace it started whose turn ended stays out of the inbox and its
// count (it keeps its state everywhere else), also across a daemon
// restart, and comes back when the wait returns. The planner's trail
// carries its calls of sulky's tools with input and answer.
// TestAgentWorkspaceStop: a planner names the stop its workspace's agent
// starts in. The stop goes with the proposal and the person may change it;
// a project that asks before edits takes only plan and ask, and under
// agent_workspaces = "start" edits or auto beyond the project's stop wait
// for the person.
func TestAgentWorkspaceStop(t *testing.T) {
	e := newEnv(t)
	tmp := t.TempDir()
	for _, name := range []string{"web", "go", "goauto", "ask"} {
		gitRepo(t, filepath.Join(tmp, name))
	}
	cfg := func(askApprovals string) string {
		return fmt.Sprintf(`
[harness.fake]
command   = [%[1]q]
auth      = "provider"
ask_mode  = "default"
ask_modes = ["default", "plan"]
stops     = { plan = ["plan"], ask = ["default"], edits = ["acceptEdits"], auto = ["auto"] }

[harness.noplan]
command = [%[1]q]
auth    = "provider"
stops   = { ask = ["default"], auto = ["auto"] }

[project.web]
harness   = "fake"
%[6]s
[[project.web.repo]]
name = "web"
path = %[2]q

[project.go]
harness          = "fake"
agent_workspaces = "start"
[[project.go.repo]]
name = "go"
path = %[3]q

[project.goauto]
harness          = "fake"
agent_workspaces = "start"
stop             = "auto"
[[project.goauto.repo]]
name = "goauto"
path = %[4]q

[project.ask]
harness          = "fake"
approvals        = "ask"
agent_workspaces = "start"
[[project.ask.repo]]
name = "ask"
path = %[5]q
`, fakeBin, filepath.Join(tmp, "web"), filepath.Join(tmp, "go"), filepath.Join(tmp, "goauto"), filepath.Join(tmp, "ask"), askApprovals)
	}
	e.writeConfig(cfg(""))
	e.startDaemon()

	planner := func(ref string) store.Session {
		t.Helper()
		p, n, _ := strings.Cut(ref, "/")
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: p, Name: n}, nil)
		e.must(api.MSessionStart, api.SessionStartParams{Workspace: ref, Prompt: "hello"}, nil)
		return e.waitSummary(ref, "echo: hello")
	}
	spawn := func(s store.Session, name, stop string) (api.WorkspaceSpawnResult, error) {
		var res api.WorkspaceSpawnResult
		err := e.call(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: s.ID, Name: name, Prompt: "task " + name, Stop: stop}, &res)
		return res, err
	}
	stopOf := func(ref, want string) {
		t.Helper()
		_, name, _ := strings.Cut(ref, "/")
		e.waitSummary(ref, "echo: task "+name)
		if s := e.session(ref); s.Stop != want {
			t.Fatalf("%s starts in stop %q, want %q", ref, s.Stop, want)
		}
	}
	proposal := func(id string) api.InboxEntry {
		t.Helper()
		for _, x := range e.inboxAll() {
			if x.Review != nil && x.Review.Kind == api.ReviewWorkspaceProposed && x.Review.Proposal == id {
				return x
			}
		}
		t.Fatalf("no proposal %s in the inbox", id)
		return api.InboxEntry{}
	}

	// Propose: the stop goes with the proposal, from the agent's tool too.
	web := planner("web/plan")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/plan"},
		Text: `MCPCALL:sulky.start_workspace {"name":"first","prompt":"task first","stop":"plan"}`}, nil)
	e.eventually(10*time.Second, "the proposal from the tool", func() bool {
		s := e.session("web/plan")
		return s.State == attention.AwaitingInput && strings.HasPrefix(s.LastSummary, "mcp ok: Proposed (proposal ")
	})
	var kids api.WorkspaceChildrenResult
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: web.ID}, &kids)
	if len(kids.Proposals) != 1 || kids.Proposals[0].Stop != "plan" {
		t.Fatalf("proposals %+v", kids.Proposals)
	}
	first := kids.Proposals[0].ID
	if r := proposal(first).Review; r.Stop != "plan" {
		t.Fatalf("the inbox entry's stop %q", r.Stop)
	}
	// Accepted as proposed, it starts in plan; another stop the person
	// picks wins, and survives another harness.
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: first}, nil)
	stopOf("web/first", "plan")
	res, err := spawn(web, "second", "plan")
	if err != nil || res.Started {
		t.Fatalf("second: %+v %v", res, err)
	}
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: res.Proposal, Harness: "noplan", Stop: "auto"}, nil)
	stopOf("web/second", "auto")
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: web.ID}, &kids)
	for _, c := range kids.Children {
		if want := map[string]string{"web/first": "plan", "web/second": "auto"}[c.Workspace]; c.Stop != want {
			t.Fatalf("child %s stop %q, want %q", c.Workspace, c.Stop, want)
		}
	}

	// Values that cannot start fail in the agent's call.
	for _, c := range []struct{ stop, harness, want string }{
		{"yolo", "", `no stop "yolo"`},
		{"plan", "noplan", `harness noplan has no stop "plan"`},
	} {
		var r api.WorkspaceSpawnResult
		err := e.call(api.MWorkspaceSpawn, api.WorkspaceSpawnParams{Session: web.ID, Harness: c.harness, Prompt: "x", Stop: c.stop}, &r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("stop %q on %q: %v, want %q", c.stop, c.harness, err, c.want)
		}
	}

	// Start: plan and ask start at once, edits and auto beyond the
	// project's stop wait for the person, and say why.
	gop := planner("go/plan")
	for _, stop := range []string{"plan", "ask"} {
		if res, err := spawn(gop, "go-"+stop, stop); err != nil || !res.Started {
			t.Fatalf("start in %s: %+v %v", stop, res, err)
		}
		stopOf("go/go-"+stop, stop)
	}
	for _, stop := range []string{"edits", "auto"} {
		res, err := spawn(gop, "held-"+stop, stop)
		if err != nil || res.Started || res.Stop != stop || res.Proposal == "" || !strings.Contains(res.Note, "more than this project's stop ask") {
			t.Fatalf("start in %s: %+v %v", stop, res, err)
		}
	}
	// The person's own stop = "auto" lets an agent start in auto.
	gauto := planner("goauto/plan")
	if res, err := spawn(gauto, "free", "auto"); err != nil || !res.Started {
		t.Fatalf("auto under the project's auto: %+v %v", res, err)
	}
	stopOf("goauto/free", "auto")

	// A project that asks before edits takes plan and ask only.
	ask := planner("ask/plan")
	for _, stop := range []string{"edits", "auto"} {
		if _, err := spawn(ask, "no-"+stop, stop); err == nil || !strings.Contains(err.Error(), `approvals = "ask"`) {
			t.Fatalf("%s in a project that asks: %v", stop, err)
		}
	}
	if res, err := spawn(ask, "fine", "plan"); err != nil || !res.Started {
		t.Fatalf("plan in a project that asks: %+v %v", res, err)
	}
	stopOf("ask/fine", "plan")

	// A project that came to ask after the proposal: an auto proposal is
	// refused and stays; the person starts it in plan.
	res, err = spawn(web, "later", "auto")
	if err != nil || res.Started {
		t.Fatalf("later: %+v %v", res, err)
	}
	e.writeConfig(cfg(`approvals = "ask"`))
	e.must(api.MConfigReload, nil, nil)
	if err := e.call(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: res.Proposal}, nil); err == nil ||
		!strings.Contains(err.Error(), `approvals = "ask"`) {
		t.Fatalf("auto accepted in a project that asks: %v", err)
	}
	if r := proposal(res.Proposal).Review; r.Stop != "auto" {
		t.Fatalf("the refused proposal's stop %q", r.Stop)
	}
	e.must(api.MWorkspaceAcceptProposal, api.WorkspaceAcceptProposalParams{Proposal: res.Proposal, Stop: "plan"}, nil)
	stopOf("web/later", "plan")
}

func TestPlannerWaitHoldsInbox(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "go")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.go]
harness          = "fake"
agent_workspaces = "start"
[[project.go.repo]]
name = "go"
path = %q
`, fakeBin, repo))
	e.startDaemon()
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"all"}}, nil); err != nil {
		t.Fatal(err)
	}
	inboxEvent := func() {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case ev := <-c.Events:
				if ev.Type == bus.InboxChanged {
					return
				}
			case <-timeout:
				t.Fatal("no inbox.changed event")
			}
		}
	}
	say := func(ref, text, want string) {
		t.Helper()
		before := e.session(ref).StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
		e.eventually(20*time.Second, ref+": no answer with "+want, func() bool {
			s := e.session(ref)
			return s.State == attention.AwaitingInput && s.StateSince != before && strings.Contains(s.LastSummary, want)
		})
	}
	listed := func(ref string) bool {
		for _, x := range e.inbox() {
			if x.Workspace == ref && x.ID == "session:"+x.SessionID {
				return true
			}
		}
		return false
	}
	goInbox := func() int {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, p := range st.Projects {
			if p.ID == "go" {
				return p.Inbox
			}
		}
		return -1
	}

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "go", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "go/plan", Prompt: "hello"}, nil)
	e.waitSummary("go/plan", "echo: hello")
	say("go/plan", `MCPTOOL:sulky.start_workspace {"name":"done","harness":"fake","model":"m1","prompt":"first job"}`, "mcp ok: Started workspace go/done")
	e.waitSummary("go/done", "echo: first job")
	say("go/plan", `MCPTOOL:sulky.start_workspace {"name":"busy","prompt":"HANG on this"}`, "mcp ok: Started workspace go/busy")
	e.waitState("go/busy", attention.Running)
	if !listed("go/done") {
		t.Fatal("a finished turn of a started workspace is not in the inbox")
	}
	if n := goInbox(); n != 2 { // the planner and go/done
		t.Fatalf("inbox count before the wait %d", n)
	}

	// The planner waits for both: go/done leaves the inbox and its count,
	// and keeps its state; clients hear of it.
	for len(c.Events) > 0 {
		<-c.Events // what came before
	}
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "go/plan"}, Text: `MCPTOOL:sulky.wait {"workspaces":["done","go/busy"],"timeout_s":4}`}, nil)
	inboxEvent()
	e.eventually(10*time.Second, "go/done stays in the inbox while the planner waits", func() bool { return !listed("go/done") })
	if n := goInbox(); n != 0 { // the planner runs, go/done is held back
		t.Fatalf("inbox count while waiting %d", n)
	}
	if s := e.statusRow("go/done").Session; s == nil || s.State != attention.AwaitingInput {
		t.Fatalf("go/done's own state while held back: %+v", s)
	}

	// A restart folds the planner's log again: the wait still holds.
	e.killDaemon()
	e.startDaemon()
	e.eventually(10*time.Second, "the sessions are not recovered", func() bool {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		return st.Recovering == 0
	})
	if listed("go/done") || e.session("go/plan").State != attention.Running {
		t.Fatalf("go/done is back in the inbox after a restart while the planner still waits: %+v", e.inbox())
	}

	// The wait returns (its timeout, go/busy still works): go/done is back.
	e.eventually(20*time.Second, "the planner's wait did not return", func() bool {
		s := e.session("go/plan")
		return s.State == attention.AwaitingInput && strings.Contains(answerOf(e, "go/plan"), "Nothing changed within 4s")
	})
	if !listed("go/done") {
		t.Fatalf("go/done is not back in the inbox after the wait: %+v", e.inbox())
	}
	if n := goInbox(); n != 2 {
		t.Fatalf("inbox count after the wait %d", n)
	}

	// The trail: the tool, its input and its answer.
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "go/plan"}}, &tr)
	var calls []string
	for _, x := range tr.Entries {
		if x.Kind != attention.KindToolCall {
			continue
		}
		if x.Sulky == nil {
			t.Fatalf("a call of sulky's tools without its words: %+v", x)
		}
		in, _ := json.Marshal(x.Sulky.Input)
		calls = append(calls, fmt.Sprintf("%s %s %s → %s", x.ToolStatus, x.Sulky.Tool, in, firstLineOf(x.Sulky.Result)))
	}
	want := strings.Join([]string{
		`completed start_workspace {"prompt":"first job","harness":"fake","model":"m1","name":"done"} → Started workspace go/done. Its agent begins once the workspace is ready; use wait to follow it and read_answer for what it says.`,
		`completed start_workspace {"prompt":"HANG on this","name":"busy"} → Started workspace go/busy. Its agent begins once the workspace is ready; use wait to follow it and read_answer for what it says.`,
		`completed wait {"workspaces":["done","go/busy"],"timeout_s":4} → Nothing changed within 4s. Call wait again to keep waiting.`,
	}, "\n")
	if got := strings.Join(calls, "\n"); got != want {
		t.Fatalf("planner's calls:\n%s\nwant:\n%s", got, want)
	}
}

// TestPlannerWaitHoldsAfterReturn: a planner's wait returns because the
// started workspace needs it, and the planner goes on in the same turn.
// Until that turn ends the workspace stays out of the inbox and its
// counts, also after a restart, and sends no notification of its own: the
// planner answers it. The turn's end brings it back.
func TestPlannerWaitHoldsAfterReturn(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "go")
	gitRepo(t, repo)
	fake := filepath.Join(e.layout.Home, "osascript")
	os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	e.extraEnv = []string{"SULKY_TEST_OSASCRIPT=" + fake, "SULKY_TEST_NOTIFY_SETTLE=300ms"}
	e.writeConfig(fmt.Sprintf(`
[notify]
macos        = true
min_interval = "0s"

[harness.fake]
command = [%q]
auth    = "provider"

[project.go]
harness          = "fake"
agent_workspaces = "start"
[[project.go.repo]]
name = "go"
path = %q
`, fakeBin, repo))
	e.startDaemon()

	// notes collects the notifications of the daemon that runs now.
	var mu sync.Mutex
	var notes []api.Notification
	listen := func() {
		t.Helper()
		c, err := api.Dial(e.layout.APISocket())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if err := c.Call(context.Background(), api.MSubscribe, api.SubscribeParams{Topics: []string{"notify"}}, nil); err != nil {
			t.Fatal(err)
		}
		go func() {
			for ev := range c.Events {
				var n api.Notification
				b, _ := json.Marshal(ev.Data)
				json.Unmarshal(b, &n)
				mu.Lock()
				notes = append(notes, n)
				mu.Unlock()
			}
		}()
	}
	// notified: a notification about the session's state since then.
	notified := func(sessionID string, since int64) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, n := range notes {
			if n.SessionID == sessionID && n.StateSince >= since {
				return true
			}
		}
		return false
	}
	listed := func(ref string) bool {
		for _, x := range e.inbox() {
			if x.Workspace == ref && x.ID == "session:"+x.SessionID {
				return true
			}
		}
		return false
	}
	goInbox := func() int {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		for _, p := range st.Projects {
			if p.ID == "go" {
				return p.Inbox
			}
		}
		return -1
	}
	listen()

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "go", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "go/plan", Prompt: "hello"}, nil)
	e.waitSummary("go/plan", "echo: hello")
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "go/plan"},
		Text: `MCPTOOL:sulky.start_workspace {"name":"kid","harness":"fake","prompt":"first job"}`}, nil)
	e.waitSummary("go/kid", "echo: first job")
	e.eventually(10*time.Second, "the planner did not start go/kid", func() bool {
		s := e.session("go/plan")
		return s.State == attention.AwaitingInput && strings.Contains(s.LastSummary, "Started workspace go/kid")
	})

	// The kid works a while; the planner waits for it and goes on after.
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "go/kid"}, Text: "DELAY SLOW second job"}, nil)
	e.waitState("go/kid", attention.Running)
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "go/plan"},
		Text: `MCPTOOL:sulky.wait {"workspaces":["kid"],"timeout_s":30} HANG`}, nil)
	e.eventually(20*time.Second, "the planner's wait did not return for go/kid", func() bool {
		return strings.Contains(answerOf(e, "go/plan"), "Changed:\ngo/kid")
	})
	kid := e.session("go/kid")
	if kid.State != attention.AwaitingInput {
		t.Fatalf("go/kid after the wait: %s", kid.State)
	}
	if e.session("go/plan").State != attention.Running {
		t.Fatalf("the planner's turn ended with its wait: %s", e.session("go/plan").State)
	}
	if listed("go/kid") {
		t.Errorf("go/kid is back in the inbox while the planner's turn goes on: %+v", e.inbox())
	}
	if n := goInbox(); n != 0 {
		t.Errorf("inbox count while the planner goes on after its wait %d", n)
	}
	// Past the notifier's settle: nothing for the kid.
	since := time.UnixMilli(kid.StateSince)
	e.eventually(10*time.Second, "time does not pass", func() bool { return time.Since(since) > 1500*time.Millisecond })
	if notified(kid.ID, kid.StateSince) {
		t.Fatalf("go/kid notified while the planner answers it: %+v", notes)
	}

	// A restart folds the planner's log again: the hold stays.
	e.killDaemon()
	e.startDaemon()
	listen()
	e.eventually(10*time.Second, "the sessions are not recovered", func() bool {
		var st api.StatusResult
		e.must(api.MStatus, nil, &st)
		return st.Recovering == 0
	})
	if listed("go/kid") || e.session("go/plan").State != attention.Running {
		t.Fatalf("go/kid is back in the inbox after a restart while the planner's turn goes on: %+v", e.inbox())
	}

	// The planner's turn ends: the kid is back, and only the planner tells.
	plan := e.session("go/plan")
	e.must(api.MSessionCancel, api.Target{Workspace: "go/plan"}, nil)
	e.eventually(10*time.Second, "the planner's turn end did not notify", func() bool { return notified(plan.ID, plan.StateSince+1) })
	if !listed("go/kid") {
		t.Fatalf("go/kid is not back in the inbox after the planner's turn: %+v", e.inbox())
	}
	if notified(kid.ID, kid.StateSince) {
		t.Fatalf("go/kid notified after the planner's turn: %+v", notes)
	}
}

func firstLineOf(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// answerOf is the agent's last message.
func answerOf(e *env, ref string) string {
	var tr api.SessionTranscriptResult
	e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, Limit: 5}, &tr)
	out := ""
	for _, x := range tr.Entries {
		if x.Kind == "message" {
			out = x.Text
		}
	}
	return out
}

// TestSulkyToolsThroughEnv: a harness with mcp_config_env (Codex) gets
// sulky's MCP server in that variable, with tool_timeout_sec above its
// wait_max, merged into its own value there, and not in session/new; the
// project's servers stay in session/new. It holds for a start, a reclaim
// and a fork, and Codex's failed report on a server it skipped is no
// failed tool on the trail.
func TestSulkyToolsThroughEnv(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[harness.cx]
command        = [%q]
auth           = "provider"
mcp_config_env = "CODEX_CONFIG"
wait_max       = 400
# One's own config: a server "docs" there wins over the project's.
env            = { CODEX_CONFIG = '{"model":"own","mcp_servers":{"docs":{"command":"/bin/echo"}}}' }

[project.web]
harness = "cx"
[[project.web.repo]]
name = "web"
path = %q
[[project.web.mcp]]
name    = "docs"
command = ["/bin/echo"]
[[project.web.mcp]]
name    = "more"
command = ["/bin/echo"]
`, fakeBin, repo))
	e.startDaemon()

	say := func(ref, text string, want ...string) {
		t.Helper()
		before := e.session(ref).StateSince
		e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: ref}, Text: text}, nil)
		got := ""
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if s := e.session(ref); s.State == attention.AwaitingInput && s.StateSince != before {
				got = answerOf(e, ref)
				break
			}
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Fatalf("%s %s: want %q in the answer, have %q", ref, text, w, got)
			}
		}
	}
	noFailedTool := func(ref string) {
		t.Helper()
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: ref}, Limit: 200}, &tr)
		for _, x := range tr.Entries {
			if x.Kind == attention.EntryToolFailed || x.Kind == "tool_call" && strings.Contains(x.Text, "startup") {
				t.Fatalf("%s: on the trail: %+v", ref, x)
			}
		}
	}

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "a"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/a", Prompt: "hello"}, nil)
	e.waitSummary("web/a", "echo: hello")
	// session/new had docs (skipped: the config has one) and more; the
	// config docs and sulky.
	say("web/a", "MCP", "mcp=more,docs,sulky")
	say("web/a", "ENV:CODEX_CONFIG", `"model":"own"`, `"docs":{"command":"/bin/echo"}`,
		`"--orchestrate","--max-wait","400"`, `"tool_timeout_sec":520`)
	say("web/a", "MCPCALL:sulky.wait {}", "mcp ok: Nothing to wait for")
	say("web/a", "MCPTOOL:sulky.pr_status {}", "mcp ok: ")
	noFailedTool("web/a")

	// A reclaim launches anew: the variable is set again.
	e.must(api.MSessionStop, api.Target{Workspace: "web/a"}, nil)
	e.waitEnded("web/a")
	e.must(api.MSessionReclaim, api.Target{Workspace: "web/a"}, nil)
	e.waitState("web/a", attention.AwaitingInput)
	say("web/a", "MCPCALL:sulky.wait {}", "mcp ok: Nothing to wait for")
	say("web/a", "ENV:CODEX_CONFIG", `"tool_timeout_sec":520`)

	// So does a fork.
	e.must(api.MSessionFork, api.SessionForkParams{Target: api.Target{Workspace: "web/a"}}, nil)
	e.waitState("web/a", attention.AwaitingInput)
	say("web/a", "MCPCALL:sulky.wait {}", "mcp ok: Nothing to wait for")
	noFailedTool("web/a")
}

// TestAcceptProposals: workspace.accept_proposals starts every open
// proposal of a planner; one that fails is reported, stays in the inbox
// and does not stop the others, and the idle planner hears about both
// starts in one prompt, not one turn each.
func TestAcceptProposals(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	cfg := func(second bool) string {
		c := fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"
`, fakeBin)
		if second {
			c += fmt.Sprintf(`
[harness.fake2]
command = [%q]
auth    = "provider"
`, fakeBin)
		}
		return c + fmt.Sprintf(`
[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
`, repo)
	}
	e.writeConfig(cfg(true))
	e.startDaemon()

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "plan"}, nil)
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/plan", Prompt: "hello"}, nil)
	planner := e.waitSummary("web/plan", "echo: hello")
	for _, p := range []api.WorkspaceSpawnParams{
		{Session: planner.ID, Name: "one", Prompt: "hello one"},
		{Session: planner.ID, Name: "two", Prompt: "hello two"},
		{Session: planner.ID, Name: "gone", Prompt: "hello gone", Harness: "fake2"},
	} {
		var r api.WorkspaceSpawnResult
		e.must(api.MWorkspaceSpawn, p, &r)
		if r.Proposal == "" {
			t.Fatalf("%s was not proposed: %+v", p.Name, r)
		}
	}
	// The third proposal's harness leaves config.toml: its start fails.
	e.writeConfig(cfg(false))
	e.must(api.MConfigReload, nil, nil)

	if err := e.call(api.MWorkspaceAcceptProposals, api.WorkspaceAcceptProposalsParams{Proposals: []string{"x"}, From: "web/plan"}, nil); err == nil {
		t.Fatal("proposals and from together were accepted")
	}
	var res api.WorkspaceAcceptProposalsResult
	e.must(api.MWorkspaceAcceptProposals, api.WorkspaceAcceptProposalsParams{From: "web/plan"}, &res)
	if len(res.Items) != 3 ||
		!res.Items[0].Done || res.Items[0].Workspace != "web/one" ||
		!res.Items[1].Done || res.Items[1].Workspace != "web/two" ||
		res.Items[2].Done || res.Items[2].Workspace != "" || !strings.Contains(res.Items[2].Error, "fake2") {
		t.Fatalf("items: %+v", res.Items)
	}
	var kids api.WorkspaceChildrenResult
	e.must(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: planner.ID}, &kids)
	if len(kids.Proposals) != 1 || kids.Proposals[0].ID != res.Items[2].Proposal {
		t.Fatalf("the failed proposal did not stay: %+v", kids.Proposals)
	}

	var again api.WorkspaceAcceptProposalsResult
	e.must(api.MWorkspaceAcceptProposals, api.WorkspaceAcceptProposalsParams{Proposals: []string{"wsproposal:nothere"}}, &again)
	if len(again.Items) != 1 || again.Items[0].Proposal != "nothere" || again.Items[0].Done || !strings.Contains(again.Items[0].Error, "no workspace proposal") {
		t.Fatalf("an unknown proposal: %+v", again.Items)
	}

	// One prompt for both starts.
	var prompts []string
	e.eventually(10*time.Second, "the planner did not hear about the starts", func() bool {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Workspace: "web/plan"}}, &tr)
		prompts = prompts[:0]
		for _, x := range tr.Entries {
			if x.Kind == attention.KindPrompt {
				prompts = append(prompts, x.Text)
			}
		}
		return len(prompts) >= 2
	})
	if len(prompts) != 2 || !strings.Contains(prompts[1], "started 2 workspaces you proposed") ||
		!strings.Contains(prompts[1], "web/one (harness fake)") || !strings.Contains(prompts[1], "web/two (harness fake)") {
		t.Fatalf("the planner's prompts: %q", prompts)
	}
	e.waitSummary("web/one", "echo: hello one")
	e.waitSummary("web/two", "echo: hello two")
}
