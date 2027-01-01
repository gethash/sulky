package daemon_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
)

// errCode is the JSON-RPC code of a call's error, 0 for none or one that
// did not come from the daemon.
func errCode(err error) int {
	var ae *api.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return 0
}

// TestErrorCodes: one code per kind of failure, whatever handler answers.
// Something named that does not exist is CodeNotFound, a wrong call is
// invalid params, and CodeConfirm only where confirm lifts the refusal.
func TestErrorCodes(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	gitRepo(t, filepath.Join(dir, "web"))
	gitRepo(t, filepath.Join(dir, "api"))
	e.writeConfig(fmt.Sprintf(`
[harness.fake]
command = [%q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "web"
path = %q
[[project.web.repo]]
name = "api"
path = %q
`, fakeBin, filepath.Join(dir, "web"), filepath.Join(dir, "api")))
	e.startDaemon()
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, nil)

	for _, c := range []struct {
		name   string
		method string
		params any
		want   int
	}{
		{"session.get of an unknown session", api.MSessionGet, api.Target{Session: "nope"}, api.CodeNotFound},
		{"session.stop of an unknown session", api.MSessionStop, api.Target{Session: "nope"}, api.CodeNotFound},
		{"session.transcript of an unknown session", api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: "nope"}}, api.CodeNotFound},
		{"session.prompt to an unknown session", api.MSessionPrompt, api.SessionPromptParams{Target: api.Target{Session: "nope"}, Text: "x"}, api.CodeNotFound},
		{"session.get naming nothing", api.MSessionGet, api.Target{}, api.CodeInvalidParams},
		{"approval.decide of an unknown approval", api.MApprovalDecide, api.ApprovalDecideParams{ID: "nope", Decision: "allow_once"}, api.CodeNotFound},
		{"approval.answer of an unknown approval", api.MApprovalAnswer, api.ApprovalAnswerParams{ID: "nope", Action: "accept"}, api.CodeNotFound},
		{"terminal.read of an unknown terminal", api.MTerminalRead, api.TerminalID{ID: "nope"}, api.CodeNotFound},
		{"terminal.kill of an unknown terminal", api.MTerminalKill, api.TerminalID{ID: "nope"}, api.CodeNotFound},
		{"terminal.open of a run that never ran", api.MTerminalOpen, api.TerminalOpenParams{Workspace: "web/feat", Name: "run"}, api.CodeNotFound},
		{"workspace.run stop with none running", api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/feat", Stop: true}, api.CodeInvalidParams},
		{"workspace.run without a run script", api.MWorkspaceRun, api.WorkspaceRunParams{Workspace: "web/feat"}, api.CodeInvalidParams},
		{"workspace.files of an unknown repo", api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat", Repo: "nope"}, api.CodeNotFound},
		{"workspace.files naming no repo of two", api.MWorkspaceFiles, api.WorkspaceFilesParams{Workspace: "web/feat"}, api.CodeInvalidParams},
		{"workspace.create in an unknown project", api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "nope", Name: "x"}, api.CodeNotFound},
		{"workspace.prune of an unknown project", api.MWorkspacePrune, api.WorkspacePruneParams{Project: "nope"}, api.CodeNotFound},
		{"workspace.purge without confirm", api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: "web/gone"}, api.CodeConfirm},
	} {
		t.Run(c.name, func(t *testing.T) {
			var res any
			err := e.call(c.method, c.params, &res)
			if got := errCode(err); got != c.want {
				t.Fatalf("code %d, want %d: %v", got, c.want, err)
			}
			if res != nil {
				t.Fatalf("nothing was done, yet a partial result came: %v", res)
			}
		})
	}

	// A scope the daemon does not know says so in an id, so a client
	// falls back on it without reading the words.
	err := e.call(api.MWorkspaceDiff, api.WorkspaceDiffParams{Workspace: "web/feat", Scope: "later"}, nil)
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Code != api.CodeInvalidParams || ae.Msg == nil || ae.Msg.ID != msg.UnknownScope || ae.Msg.Args["scope"] != "later" {
		t.Fatalf("unknown scope: %v (%+v)", err, ae)
	}

	// system.check says it looked at the credentials it was asked for.
	var sc api.SystemCheckResult
	e.must(api.MSystemCheck, api.SystemCheckParams{Credentials: true}, &sc)
	if !sc.CredentialsChecked {
		t.Fatalf("credentials asked for, not marked checked: %+v", sc)
	}
	var plain api.SystemCheckResult
	e.must(api.MSystemCheck, api.SystemCheckParams{}, &plain)
	if plain.CredentialsChecked {
		t.Fatal("credentials marked checked without being asked for")
	}
}
