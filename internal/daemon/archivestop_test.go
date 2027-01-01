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
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// TestArchiveStopsAgent: with stop, archive stops an agent that waits for
// you and one mid-turn, under the workspace's lock, and checks again; an
// open approval still refuses. main archives like a direct workspace and
// a fresh main follows; prune with stop takes the waiting agents along.
func TestArchiveStopsAgent(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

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

	check := func(ref string, stop bool) api.ArchiveCheck {
		t.Helper()
		var chk api.WorkspaceArchiveCheckResult
		e.must(api.MWorkspaceArchiveCheck, api.WorkspaceArchiveParams{Workspace: ref, Stop: stop}, &chk)
		for _, c := range chk.Checks {
			if c.Kind == "stop" || c.Kind == "session" {
				return c
			}
		}
		t.Fatalf("%s: no session check in %+v", ref, chk.Checks)
		return api.ArchiveCheck{}
	}

	// An agent that waits for you.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "waits", Prompt: "hello"}, nil)
	e.waitSession("web/waits")
	waits := e.waitState("web/waits", attention.AwaitingInput)
	if c := check("web/waits", false); c.Kind != "stop" || c.OK || c.Message == nil || c.Message.ID != msg.SessionActive {
		t.Fatalf("without stop: %+v", c)
	}
	if err := e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/waits"}, nil); err == nil || !strings.Contains(err.Error(), "--stop") {
		t.Fatalf("archive without stop: %v", err)
	}
	if c := check("web/waits", true); c.Kind != "stop" || !c.OK || c.MidTurn || c.Message.ID != msg.AgentStops {
		t.Fatalf("with stop: %+v", c)
	}
	var ar api.WorkspaceArchiveResult
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/waits", Stop: true}, &ar)
	if ar.Stopped != waits.ID || ar.Main != "" {
		t.Fatalf("archive result: %+v", ar)
	}
	var ended store.Session
	e.must(api.MSessionGet, api.Target{Session: waits.ID}, &ended)
	if ended.EndedAt == 0 {
		t.Fatalf("stopped session not ended: %+v", ended)
	}

	// An agent mid-turn: its turn ends unfinished.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "works", Prompt: "HANG"}, nil)
	e.waitSession("web/works")
	works := e.waitState("web/works", attention.Running)
	if c := check("web/works", true); c.Kind != "stop" || !c.OK || !c.MidTurn || c.Message.ID != msg.AgentStopsMidTurn {
		t.Fatalf("mid-turn: %+v", c)
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/works", Stop: true}, &ar)
	if ar.Stopped != works.ID {
		t.Fatalf("mid-turn archive: %+v", ar)
	}

	// An open approval refuses even with stop, and nothing is stopped.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "asks", Prompt: "PERMIT"}, nil)
	e.waitSession("web/asks")
	e.waitState("web/asks", attention.NeedsApproval)
	if c := check("web/asks", true); c.Kind != "session" || c.OK || c.Message.ID != msg.ApprovalOpen {
		t.Fatalf("approval: %+v", c)
	}
	if err := e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/asks", Stop: true}, nil); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("archive with an open approval: %v", err)
	}
	if s := e.session("web/asks"); s.EndedAt != 0 {
		t.Fatal("a refused archive stopped the agent")
	}

	// main: archived with its agent; a fresh main follows, the old one
	// restores as a direct workspace.
	mainOf := func() store.Workspace {
		t.Helper()
		var wss []store.Workspace
		e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &wss)
		for _, w := range wss {
			if w.Name == "main" {
				return w
			}
		}
		t.Fatalf("no main in %+v", wss)
		return store.Workspace{}
	}
	main := mainOf()
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/main", Prompt: "hello"}, nil)
	e.waitState("web/main", attention.AwaitingInput)
	ar = api.WorkspaceArchiveResult{}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/main", Stop: true}, &ar)
	if ar.Main != "web/main" || ar.Stopped == "" {
		t.Fatalf("main archive: %+v", ar)
	}
	fresh := mainOf()
	if fresh.ID == main.ID || fresh.Kind != store.KindMain || fresh.Path != main.Path {
		t.Fatalf("fresh main: %+v (old %s)", fresh, main.ID)
	}
	var ss api.WorkspaceSessionsResult
	e.must(api.MWorkspaceSessions, api.WorkspaceSessionsParams{Workspace: "web/main"}, &ss)
	if len(ss.Sessions) != 0 {
		t.Fatalf("the fresh main has runs: %+v", ss.Sessions)
	}
	var rr api.WorkspaceRestoreResult
	if err := e.call(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: main.ID}, &rr); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("restore of main under its own name: %v", err)
	}
	e.must(api.MWorkspaceRestore, api.WorkspaceRestoreParams{Workspace: main.ID, Name: "old-main"}, &rr)
	if rr.Workspace.Kind != store.KindDirect || rr.Workspace.Path != repo || rr.Workspace.RestoredFrom != main.ID {
		t.Fatalf("restored main: %+v", rr.Workspace)
	}

	// prune --stop: the waiting agent goes with its workspace, the one
	// mid-turn keeps it.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "idle", Prompt: "hello"}, nil)
	e.waitSession("web/idle")
	e.waitState("web/idle", attention.AwaitingInput)
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "busy", Prompt: "HANG"}, nil)
	e.waitSession("web/busy")
	e.waitState("web/busy", attention.Running)
	items := func(res api.WorkspacePruneResult) map[string]api.PruneItem {
		m := map[string]api.PruneItem{}
		for _, it := range res.Items {
			m[it.Workspace] = it
		}
		return m
	}
	var pr api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "web"}, &pr)
	if got := items(pr); got["web/idle"].Keep != "session active" || got["web/busy"].Keep != "session active" {
		t.Fatalf("prune without stop: %+v", pr.Items)
	}
	pr = api.WorkspacePruneResult{}
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "web", Stop: true, Apply: true}, &pr)
	got := items(pr)
	if it := got["web/idle"]; !it.Stops || !it.Done || it.Keep != "" {
		t.Fatalf("prune --stop, waiting agent: %+v", it)
	}
	if it := got["web/busy"]; it.Keep != "agent working" || it.Done || it.Stops {
		t.Fatalf("prune --stop, agent mid-turn: %+v", it)
	}
	if it := got["web/asks"]; it.Keep != "approval waits" || it.Done {
		t.Fatalf("prune --stop, open approval: %+v", it)
	}
	if s := e.session("web/busy"); s.EndedAt != 0 {
		t.Fatal("prune stopped an agent mid-turn")
	}
}

