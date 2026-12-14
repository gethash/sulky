package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/supervisor"
)

// A harness that never ran a session has no log to fold its options
// from, so a planner's model or effort for it could not be checked: the
// daemon then probes it (supervisor.ProbeOptions: initialize and
// session/new in a scratch directory, no prompt, no session) and keeps
// what it offered here until a real session's log says more.
const (
	// probeTimeout bounds one probe, which runs off every lock and every
	// request: a cold npx start downloads the adapter first.
	probeTimeout = 90 * time.Second
	// probeWait is how long a request waits for a probe; one that takes
	// longer goes on alone and serves the next request.
	probeWait = 30 * time.Second
)

// probes are the probes of this daemon run by harness name: at most one
// per harness and its config, coalesced, kept whether it worked or not
// (a failure is logged once and leaves the options unknown, as before).
type probes struct {
	mu sync.Mutex
	m  map[string]*probe
}

type probe struct {
	key     string        // the harness's config it ran with
	done    chan struct{} // closed when it ended
	options []acp.ConfigOption
}

// probedOptions are the options a probe of the harness found, as clients
// see them; nil when none ran, it failed, or it did not end within wait.
// With wait > 0 it starts a probe unless one ran for the harness's
// current config (and waits for it at most that long or until ctx ends);
// with 0 it only reads what an earlier one found.
func (d *Daemon) probedOptions(ctx context.Context, name string, wait time.Duration) []attention.SessionOption {
	h, ok := d.config().Harness[name]
	if !ok {
		return nil
	}
	raw, _ := json.Marshal(h)
	key := string(raw)
	p := &d.probes
	p.mu.Lock()
	pr := p.m[name]
	if pr == nil || pr.key != key {
		if wait <= 0 {
			p.mu.Unlock()
			return nil
		}
		if p.m == nil {
			p.m = map[string]*probe{}
		}
		pr = &probe{key: key, done: make(chan struct{})}
		p.m[name] = pr
		go d.runProbe(name, pr)
	}
	p.mu.Unlock()
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-pr.done:
		case <-t.C:
		case <-ctx.Done():
		}
	}
	select {
	case <-pr.done:
		if pr.options == nil {
			return nil
		}
		return attention.Views(pr.options, h.Asks)
	default:
		return nil
	}
}

// runProbe runs one probe and ends it. A harness that could not be
// started for one (not installed, no key) is forgotten, so it is tried
// again once it can be.
func (d *Daemon) runProbe(name string, pr *probe) {
	defer close(pr.done)
	ctx, cancel := context.WithTimeout(d.ctx, probeTimeout)
	defer cancel()
	opts, err := d.sup.ProbeOptions(ctx, name)
	switch {
	case errors.Is(err, supervisor.ErrNotProbed):
		d.probes.mu.Lock()
		if d.probes.m[name] == pr {
			delete(d.probes.m, name)
		}
		d.probes.mu.Unlock()
		d.log.Debug("harness probe", "harness", name, "err", err)
	case err != nil:
		if d.ctx.Err() == nil {
			d.log.Warn("harness probe failed – its model and effort are not checked before a start", "harness", name, "err", err)
		}
	default:
		pr.options = opts
		if pr.options == nil {
			pr.options = []acp.ConfigOption{}
		}
		d.log.Info("harness probed", "harness", name, "options", len(opts))
	}
}
