package bus

import (
	"encoding/json"
	"sync"
	"testing"
)

func TestTopics(t *testing.T) {
	b := New()
	all := b.Subscribe("all")
	proj := b.Subscribe("project:p")
	sess := b.Subscribe("session:s1")
	b.Publish(Event{Type: SessionStateChanged, ProjectID: "p", SessionID: "s1"})
	b.Publish(Event{Type: SessionEvent, ProjectID: "p", SessionID: "s1"})
	b.Publish(Event{Type: ProjectChanged, ProjectID: "q"})
	if n := len(all.C); n != 2 {
		t.Errorf("all: %d events, want 2 (no transcript chunks)", n)
	}
	if n := len(proj.C); n != 1 {
		t.Errorf("project:p: %d events, want 1", n)
	}
	if n := len(sess.C); n != 2 {
		t.Errorf("session:s1: %d events, want 2", n)
	}
	notify := b.Subscribe("notify")
	b.Publish(Event{Type: Notification, ProjectID: "p", SessionID: "s1"})
	b.Publish(Event{Type: SessionStateChanged, ProjectID: "p", SessionID: "s1"})
	if len(all.C) != 3 || len(proj.C) != 2 || len(sess.C) != 3 || len(notify.C) != 1 {
		t.Errorf("notifications go to \"notify\" only: all %d, project %d, session %d, notify %d", len(all.C), len(proj.C), len(sess.C), len(notify.C))
	}
	for len(all.C) > 2 {
		<-all.C
	}
	b.Unsubscribe(all)
	b.Publish(Event{Type: ProjectChanged})
	if n := len(all.C); n != 2 {
		t.Errorf("unsubscribed sub still receives: %d", n)
	}
}

// Every subscriber sees revisions in increasing order, also with
// concurrent publishers.
func TestRevisionOrder(t *testing.T) {
	b := New()
	s := b.Subscribe("all")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				b.Publish(Event{Type: ProjectChanged})
			}
		}()
	}
	wg.Wait()
	close(s.C)
	var last int64
	for e := range s.C {
		if e.Rev <= last {
			t.Fatalf("revision %d after %d", e.Rev, last)
		}
		last = e.Rev
	}
	if b.Rev() != 800 {
		t.Fatalf("rev %d", b.Rev())
	}
}

// A subscriber that fell behind loses events, and is told so with a
// resync event even if the publisher has gone idle.
func TestResyncAfterDrop(t *testing.T) {
	b := New()
	s := b.Subscribe("all")
	ordinary := cap(s.C) - 1
	for range cap(s.C) + 10 {
		b.Publish(Event{Type: ProjectChanged})
	}
	if got := len(s.C); got != ordinary+1 {
		t.Fatalf("%d events queued, want %d followed by a resync", got, ordinary)
	}
	for range ordinary {
		if e := <-s.C; e.Type != ProjectChanged {
			t.Fatalf("queued event: %s, want %s", e.Type, ProjectChanged)
		}
	}
	first := <-s.C
	if first.Type != Resync || first.Rev != int64(ordinary+1) {
		t.Fatalf("event after drops: %+v, want resync at the first missing revision", first)
	}
	b.Publish(Event{Type: ProjectChanged})
	if next := <-s.C; next.Type != ProjectChanged || next.Rev <= first.Rev {
		t.Fatalf("event after resync: %+v", next)
	}
}

// Subscribers of one published event share one encoding, which is what
// json.Marshal writes for the event; publishing a delivered event again
// encodes it anew, with its new revision.
func TestJSONSharedPerPublish(t *testing.T) {
	b := New()
	s1, s2 := b.Subscribe("all"), b.Subscribe("all")
	b.Publish(Event{Type: ProjectChanged, ProjectID: "p", Data: map[string]any{"html": "<&>"}})
	e1, e2 := <-s1.C, <-s2.C
	var wg sync.WaitGroup
	got := make([][]byte, 2)
	for i, e := range []*Event{&e1, &e2} {
		wg.Go(func() {
			j, err := e.JSON()
			if err != nil {
				t.Error(err)
			}
			got[i] = j
		})
	}
	wg.Wait()
	want, _ := json.Marshal(&e1)
	if string(got[0]) != string(want) || string(got[1]) != string(want) {
		t.Fatalf("JSON: %s and %s, want %s", got[0], got[1], want)
	}
	if &got[0][0] != &got[1][0] {
		t.Error("subscribers encoded the event each on their own")
	}
	b.Publish(e1)
	again := <-s1.C
	<-s2.C
	j, _ := again.JSON()
	if want, _ := json.Marshal(&again); again.Rev != 2 || string(j) != string(want) {
		t.Errorf("published again: rev %d, %s, want %s", again.Rev, j, want)
	}
	// An event made outside Publish, such as a resync, encodes on its own.
	r := Event{Rev: 7, Type: Resync}
	if j, _ := r.JSON(); string(j) != `{"rev":7,"type":"resync"}` {
		t.Errorf("unpublished event: %s", j)
	}
}
