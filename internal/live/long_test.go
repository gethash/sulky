//go:build live

package live

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

// needLong skips a test that waits many minutes unless LIVE_LONG is set
// (`make live-long`): they cost wall time, not tokens, so a plain
// `make live` stays short.
func needLong(t *testing.T) {
	t.Helper()
	if os.Getenv("LIVE_LONG") == "" {
		t.Skip("waits many minutes: LIVE_LONG=1 (make live-long) runs it")
	}
}

// fakeHarnessConfig adds the fake agent as harness "fake": a planner's
// child that runs HANG, which keeps the planner's wait waiting for the
// whole of its timeout without a second real agent.
func fakeHarnessConfig() string {
	return fmt.Sprintf("\n[harness.fake]\ncommand = [%q]\nauth = \"provider\"\n", bins.Fake)
}

// longWaitConfig is the project and daemon configuration of a long wait:
// the planner's children start at once, the harness's wait cap is
// waitMax seconds (0: its own) and stalled_after is stalled ("": the
// default 10 min). config.Config.WaitMax keeps the cap WaitMargin below
// stalled_after, so a long wait needs both.
func longWaitConfig(harness string, waitMax int, stalled string) opts {
	more := fakeHarnessConfig()
	if waitMax > 0 {
		more += fmt.Sprintf("\n[harness.%s]\nwait_max = %d\n", harness, waitMax)
	}
	if stalled != "" {
		more += fmt.Sprintf("\n[daemon]\nstalled_after = %q\n", stalled)
	}
	return opts{project: `agent_workspaces = "start"`, more: more}
}

// holdWait follows a planner session through one call of sulky's wait
// (every approval is allowed, but the turn's end is not waited for here)
// and returns the call as the transcript shows it once it ended, and how
// long it held. held starts when the child workspace's agent exists (or
// the call is first seen), which is before the wait begins: held at least
// timeoutS therefore proves the harness kept the call open that long. The
// session turning stalled or failing meanwhile fails the test; the agent
// not calling wait skips it.
func (e *liveEnv) holdWait(id string, timeoutS int) (attention.SulkyCall, string, time.Duration) {
	e.t.Helper()
	var t0 time.Time
	deadline := time.Now().Add(time.Duration(timeoutS)*time.Second + turnTimeout)
	for {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) == nil {
			for _, a := range aps {
				e.t.Logf("%s allowed: %s %s", time.Now().Format("15:04:05"), a.Title, a.Detail)
				e.decide(a, "allow_once")
			}
		}
		s := e.session(id)
		switch s.State {
		case attention.Error, attention.Stopped:
			e.t.Fatalf("%s: %s (%s)", id, s.State, s.LastError)
		case attention.Stalled:
			e.t.Fatalf("%s turned stalled while its wait ran (held %s of %ds): stalled_after is shorter than the call", id, time.Since(t0).Round(time.Second), timeoutS)
		}
		if t0.IsZero() {
			var kids api.WorkspaceChildrenResult
			if e.call(api.MWorkspaceChildren, api.WorkspaceChildrenParams{Session: id}, &kids) == nil && len(kids.Children) > 0 && kids.Children[0].SessionID != "" {
				t0 = time.Now()
			}
		}
		var seen *attention.Entry
		for _, en := range e.transcript(id, "").Entries {
			if en.Kind == attention.KindToolCall && en.Sulky != nil && en.Sulky.Tool == attention.ToolWait {
				en := en
				seen = &en
				break
			}
		}
		if seen != nil {
			if t0.IsZero() {
				t0 = time.Now()
			}
			if seen.ToolStatus == "completed" || seen.ToolStatus == "failed" {
				return *seen.Sulky, seen.ToolStatus, time.Since(t0)
			}
		}
		if s.State == attention.AwaitingInput {
			if seen == nil {
				e.t.Skipf("the agent ended its turn without calling wait: %q", s.LastSummary)
			}
			e.t.Fatalf("the turn ended with the wait call still %q after %s", seen.ToolStatus, time.Since(t0).Round(time.Second))
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("the wait did not end within %ds + %s (state %s)", timeoutS, turnTimeout, s.State)
		}
		time.Sleep(2 * time.Second)
	}
}

