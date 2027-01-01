package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
)

// ConfirmError is returned when a change would stop approval requests in a
// project with approvals = "ask" and the request did not confirm it.
type ConfirmError struct{ Msg string }

func (e *ConfirmError) Error() string { return e.Msg }

// ConfigureRequest changes options of a running session; empty fields stay.
type ConfigureRequest struct {
	Model, Mode, Effort string
	Options             map[string]string // other options by id (e.g. Claude's fast)
	// Stop sets a stop (plan, ask, edits, auto): its options and its rule
	// for permission requests together; not with Mode.
	Stop    string
	Confirm bool // allow leaving an asking mode or stop in a guarded project
}

// ConfigureResult is the session's options after a change.
type ConfigureResult struct {
	Options  attention.OptionsView
	Warnings []string
}

// configureTimeout bounds one configure request, all the option changes in
// it together.
const configureTimeout = 30 * time.Second

// guard returns the harness and whether the session's mode is guarded.
func (s *Supervisor) guard(projectID, harnessName string) (config.Harness, bool) {
	cfg := s.Config()
	h := cfg.Harness[harnessName]
	return h, config.ModeGuarded(cfg.Project[projectID], h)
}

// view builds what clients see of a live session's options. Caller holds
// no lock.
func (s *Supervisor) view(l *liveSession) attention.OptionsView {
	h, guarded := s.guard(l.projectID, l.harness)
	l.mu.Lock()
	opts := slices.Clone(l.state.Options)
	mode, hasMode := l.state.Option("mode")
	logged := l.state.Stop
	byAgent := l.state.OptionsByAgent
	l.mu.Unlock()
	v := attention.OptionsView{SessionID: l.id, Guarded: guarded, ByAgent: byAgent}
	var asks func(string) bool
	if guarded {
		asks = h.Asks
		v.ApprovalsOff = hasMode && !h.Asks(mode.Value())
	}
	v.Options = attention.Views(opts, asks)
	v.Stop = attention.EffectiveStop(h, logged, opts)
	v.Stops = attention.StopViews(h, v.Stop, opts, s.stopGuarded(l.projectID))
	if v.Stop == config.StopAuto {
		v.ApprovalsOff = true // sulky answers what the policies leave open
	}
	return v
}

// Options returns the options a running session's agent offers, with
// their current values.
func (s *Supervisor) Options(id string) (attention.OptionsView, error) {
	l, err := s.get(id)
	if err != nil {
		return attention.OptionsView{}, fmt.Errorf("session %s is not running", id)
	}
	return s.view(l), nil
}

