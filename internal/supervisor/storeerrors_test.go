package supervisor

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/store"
)

// newTestStore opens a store in a temp dir with one project, one workspace
// and one session (s1) of it, as the lifecycle tests need. It returns the
// store and the database's path, for a second connection that steers what
// the store's own calls meet.
func newTestStore(t testing.TB) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sulky.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.UpsertProject(store.Project{ID: "p1", Name: "p1", Harness: "fake"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkspace(store.Workspace{ID: "w1", ProjectID: "p1", Name: "main", Kind: "main", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(store.Session{ID: "s1", WorkspaceID: "w1", Harness: "fake", Driver: "sulky", State: attention.Starting}); err != nil {
		t.Fatal(err)
	}
	return st, path
}

// A store that cannot take the failure must not swallow it: failSession
// says so in the log.
func TestFailSessionLogsStoreError(t *testing.T) {
	st, _ := newTestStore(t)
	var buf bytes.Buffer
	s := &Supervisor{Store: st, Log: slog.New(slog.NewTextHandler(&buf, nil))}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	s.failSession("s1", "boom")
	out := buf.String()
	if !strings.Contains(out, "fail session") || !strings.Contains(out, "session=s1") || !strings.Contains(out, "database is closed") {
		t.Fatalf("log %q", out)
	}
}

// failSession ends the session in error with the reason.
func TestFailSessionEndsSession(t *testing.T) {
	st, _ := newTestStore(t)
	var buf bytes.Buffer
	s := &Supervisor{Store: st, Log: slog.New(slog.NewTextHandler(&buf, nil))}
	s.failSession("s1", "boom")
	sess, err := st.Session("s1")
	if err != nil {
		t.Fatal(err)
	}
	if sess.State != attention.Error || sess.EndedAt == 0 || sess.LastError != "boom" {
		t.Fatalf("session %+v", sess)
	}
	if buf.Len() != 0 {
		t.Fatalf("logged: %s", buf.String())
	}
}

// Handoff's revert gives the session back to sulky; when the store refuses
// the switch, the error is logged and joined to the one Handoff fails with,
// and the session stays external.
func TestHandoffRevertJoinsStoreError(t *testing.T) {
	st, path := newTestStore(t)
	if err := st.SetSessionInfo("s1", store.SessionInfo{ACPSessionID: "agent-1"}); err != nil {
		t.Fatal(err)
	}
	// A trigger that refuses the driver going back to "sulky": the
	// handoff's own switch to "external" goes through, the revert does not.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER no_sulky BEFORE UPDATE OF driver ON session WHEN NEW.driver='sulky' BEGIN SELECT RAISE(ABORT, 'driver sulky refused'); END`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// A live session whose shim connection is closed: the terminate never
	// reaches a harness, so Handoff reverts.
	l := &liveSession{
		id:    "s1",
		state: attention.New("s1", time.Now().UnixMilli()),
		done:  make(chan struct{}),
	}
	l.state.Ended = true
	close(l.done)
	var buf bytes.Buffer
	s := &Supervisor{
		Layout: paths.Layout{Home: t.TempDir()},
		Store:  st,
		Log:    slog.New(slog.NewTextHandler(&buf, nil)),
	}
	s.mu.Lock()
	s.live = map[string]*liveSession{"s1": l}
	s.mu.Unlock()

	_, err = s.Handoff(context.Background(), "s1")
	if err == nil {
		t.Fatal("handoff succeeded")
	}
	if msg := err.Error(); !strings.Contains(msg, "connection to the shim is closed") || !strings.Contains(msg, "driver sulky refused") {
		t.Fatalf("error %q", msg)
	}
	if !strings.Contains(buf.String(), "handoff: revert driver") {
		t.Fatalf("log %q", buf.String())
	}
	sess, err := st.Session("s1")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Driver != "external" {
		t.Fatalf("driver %q, want external", sess.Driver)
	}
}

// idleLive is s1 live and idle in a supervisor over st, with an agent
// session and an open shim connection whose queue the test reads.
func idleLive(t *testing.T, st *store.Store) (*Supervisor, *liveSession) {
	t.Helper()
	if err := st.SetSessionInfo("s1", store.SessionInfo{ACPSessionID: "agent-1"}); err != nil {
		t.Fatal(err)
	}
	l := &liveSession{
		id: "s1", wsID: "w1", projectID: "p1", live: true,
		state: attention.New("s1", time.Now().UnixMilli()),
		done:  make(chan struct{}),
	}
	l.state.Status, l.state.ACPSessionID = attention.AwaitingInput, "agent-1"
	s := &Supervisor{
		Layout: paths.Layout{Home: t.TempDir()},
		Store:  st,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	l.sup = s
	s.mu.Lock()
	s.live = map[string]*liveSession{"s1": l}
	s.mu.Unlock()
	return s, l
}

// A prompt on its way when the handoff switches the driver (it passed
// checkDriver before) is waited for like a running turn: the handoff does
// not terminate the harness it is being sent to.
func TestHandoffWaitsForPromptOnItsWay(t *testing.T) {
	st, _ := newTestStore(t)
	s, l := idleLive(t, st)
	l.mu.Lock()
	l.prompting = true
	l.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err := s.Handoff(ctx, "s1")
	if err == nil || !strings.Contains(err.Error(), "waiting for turn end") {
		t.Fatalf("handoff: %v", err)
	}
	l.outMu.Lock()
	sent := len(l.out)
	l.outMu.Unlock()
	if sent != 0 {
		t.Fatalf("%d messages to the shim, want none (no terminate)", sent)
	}
	if sess, _ := st.Session("s1"); sess.Driver != "sulky" {
		t.Fatalf("driver %q after the handoff gave up", sess.Driver)
	}
}

// Once the handoff found the session idle, a prompt that passed
// checkDriver before the switch is refused, not sent to the harness the
// terminate ends.
func TestPromptRefusedDuringHandoff(t *testing.T) {
	st, _ := newTestStore(t)
	s, l := idleLive(t, st)
	l.mu.Lock()
	l.handoff = true
	l.mu.Unlock()
	if err := s.promptPrepared(l, "hello", nil, nil, false); err == nil || !strings.Contains(err.Error(), "handed off") {
		t.Fatalf("prompt: %v", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.prompting {
		t.Fatal("prompt marked on its way")
	}
}

// unreadableLatest ends s1 and adds a later session s2 to w1 whose row the
// store cannot read: LatestSession("w1") fails with an error other than
// not-found.
func unreadableLatest(t *testing.T, st *store.Store, path string) {
	t.Helper()
	if err := st.Apply(store.Apply{SessionID: "s1", Progress: &store.SessionProgress{State: attention.Stopped, Ended: true, StateSince: time.Now().UnixMilli()}}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(store.Session{ID: "s2", WorkspaceID: "w1", Harness: "fake", Driver: "sulky", State: attention.Running}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE session SET created_at='unreadable' WHERE id='s2'`); err != nil { // text sorts after every number
		t.Fatal(err)
	}
	if _, err := st.LatestSession("w1"); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("latest session: %v", err)
	}
}

// When the store cannot say which session of the workspace is the latest,
// one may run: Start, Reclaim and Fork refuse instead of starting a
// second harness or an earlier run.
func TestStartsRefuseWhenLatestSessionUnreadable(t *testing.T) {
	st, path := newTestStore(t)
	unreadableLatest(t, st, path)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions", "s1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "s1", "events.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "fakeharness")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(fmt.Sprintf("[harness.fake]\ncommand = [%q]\n\n[project.p1]\nharness = \"fake\"\n\n[[project.p1.repo]]\nname = \"r\"\npath = \"/r\"\n", bin)))
	if err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{
		Layout: paths.Layout{Home: home},
		Store:  st,
		Config: func() *config.Config { return cfg },
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ws, err := st.Workspace("w1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(context.Background(), StartRequest{Workspace: ws}); err == nil || !strings.Contains(err.Error(), "latest session") {
		t.Fatalf("start: %v", err)
	}
	if _, err := s.Reclaim(context.Background(), "s1"); err == nil || !strings.Contains(err.Error(), "latest session") {
		t.Fatalf("reclaim: %v", err)
	}
	if _, err := s.Fork(context.Background(), ForkRequest{Source: "s1"}); err == nil || !strings.Contains(err.Error(), "latest session") {
		t.Fatalf("fork: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM session WHERE workspace_id='w1'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("%d sessions, want s1 and s2 alone", n)
	}
	if sess, _ := st.Session("s1"); sess.EndedAt == 0 {
		t.Fatal("s1 reopened")
	}
}

// A fork whose SetForkedFrom fails must not leave the new session
// "starting": it is failed like any other fork error.
func TestForkFailsSessionWhenSetForkedFromFails(t *testing.T) {
	st, path := newTestStore(t)
	// The source has ended, so the fork stops nothing.
	if err := st.Apply(store.Apply{SessionID: "s1", Progress: &store.SessionProgress{State: attention.Stopped, Ended: true, StateSince: time.Now().UnixMilli()}}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions", "s1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "s1", "events.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A harness whose command resolves, so the plan succeeds.
	bin := filepath.Join(t.TempDir(), "fakeharness")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(fmt.Sprintf("[harness.fake]\ncommand = [%q]\n\n[project.p1]\nharness = \"fake\"\n\n[[project.p1.repo]]\nname = \"r\"\npath = \"/r\"\n", bin)))
	if err != nil {
		t.Fatal(err)
	}
	// A trigger that refuses the new session's forked_from write.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER no_forked BEFORE UPDATE OF forked_from ON session BEGIN SELECT RAISE(ABORT, 'forked_from refused'); END`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	var buf bytes.Buffer
	s := &Supervisor{
		Layout: paths.Layout{Home: home},
		Store:  st,
		Config: func() *config.Config { return cfg },
		Log:    slog.New(slog.NewTextHandler(&buf, nil)),
	}
	res, err := s.Fork(context.Background(), ForkRequest{Source: "s1"})
	if err == nil || !strings.Contains(err.Error(), "forked_from refused") {
		t.Fatalf("fork: %v", err)
	}
	if res.Method != ForkTranscript {
		t.Fatalf("method %q", res.Method)
	}
	latest, err := st.LatestSession("w1")
	if err != nil {
		t.Fatal(err)
	}
	if latest.ID == "s1" {
		t.Fatal("no new session was created")
	}
	if latest.State != attention.Error || latest.EndedAt == 0 || !strings.HasPrefix(latest.LastError, "fork: ") {
		t.Fatalf("session %+v", latest)
	}
}
