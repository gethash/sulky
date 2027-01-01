package daemon

import (
	"context"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
	"github.com/gethash/sulky/internal/testhook"
)

// Codex names its plan windows only to its own app-server, not over ACP
// (docs/spikes/codex.md, "Plan limits via the app-server"), Antigravity
// only to `agy usage --json` (docs/spikes/antigravity.md): the daemon asks
// them, for every harness with limits_args or limits_command, on demand.
// Each question starts a short process (1–2 s) and asks the account
// service once; no model, no tokens.
const (
	// limitsInterval: how often a harness with an open session is asked.
	limitsInterval = 5 * time.Minute
	// limitsSpacing: the least time between two questions to a harness;
	// turns that end together ask once, after the last of them.
	limitsSpacing = 20 * time.Second
	// limitsStale: account.usage asks again for windows older than this
	// (the app greys a report after ten minutes).
	limitsStale = 10 * time.Minute
)

// limiter keeps when each harness was last asked; scheduling only, the
// windows themselves are in the store.
type limiter struct {
	interval, spacing time.Duration
	mu                sync.Mutex
	asked             map[string]time.Time // when the last question started
	pending           map[string]bool      // a question is scheduled or running
	failed            map[string]string    // the error last logged, to log it once
}

// newLimiter: tests ask every SULKY_TEST_LIMITS_INTERVAL, and as often
// after a turn.
func newLimiter() *limiter {
	l := &limiter{interval: limitsInterval, spacing: limitsSpacing,
		asked: map[string]time.Time{}, pending: map[string]bool{}, failed: map[string]string{}}
	if v := testhook.Duration("SULKY_TEST_LIMITS_INTERVAL"); v > 0 {
		l.interval, l.spacing = v, min(v, limitsSpacing)
	}
	return l
}

// limitsLoop asks after every turn of such a harness, every limitsInterval
// while one of its sessions is open, and once at the start for those
// (sessions that outlived the daemon).
func (d *Daemon) limitsLoop(ctx context.Context) {
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	tick := time.NewTimer(0)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-sub.C:
			if snap, ok := ev.Data.(supervisor.StateSnapshot); ok && ev.Type == bus.SessionStateChanged && turnEnded[snap.State] {
				if s, err := d.store.Session(ev.SessionID); err == nil {
					d.askLimits(s.Harness, 0)
				}
			}
		case <-tick.C:
			if open, err := d.store.OpenSessions(); err == nil {
				seen := map[string]bool{}
				for _, s := range open {
					if !seen[s.Harness] {
						seen[s.Harness] = true
						d.askLimits(s.Harness, 0)
					}
				}
			}
			tick.Reset(d.limits.interval)
		}
	}
}

// staleLimits asks every harness with limits that sulky has run
// whose last question is older than limitsStale (account.usage: a client
// looks, the answer follows as an account.usage event).
func (d *Daemon) staleLimits() {
	for name, h := range d.config().Harness {
		if !h.HasLimits() {
			continue
		}
		if _, err := d.store.LatestSessionOfHarness(name); err == nil {
			d.askLimits(name, limitsStale)
		}
	}
}

// askLimits schedules a question to the harness, at the earliest
// l.spacing after the last one; olderThan > 0 asks only when the last
// question is older. Only a subscription with limits is asked.
func (d *Daemon) askLimits(name string, olderThan time.Duration) {
	h, ok := d.config().Harness[name]
	if !ok || !h.HasLimits() || h.Auth != "subscription" {
		return
	}
	l := d.limits
	l.mu.Lock()
	defer l.mu.Unlock()
	last := l.asked[name]
	if l.pending[name] || (olderThan > 0 && time.Since(last) < olderThan) {
		return
	}
	l.pending[name] = true
	time.AfterFunc(max(time.Until(last.Add(l.spacing)), 0), func() { d.readLimits(name) })
}

// readLimits asks the harness and stores what it says. A failure keeps
// the windows from before and is logged once until it changes.
func (d *Daemon) readLimits(name string) {
	l := d.limits
	l.mu.Lock()
	l.asked[name] = time.Now()
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.pending[name] = false
		l.mu.Unlock()
	}()
	h, ok := d.config().Harness[name]
	if !ok || !h.HasLimits() || h.Auth != "subscription" || d.ctx.Err() != nil {
		return
	}
	read := harness.ReadCodexLimits
	if len(h.LimitsArgs) == 0 {
		read = harness.ReadUsageLimits
	}
	ls, err := read(d.ctx, h, d.sup.Environ(), d.opts.Layout.RunDir())
	l.mu.Lock()
	logged := l.failed[name]
	if err != nil {
		l.failed[name] = err.Error()
	} else {
		delete(l.failed, name)
	}
	l.mu.Unlock()
	if err != nil {
		if d.ctx.Err() == nil && err.Error() != logged {
			d.log.Warn("plan windows", "harness", name, "err", err)
		}
		return
	}
	if logged != "" {
		d.log.Info("plan windows answered again", "harness", name)
	}
	ts := time.Now().UnixMilli()
	ws := make([]store.PlanWindow, 0, len(ls))
	for _, x := range ls {
		u := x.Utilization
		ws = append(ws, store.PlanWindow{Limit: x.Limit, LimitName: x.LimitName, Window: x.Window, WindowSecs: x.WindowSecs,
			Status: x.Status, Utilization: &u, ResetsAt: x.ResetsAt, TS: ts})
	}
	if err := d.store.SetHarnessPlanWindows(name, ws); err != nil {
		d.log.Error("plan windows", "harness", name, "err", err)
		return
	}
	d.bus.Publish(bus.Event{Type: bus.AccountUsage})
	// A limit whose error named no end gets the used-up window's.
	if n, err := d.store.FillLimitResets(name); err != nil {
		d.log.Error("limit resets", "harness", name, "err", err)
	} else if n > 0 {
		d.bus.Publish(bus.Event{Type: bus.InboxChanged})
	}
}