// Commands returns the slash commands and skills of a running session.
func (s *Supervisor) Commands(id string) (attention.CommandsView, error) {
	l, err := s.get(id)
	if err != nil {
		return attention.CommandsView{}, fmt.Errorf("session %s is not running", id)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return attention.CommandsView{SessionID: id, Commands: append([]acp.Command(nil), l.state.Commands...)}, nil
}

// Configure changes options of a running session. Each value must be one
// the agent offers. Mode goes first, model last, because one option can
// move another (docs/spikes/claude-code.md): what the agent reports afterwards is
// what counts, and a requested value it did not keep becomes a warning.
func (s *Supervisor) Configure(ctx context.Context, id string, req ConfigureRequest) (ConfigureResult, error) {
	sess, err := s.Store.Session(id)
	if err != nil {
		return ConfigureResult{}, err
	}
	if sess.EndedAt != 0 {
		return ConfigureResult{}, fmt.Errorf("session %s has ended – reclaim it first", id)
	}
	if err := s.checkDriver(id); err != nil {
		return ConfigureResult{}, err
	}
	l, err := s.get(id)
	if err != nil {
		return ConfigureResult{}, fmt.Errorf("session %s is not running", id)
	}
	if req.Stop != "" {
		if req.Mode != "" {
			return ConfigureResult{}, errors.New("set a stop or a mode, not both: the stop sets the mode")
		}
		if !slices.Contains(config.StopIDs, req.Stop) {
			return ConfigureResult{}, fmt.Errorf("no stop %q (%s)", req.Stop, strings.Join(config.StopIDs, ", "))
		}
		if s.stopGuarded(l.projectID) && !config.StopAsks(req.Stop) && !req.Confirm {
			return ConfigureResult{}, &ConfirmError{Msg: fmt.Sprintf("stop %q answers permission requests itself, and project %s has approvals = \"ask\" – confirm to switch", req.Stop, l.projectID)}
		}
	}
	type change struct{ category, id, value string }
	var changes []change
	for _, c := range []change{{"mode", "", req.Mode}, {attention.CategoryEffort, "", req.Effort}} {
		if c.value != "" {
			changes = append(changes, c)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(req.Options)) {
		changes = append(changes, change{id: k, value: req.Options[k]})
	}
	if req.Model != "" {
		changes = append(changes, change{category: "model", value: req.Model})
	}
	if len(changes) == 0 && req.Stop == "" {
		return ConfigureResult{Options: s.view(l)}, nil
	}

	// Check every change before sending any, so a typo changes nothing.
	l.mu.Lock()
	opts := slices.Clone(l.state.Options)
	acpID := l.state.ACPSessionID
	l.mu.Unlock()
	h, guarded := s.guard(l.projectID, sess.Harness)
	if req.Stop != "" && !attention.StopAvailable(h, req.Stop, opts) {
		return ConfigureResult{}, fmt.Errorf("stop %q is not available: harness %s or its agent lacks what it sets (%s)", req.Stop, sess.Harness, strings.Join(h.Stops[req.Stop], ", "))
	}
	find := func(c change) (acp.ConfigOption, bool) {
		for _, o := range opts {
			if (c.id != "" && o.ID == c.id) || (c.id == "" && o.Category == c.category) {
				return o, true
			}
		}
		return acp.ConfigOption{}, false
	}
	targets := make([]acp.ConfigOption, len(changes))
	for i, c := range changes {
		o, ok := find(c)
		if !ok {
			return ConfigureResult{}, fmt.Errorf("the agent offers no %s option", cmp.Or(c.id, attention.OptionKind(c.category)))
		}
		if o.Category == "mode" {
			if req.Stop != "" {
				return ConfigureResult{}, errors.New("set a stop or a mode, not both: the stop sets the mode")
			}
			if guarded && !req.Confirm && !h.Asks(c.value) {
				return ConfigureResult{}, &ConfirmError{Msg: fmt.Sprintf("mode %q stops approval requests, and project %s has approvals = \"ask\" – confirm to switch (asking modes: %s)",
					c.value, l.projectID, strings.Join(h.AskModes, ", "))}
			}
		}
		if vals := optionValues(&o); len(vals) > 0 && !slices.Contains(vals, c.value) {
			return ConfigureResult{}, fmt.Errorf("%s %q is not offered by the agent (available: %s)", cmp.Or(o.Name, o.ID), c.value, strings.Join(vals, ", "))
		}
		targets[i] = o
	}
	cctx, cancel := context.WithTimeout(ctx, configureTimeout)
	defer cancel()
	if req.Stop != "" { // first, like a mode: the options after it may move with it
		if err := s.applyStop(cctx, l, acpID, opts, h, req.Stop); err != nil {
			return ConfigureResult{Options: s.view(l)}, err
		}
	}
	for i, c := range changes {
		if err := l.acp.Call(cctx, acp.MethodSetConfigOption, acp.SetConfigOptionParams{SessionID: acpID, ConfigID: targets[i].ID, Value: c.value}, nil); err != nil {
			return ConfigureResult{Options: s.view(l)}, fmt.Errorf("setting %s to %q: %w", targets[i].ID, c.value, err)
		}
	}
	// The answers have been folded before Call returned (readLoop folds,
	// then dispatches), so the state shows what the agent kept.
	res := ConfigureResult{Options: s.view(l)}
	requested := map[string]string{}
	for _, st := range h.StopSettings(req.Stop) {
		if o, ok := attention.FindStopOption(opts, st.Option); ok {
			requested[o.ID] = st.Value
		}
	}
	for i, c := range changes {
		requested[targets[i].ID] = c.value
	}
	before := map[string]string{}
	for _, o := range opts {
		before[o.ID] = o.Value()
	}
	l.mu.Lock()
	for _, o := range l.state.Options {
		name := cmp.Or(o.Name, o.ID)
		want, asked := requested[o.ID]
		was, existed := before[o.ID]
		switch {
		case asked && o.Value() != want:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s is %q, not %q: the agent changed it again after another option was set", name, o.Value(), want))
		case !asked && existed && was != o.Value():
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s changed from %q to %q as a side effect", name, was, o.Value()))
		}
	}
	l.mu.Unlock()
	return res, nil
}
