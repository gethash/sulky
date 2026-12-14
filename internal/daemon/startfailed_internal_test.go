package daemon

import (
	"errors"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// A held start refused while a setup rerun runs or has failed keeps the
// setup's state: the start stays held for the rerun, and only a ready
// workspace (or one whose start failed before) reads start_failed.
func TestStartFailedKeepsTheSetupState(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "sulky.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(store.Project{ID: "p", Name: "p", Harness: "fake"}, nil); err != nil {
		t.Fatal(err)
	}
	d := &Daemon{store: st, log: slog.New(slog.DiscardHandler)}
	refused := errors.New(`unknown harness "later"`)
	for _, c := range []struct {
		name, state string
		message     *msg.Message
		want        string // the message id afterwards
	}{
		{"setting-up", store.WSSettingUp, nil, ""},
		{"setup-failed", store.WSError, msg.New(msg.SetupFailed, "command", "npm ci", "exit", "1"), msg.SetupFailed},
		{"ready", store.WSReady, nil, msg.StartFailed},
	} {
		w := store.Workspace{ID: "w-" + c.name, ProjectID: "p", Name: c.name, Kind: store.KindWorktree, Path: t.TempDir(), State: c.state}
		if err := st.CreateWorkspace(w); err != nil {
			t.Fatal(err)
		}
		if c.message != nil {
			if err := st.SetWorkspaceStateMessage(w.ID, c.state, "setup failed (exit 1)", c.message); err != nil {
				t.Fatal(err)
			}
		}
		d.startFailed(w, []byte(`{"prompt":"hello"}`), refused)
		got, err := st.Workspace(w.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantState := c.state
		if c.state == store.WSReady {
			wantState = store.WSError
		}
		id := ""
		if got.StateMessage != nil {
			id = got.StateMessage.ID
		}
		if got.State != wantState || id != c.want || !got.StartPending {
			t.Errorf("%s: state %q message %q pending %v, want %q %q true", c.name, got.State, id, got.StartPending, wantState, c.want)
		}
	}
}
