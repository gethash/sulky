package supervisor

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
)

// ---- stops: plan, ask, edits, auto ----
//
// A stop is a harness mode (one or more options, config.Harness.Stops)
// plus a rule for how sulky answers the session's permission requests
// (attention.EvaluateStop). The options go out as set_config_option
// requests that carry the stop in _meta, so the stop is in the log and
// the fold rebuilds it (State.Stop).

// stopGuarded reports whether stops that answer requests themselves (edits,
// auto) need a confirmation in the project: approvals = "ask", whatever
// way the harness asks (its mode or, like OpenCode, its environment).
func (s *Supervisor) stopGuarded(projectID string) bool {
	return s.Config().Project[projectID].Approvals == "ask"
}

// planStop checks the stop a start or reclaim asks for: one the harness
// has, and in a guarded project one that asks. With a stop the mode is
// left to it.
func (s *Supervisor) planStop(p *launchPlan) {
	if p.stop == "" {
		return
	}
	if len(p.h.StopSettings(p.stop)) == 0 {
		p.warnings = append(p.warnings, fmt.Sprintf("harness %s has no stop %q – started without one", p.hname, p.stop))
		p.stop = ""
		return
	}
	if p.proj.Approvals == "ask" && !config.StopAsks(p.stop) {
		p.warnings = append(p.warnings, fmt.Sprintf("stop %q answers requests itself, and project %s has approvals = \"ask\" – started in %q", p.stop, p.ws.ProjectID, config.StopAsk))
		p.stop = config.StopAsk
		if len(p.h.StopSettings(p.stop)) == 0 {
			p.stop = ""
			return
		}
	}
	p.mode = ""
}

// startStop sets the planned stop right after session/new, session/load
// or session/fork, before effort and model (an option set later wins),
// and returns the mode to set after it. In a guarded project a stop the
// agent cannot take leaves the ask mode in its place, as without a stop:
// else the session would run in whatever mode the agent started in or
// restored.
func (s *Supervisor) startStop(ctx context.Context, l *liveSession, acpID string, opts []acp.ConfigOption, p launchPlan) (mode string, warnings []string) {
	if p.stop == "" {
		return p.mode, nil
	}
	err := s.applyStop(ctx, l, acpID, opts, p.h, p.stop)
	if err == nil {
		return p.mode, nil
	}
	w := fmt.Sprintf("stop %q not set: %v", p.stop, err)
	if config.ModeGuarded(p.proj, p.h) && p.mode == "" {
		return p.h.AskMode, []string{fmt.Sprintf("%s – project %s has approvals = \"ask\": mode %q instead", w, p.ws.ProjectID, p.h.AskMode)}
	}
	return p.mode, []string{w}
}

// applyStop sends the options of stop, each marked with it. Every value
// is checked against what the agent offers first, so a stop it cannot do
// changes nothing.
func (s *Supervisor) applyStop(ctx context.Context, l *liveSession, acpID string, opts []acp.ConfigOption, h config.Harness, stop string) error {
	sets := h.StopSettings(stop)
	if len(sets) == 0 {
		return fmt.Errorf("the harness has no stop %q", stop)
	}
	targets := make([]acp.ConfigOption, len(sets))
	for i, st := range sets {
		o, ok := attention.FindStopOption(opts, st.Option)
		if !ok {
			return fmt.Errorf("the agent offers no %s option", cmp.Or(st.Option, "mode"))
		}
		if vals := optionValues(&o); len(vals) > 0 && !slices.Contains(vals, st.Value) {
			return fmt.Errorf("%s %q is not offered by the agent (available: %s)", cmp.Or(o.Name, o.ID), st.Value, strings.Join(vals, ", "))
		}
		targets[i] = o
	}
	meta := acp.StopMeta(stop)
	for i, st := range sets {
		if err := l.acp.Call(ctx, acp.MethodSetConfigOption, acp.SetConfigOptionParams{SessionID: acpID, ConfigID: targets[i].ID, Value: st.Value, Meta: meta}, nil); err != nil {
			return fmt.Errorf("setting %s to %q: %w", targets[i].ID, st.Value, err)
		}
	}
	return nil
}

// stop is the stop the live session is in (attention.EffectiveStop).
// Caller holds no lock.
func (l *liveSession) stop() string {
	h := l.sup.Config().Harness[l.harness]
	l.mu.Lock()
	defer l.mu.Unlock()
	return attention.EffectiveStop(h, l.state.Stop, l.state.Options)
}

// stopContext is what the session's stop adds to the policy rules.
func (s *Supervisor) stopContext(l *liveSession) attention.StopContext {
	sc := attention.StopContext{Stop: l.stop()}
	if ws, err := s.Store.Workspace(l.wsID); err == nil {
		sc.Roots = workspaceRoots(ws)
	}
	return sc
}

// reclaimStop is the stop a reclaim restores: the session's last one,
// unless it answered requests itself in a guarded project – a
// confirmation counts for one run, not for ever.
func (s *Supervisor) reclaimStop(projectID, harnessName, stop string) (string, string) {
	if stop == "" || config.StopAsks(stop) || !s.stopGuarded(projectID) {
		return stop, ""
	}
	if len(s.Config().Harness[harnessName].StopSettings(config.StopAsk)) == 0 {
		return "", fmt.Sprintf("stop %q not restored: project %s has approvals = \"ask\"", stop, projectID)
	}
	return config.StopAsk, fmt.Sprintf("stop %q not restored: project %s has approvals = \"ask\" – back to %q", stop, projectID, config.StopAsk)
}
