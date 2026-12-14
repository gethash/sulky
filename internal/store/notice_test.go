package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// sulky's messages to a session go out together: a notice held behind
// others is appended to the one held already, also past the person's
// prompts; one the person edited is theirs and takes no more.
func TestHoldNotice(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, q := range []string{
		`INSERT INTO project(id,name,harness,created_at) VALUES('p','P','claude',1)`,
		`INSERT INTO workspace(id,project_id,name,kind,path,created_at) VALUES('w','p','main','main','/a',1)`,
		`INSERT INTO session(id,workspace_id,harness,auth_mode,driver,state,state_since,created_at) VALUES('s1','w','claude','subscription','sulky','running',1,1)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	notice := func(id, text string, max int) (bool, error) {
		p, _ := json.Marshal(map[string]any{"text": text, "notice": true})
		return s.HoldNotice(HeldPrompt{ID: id, SessionID: "s1", Params: p, NotBefore: 1, AfterTurn: true}, text, max)
	}
	texts := func() []string {
		qs, err := s.SessionHeldPrompts("s1")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, q := range qs {
			var p struct{ Text string }
			_ = json.Unmarshal(q.Params, &p)
			out = append(out, q.ID+":"+p.Text)
		}
		return out
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("held %q, want %q", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("held %q, want %q", got, want)
			}
		}
	}

	if err := s.HoldPrompt(HeldPrompt{ID: "mine", SessionID: "s1", Params: []byte(`{"text":"mine"}`), NotBefore: 1, AfterTurn: true}, 0); err != nil {
		t.Fatal(err)
	}
	// The person's prompt takes no notice.
	if merged, err := notice("a", "started a", 0); err != nil || merged {
		t.Fatalf("first notice: %v %v", merged, err)
	}
	if err := s.HoldPrompt(HeldPrompt{ID: "later", SessionID: "s1", Params: []byte(`{"text":"later"}`), NotBefore: 1, AfterTurn: true}, 0); err != nil {
		t.Fatal(err)
	}
	// The second goes into the first, in its place.
	if merged, err := notice("b", "started b", 0); err != nil || !merged {
		t.Fatalf("second notice: %v %v", merged, err)
	}
	same(texts(), "mine:mine", "a:started a\n\nstarted b", "later:later")

	// Edited, the notice is the person's: the next one is held on its own,
	// and a full queue refuses it.
	edit := "my words"
	if err := s.EditHeldPrompt("s1", "a", &edit, false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := notice("c", "started c", 3); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("over the limit: %v", err)
	}
	if merged, err := notice("c", "started c", 0); err != nil || merged {
		t.Fatalf("after the edit: %v %v", merged, err)
	}
	same(texts(), "mine:mine", "a:my words", "later:later", "c:started c")
	// Appending needs no room.
	if merged, err := notice("d", "started d", 4); err != nil || !merged {
		t.Fatalf("appended at the limit: %v %v", merged, err)
	}
	same(texts(), "mine:mine", "a:my words", "later:later", "c:started c\n\nstarted d")
}
