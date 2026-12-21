package store

import (
	"fmt"
	"path/filepath"
	"testing"
)

// BenchmarkApplyEvents: what one event's index row and the session's
// progress cost in the store, written one event per transaction (a live
// session before its writes were batched) or 500 at once (a replay, and a
// live stream now). Reported per event.
func BenchmarkApplyEvents(b *testing.B) {
	for _, batch := range []int{1, 500} {
		b.Run(fmt.Sprintf("batch=%d", batch), func(b *testing.B) {
			s, err := Open(filepath.Join(b.TempDir(), "s.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			if err := s.UpsertProject(Project{ID: "p", Name: "p", Harness: "fake"}, nil); err != nil {
				b.Fatal(err)
			}
			if err := s.CreateWorkspace(Workspace{ID: "w", ProjectID: "p", Name: "main", Kind: "main", Path: b.TempDir()}); err != nil {
				b.Fatal(err)
			}
			if err := s.CreateSession(Session{ID: "s", WorkspaceID: "w", Harness: "fake", Driver: "sulky", State: "running"}); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			a := Apply{SessionID: "s"}
			for seq := int64(1); seq <= int64(b.N); seq++ {
				a.Events = append(a.Events, Event{SessionID: "s", Seq: seq, TS: seq, Direction: "in", Method: "agent_message_chunk", Kind: "message",
					Summary: fmt.Sprintf("chunk %d of a streamed answer", seq)})
				if len(a.Events) < batch && seq < int64(b.N) {
					continue
				}
				a.Progress = &SessionProgress{State: "running", StateSince: 1, LastEventSeq: seq, LastSummary: "chunk", TurnStartedAt: 1}
				if err := s.Apply(a); err != nil {
					b.Fatal(err)
				}
				a.Events = a.Events[:0]
			}
		})
	}
}