// TestArchiveStopLooksAgain: archive decides to stop an agent that waits
// for you, then reads each repo's status, which can take seconds; an
// approval the agent opens in between (a prompt takes no workspace lock)
// refuses the stop, as one open at the checks would, and nothing is
// stopped or archived. The daemon holds between the checks and the stop
// for the test (SULKY_TEST_ARCHIVE_GATE).
func TestArchiveStopLooksAgain(t *testing.T) {
	e := newEnv(t)
	gate := filepath.Join(t.TempDir(), "gate")
	e.extraEnv = []string{"SULKY_TEST_ARCHIVE_GATE=" + gate}
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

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

	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "waits", Prompt: "hello"}, nil)
	e.waitSession("web/waits")
	s := e.waitState("web/waits", attention.AwaitingInput)

	done := make(chan error, 1)
	go func() {
		done <- e.call(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/waits", Stop: true}, nil)
	}()
	e.eventually(10*time.Second, "archive at its gate", func() bool {
		_, err := os.Stat(gate + ".reached")
		return err == nil
	})
	e.must(api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Workspace: "web/waits"}, Text: "PERMIT"}, nil)
	e.waitApproval("web/waits")
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("archive after an approval opened during its checks: %v", err)
	}
	var now store.Session
	e.must(api.MSessionGet, api.Target{Session: s.ID}, &now)
	if now.EndedAt != 0 || now.State != attention.NeedsApproval {
		t.Fatalf("the agent was stopped through its approval: %+v", now)
	}
	var list []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web", Archived: true}, &list)
	if len(list) != 0 {
		t.Fatalf("archived: %+v", list)
	}
}

// TestPruneOnlyShown: an apply bound to the refs of a report touches only
// those. A workspace that became prunable after the report was taken
// (here: started afterwards, its agent now waiting) is neither archived
// nor is its agent stopped, though stop is set and it would go now.
func TestPruneOnlyShown(t *testing.T) {
	e := newEnv(t)
	repo := filepath.Join(t.TempDir(), "web")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[notify]
macos = false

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

	refs := func(res api.WorkspacePruneResult) map[string]api.PruneItem {
		m := map[string]api.PruneItem{}
		for _, it := range res.Items {
			m[it.Workspace] = it
		}
		return m
	}
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "seen"}, nil)
	var report api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "web", Stop: true}, &report)
	var only []string
	for ref, it := range refs(report) {
		if it.Keep == "" {
			only = append(only, ref)
		}
	}
	if len(only) != 1 || only[0] != "web/seen" {
		t.Fatalf("report: %+v", report.Items)
	}

	// After the report: a new workspace whose agent only waits.
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "late", Prompt: "hello"}, nil)
	e.waitSession("web/late")
	e.waitState("web/late", attention.AwaitingInput)
	var now api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "web", Stop: true}, &now)
	if it, ok := refs(now)["web/late"]; !ok || it.Keep != "" || !it.Stops {
		t.Fatalf("web/late is not prunable now, the test proves nothing: %+v", now.Items)
	}

	var res api.WorkspacePruneResult
	e.must(api.MWorkspacePrune, api.WorkspacePruneParams{OlderThan: "0d", Project: "web", Stop: true, Apply: true, Only: only}, &res)
	got := refs(res)
	if it := got["web/seen"]; !it.Done || it.Error != "" {
		t.Fatalf("the shown workspace: %+v", res.Items)
	}
	if _, ok := got["web/late"]; ok || len(res.Items) != 1 {
		t.Fatalf("apply looked past the shown refs: %+v", res.Items)
	}
	if s := e.session("web/late"); s.EndedAt != 0 {
		t.Fatal("prune stopped the agent of a workspace the person did not see")
	}
	var wss []store.Workspace
	e.must(api.MWorkspaceList, api.WorkspaceListParams{Project: "web"}, &wss)
	names := map[string]bool{}
	for _, w := range wss {
		names[w.Name] = true
	}
	if !names["late"] || names["seen"] {
		t.Fatalf("workspaces after the apply: %v", names)
	}
}