// checkHeld is the common verdict of the long-wait tests: the call
// completed (not failed with the harness's own timeout) after at least
// timeoutS seconds, and the turn goes on to its end without a second wait.
func (e *liveEnv) checkHeld(id string, call attention.SulkyCall, status string, held time.Duration, timeoutS int) {
	e.t.Helper()
	e.t.Logf("%s %s: the wait ended %s after %s of a %ds timeout: %q", e.harness, e.session(id).HarnessVersion, status, held.Round(time.Second), timeoutS, call.Result)
	if status != "completed" {
		e.t.Fatalf("the wait %s after %s, short of its %ds: %q", status, held.Round(time.Second), timeoutS, call.Result)
	}
	// held is measured from the child's start, so it can only be longer
	// than the call; a few seconds of slack cover the poll.
	if held < time.Duration(timeoutS)*time.Second-5*time.Second {
		e.t.Fatalf("the wait returned after %s, before its %ds timeout: %q", held.Round(time.Second), timeoutS, call.Result)
	}
	if low := strings.ToLower(call.Result); strings.Contains(low, "timed out") || strings.Contains(low, "timeout") {
		e.t.Fatalf("the wait's result names a timeout: %q", call.Result)
	}
	e.denyAll(id) // no second wait: the turn ends with the agent's word
}

// buildMCPEcho builds the repo's mcpecho test server (tools whoami and ask,
// logging its calls to $MCP_LOG) and returns its path.
func buildMCPEcho(t *testing.T) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "mcpecho")
	if b, err := exec.Command("go", "build", "-o", out, "github.com/gethash/sulky/internal/acp/acptest/mcpecho").CombinedOutput(); err != nil {
		t.Fatalf("build mcpecho: %v\n%s", err, b)
	}
	return out
}

// versionBefore reports whether the dotted version v (a leading "v" and
// anything after the third number are ignored) is older than w, and
// whether both could be read.
func versionBefore(v, w string) (before, ok bool) {
	num := func(s string) ([3]int, bool) {
		var n [3]int
		parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".", 3)
		if len(parts) < 2 {
			return n, false
		}
		for i, p := range parts {
			end := 0
			for end < len(p) && p[end] >= '0' && p[end] <= '9' {
				end++
			}
			x, err := strconv.Atoi(p[:end])
			if err != nil {
				return n, false
			}
			n[i] = x
		}
		return n, true
	}
	a, ok1 := num(v)
	b, ok2 := num(w)
	if !ok1 || !ok2 {
		return false, false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i], true
		}
	}
	return false, true
}

// harnessVersion describes the versions harness.list reports for the
// harness: its own (the adapter's, for an ACP adapter) and the agent an
// adapter bundles, for the log of a run that is to be compared with the
// spike notes.
func (e *liveEnv) harnessVersion(name string) string {
	e.t.Helper()
	h := e.harnessInfo(name)
	out := "version " + h.Version
	if h.CLIVersion != "" {
		out += ", bundled agent " + h.CLIVersion
	}
	return out + " (" + h.Path + ")"
}

// harnessInfo is harness.list's entry for the harness.
func (e *liveEnv) harnessInfo(name string) api.HarnessInfo {
	e.t.Helper()
	var hs []api.HarnessInfo
	e.must(api.MHarnessList, nil, &hs)
	for _, h := range hs {
		if h.Name == name {
			return h
		}
	}
	return api.HarnessInfo{}
}

// waitApprovalOrEnd is waitApproval for a test that records whether the
// harness asks: false when the turn ended (or failed) without a matching
// approval.
func (e *liveEnv) waitApprovalOrEnd(id string, match func(store.Approval) bool) (store.Approval, bool) {
	e.t.Helper()
	var out store.Approval
	asked := false
	e.eventually(turnTimeout, id+": neither an approval nor the end of the turn", func() bool {
		var aps []store.Approval
		if e.call(api.MApprovalList, api.ApprovalListParams{Session: id}, &aps) == nil {
			for _, a := range aps {
				if match == nil || match(a) {
					out, asked = a, true
					return true
				}
			}
		}
		s := e.session(id)
		return s.State == attention.AwaitingInput || s.State == attention.Error
	})
	return out, asked
}
