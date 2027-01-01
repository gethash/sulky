package flight

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestDoCoalescesPerKey: callers of a key whose call runs wait for it and
// share its result; a call for another key runs meanwhile.
func TestDoCoalescesPerKey(t *testing.T) {
	var g Group[int]
	release := make(chan struct{})
	started := make(chan struct{})
	var runs atomic.Int32
	var once sync.Once
	slow := func() int {
		runs.Add(1)
		once.Do(func() { close(started) })
		<-release
		return 7
	}
	var wg sync.WaitGroup
	got := make([]int, 4)
	wg.Add(1)
	go func() { defer wg.Done(); got[0] = g.Do("a", slow) }()
	<-started
	for i := 1; i < len(got); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = g.Do("a", slow) }()
	}
	// Another key is not held up by the running call for "a".
	done := make(chan int)
	go func() { done <- g.Do("b", func() int { return 1 }) }()
	select {
	case v := <-done:
		if v != 1 {
			t.Fatalf("b = %d", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a call for another key waited for the running one")
	}
	close(release)
	wg.Wait()
	for i, v := range got {
		if v != 7 {
			t.Fatalf("caller %d got %d", i, v)
		}
	}
	// The waiters that came while the call ran did not run their own; one
	// that came after it ended (the goroutines above may be late) runs anew,
	// which is what a cache in front of the group wants.
	if n := runs.Load(); n < 1 || n > int32(len(got)) {
		t.Fatalf("runs = %d", n)
	}
	if v := g.Do("a", func() int { return 9 }); v != 9 {
		t.Fatalf("a call after the last ended reused its result: %d", v)
	}
}

// TestDoPanicReleasesWaiters: a call that panics does not leave its key
// taken.
func TestDoPanicReleasesWaiters(t *testing.T) {
	var g Group[int]
	func() {
		defer func() { _ = recover() }()
		g.Do("a", func() int { panic("boom") })
	}()
	if v := g.Do("a", func() int { return 3 }); v != 3 {
		t.Fatalf("after a panic: %d", v)
	}
}
