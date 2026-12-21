package supervisor

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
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
