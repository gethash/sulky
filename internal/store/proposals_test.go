package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/msg"
)

// TestSpawnedWorkspaces returns only the active workspaces the agents of
// the planner workspace's sessions started, oldest first: workspaces a
// person started, ones a session of another workspace started and
// archived ones stay out.
func TestSpawnedWorkspaces(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertProject(Project{ID: "p", Name: "P", Harness: "claude"}, nil); err != nil {
		t.Fatal(err)
	}
	mk := func(id, name, spawnedBy string, at int64) {
		t.Helper()
		if err := s.CreateWorkspace(Workspace{ID: id, ProjectID: "p", Name: name, Kind: KindWorktree, Path: "/w/" + id, SpawnedBy: spawnedBy, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	mk("planner", "planner", "", 10)
	mk("other", "other", "", 20)
	mkSession := func(id, wsID string) {
		t.Helper()
		if err := s.CreateSession(Session{ID: id, WorkspaceID: wsID, Harness: "claude", AuthMode: "subscription", Driver: "sulky", State: "stopped"}); err != nil {
			t.Fatal(err)
		}
	}
	mkSession("s-planner", "planner")
	mkSession("s-other", "other")
	mk("kid-late", "kid-late", "s-planner", 300)
	mk("kid-early", "kid-early", "s-planner", 100)
	mk("kid-other-session", "kid-other-session", "s-other", 200) // a session of another workspace
	mk("kid-person", "kid-person", "", 50)                       // a person started it
	mk("kid-archived", "kid-archived", "s-planner", 400)
	if err := s.ArchiveWorkspace("kid-archived", ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.SpawnedWorkspaces("planner")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, w := range got {
		names = append(names, w.Name)
	}
	if want := "kid-early,kid-late"; strings.Join(names, ",") != want {
		t.Fatalf("spawned %s, want %s", strings.Join(names, ","), want)
	}
	// A workspace without sessions starts nothing.
	if got, err := s.SpawnedWorkspaces("nobody"); err != nil || len(got) != 0 {
		t.Fatalf("planner without sessions: %v %v", got, err)
	}
}

// A proposal keeps why opening it failed and when the person sent that back
// to the agent, in the one-proposal read and in the board's read alike; a
// new proposal clears both.
func TestPRProposalFailure(t *testing.T) {
	t.Parallel()
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.UpsertProject(Project{ID: "p", Name: "P", Harness: "claude"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateWorkspace(Workspace{ID: "w", ProjectID: "p", Name: "w", Kind: KindWorktree, Path: "/w/w", CreatedAt: 10}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SetPRProposalFailure("w", "x", nil); err != nil || ok {
		t.Fatalf("failure without a proposal: %v %v", ok, err)
	}
	if err := s.SetPRProposal(PRProposal{WorkspaceID: "w", Title: "t"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PRProposal("w"); p.FailureText != "" || p.Failure != nil || p.FailedAt != 0 || p.SentBackAt != 0 {
		t.Fatalf("a fresh proposal has no failure: %+v", p)
	}
	m := msg.New(msg.PushRejected, "repo", "p/a", "branch", "b", "commits", "2", "cause", "moved")
	if ok, err := s.SetPRProposalFailure("w", "push rejected", m); err != nil || !ok {
		t.Fatalf("set failure: %v %v", ok, err)
	}
	if err := s.MarkPRProposalSentBack("w", 1234); err != nil {
		t.Fatal(err)
	}
	check := func(p PRProposal, sentBack int64) {
		t.Helper()
		if p.FailureText != "push rejected" || p.Failure == nil || p.Failure.ID != msg.PushRejected || p.Failure.Args["cause"] != "moved" || p.FailedAt == 0 || p.SentBackAt != sentBack {
			t.Fatalf("proposal: %+v", p)
		}
	}
	one, _ := s.PRProposal("w")
	check(one, 1234)
	all, err := s.PRProposals()
	if err != nil {
		t.Fatal(err)
	}
	check(all["w"], 1234)
	rows, err := s.Board()
	if err != nil {
		t.Fatal(err)
	}
	var onBoard bool
	for _, r := range rows {
		if r.Workspace.ID == "w" && r.Proposal != nil {
			check(*r.Proposal, 1234)
			onBoard = true
		}
	}
	if !onBoard {
		t.Fatal("the proposal is not on the board")
	}

	// A second failure ends the send-back; a new proposal ends the failure.
	s.SetPRProposalFailure("w", "other", nil)
	if p, _ := s.PRProposal("w"); p.FailureText != "other" || p.Failure != nil || p.SentBackAt != 0 {
		t.Fatalf("a new failure: %+v", p)
	}
	if err := s.SetPRProposal(PRProposal{WorkspaceID: "w", Title: "again"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PRProposal("w"); p.Title != "again" || p.FailureText != "" || p.Failure != nil || p.FailedAt != 0 || p.SentBackAt != 0 {
		t.Fatalf("a new proposal keeps the failure: %+v", p)
	}
}
