package attention

import "github.com/gethash/sulky/internal/acp"

// Option kinds: what a client shows a configuration option as. ACP
// categories map onto them; everything else is "other".
const (
	OptionModel  = "model"
	OptionMode   = "mode"
	OptionEffort = "effort"
	OptionOther  = "other"
)

// CategoryEffort is the ACP category of the reasoning effort option.
const CategoryEffort = "thought_level"

// SessionOption is one configuration option of a session, for clients.
type SessionOption struct {
	ID       string        `json:"id"`
	Name     string        `json:"name,omitempty"`
	Kind     string        `json:"kind"`               // model | mode | effort | other
	Category string        `json:"category,omitempty"` // as the agent names it
	Current  string        `json:"current"`
	Values   []OptionValue `json:"values,omitempty"`
}

// OptionValue is one value a select option offers. Asks is set for mode
// values in a guarded session and in harness.list's options: the agent
// still asks before edits and commands in this mode.
type OptionValue struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Asks        bool   `json:"asks,omitempty"`
}

// OptionsView is what session.options returns and session.options_changed
// carries.
type OptionsView struct {
	SessionID string          `json:"session_id"`
	Options   []SessionOption `json:"options"`
	// Guarded: the project has approvals = "ask" and the harness enforces
	// it through its mode, so leaving an asking mode needs a confirmation.
	Guarded bool `json:"guarded,omitempty"`
	// ApprovalsOff: guarded, and the current mode does not ask – the
	// inbox stays quiet while it lasts.
	ApprovalsOff bool `json:"approvals_off,omitempty"`
	// Stops are the four stops of the ring (plan, ask, edits, auto) as the
	// session's harness resolves them; Stop is the one the session is in
	// ("" when its mode is outside the ring, e.g. bypassPermissions). Empty
	// for a harness without stops.
	Stops []Stop `json:"stops,omitempty"`
	Stop  string `json:"stop,omitempty"`
	// ByAgent: the latest change came from the agent by itself (it left
	// plan mode, say), not from a person through any client. A client
	// names the agent as the one who switched only then.
	ByAgent bool `json:"by_agent,omitempty"`
}

// OptionKind maps an ACP category to an option kind.
func OptionKind(category string) string {
	switch category {
	case "model":
		return OptionModel
	case "mode":
		return OptionMode
	case CategoryEffort:
		return OptionEffort
	}
	return OptionOther
}

// Views converts the agent's options for clients. asks, if not nil, marks
// the mode values in which the agent still asks.
func Views(opts []acp.ConfigOption, asks func(mode string) bool) []SessionOption {
	out := make([]SessionOption, 0, len(opts))
	for _, o := range opts {
		v := SessionOption{ID: o.ID, Name: o.Name, Kind: OptionKind(o.Category), Category: o.Category, Current: o.Value()}
		for _, x := range o.Values() {
			ov := OptionValue{Value: x.Value, Name: x.Name, Description: x.Description}
			if v.Kind == OptionMode && asks != nil {
				ov.Asks = asks(x.Value)
			}
			v.Values = append(v.Values, ov)
		}
		out = append(out, v)
	}
	return out
}
