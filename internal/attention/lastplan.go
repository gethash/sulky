package attention

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/gethash/sulky/internal/acp"
)

// LastPlan is the newest markdown plan an agent put in front of the person:
// what a plan window shows, also after the turn, the checklist or a
// plan_removed cleared State.PlanMarkdown. Only a plan with other text
// replaces it. The fold rebuilds it from events.jsonl.
type LastPlan struct {
	// Markdown is the plan (capped at MaxPlanMarkdown).
	Markdown string
	// Path is the file the harness wrote it to, when the log names one:
	// Claude's ~/.claude/plans/<name>.md, Antigravity's
	// brain/<session>/implementation_plan.md.
	Path string
	// At is when it last changed (unix ms of the envelope that brought the
	// text); Turn is the StartSeq of the turn it came in.
	At   int64
	Turn int64
	// Decided is the person's answer to the approval request that carried
	// this plan (Claude's "Approve Plan", Codex' "Implement this plan?");
	// nil while it waits and for harnesses that ask nothing.
	Decided *PlanDecision

	askSeq int64 // the request envelope that carried it (0: none)
}

// PlanDecision is the answer to a plan's approval request: the chosen
// option's kind ("allow_once", "allow_always", "reject_once", ...;
// "cancelled" when none was chosen), its name as the harness words it, and
// when it was answered (unix ms).
type PlanDecision struct {
	Kind string
	Name string
	At   int64
}

// setLastPlan keeps a markdown plan that arrived: text equal to the kept
// one only adds what is new (the path, a repeated request's question).
// file is the path the same frame names ("" when none; the fold then uses
// the plan file an edit named earlier in this turn). askSeq is the request
// envelope that carried it (0 for an update).
func (s *State) setLastPlan(text, file string, ts, askSeq int64, r *Result) {
	text = cutBytes(text, MaxPlanMarkdown)
	if strings.TrimSpace(text) == "" {
		return
	}
	if file == "" && s.planFile != "" && s.planFileTurn == s.TurnStartSeq {
		file = s.planFile
	}
	p := s.LastPlan
	if p == nil || p.Markdown != text {
		s.LastPlan = &LastPlan{Markdown: text, Path: file, At: ts, Turn: s.TurnStartSeq, askSeq: askSeq}
		r.PlanChanged = true
		return
	}
	if file != "" && p.Path != file {
		p.Path = file
		r.PlanChanged = true
	}
	if askSeq != 0 && p.askSeq != askSeq {
		// asked again, the same plan: the earlier answer is void
		p.askSeq = askSeq
		if p.Decided != nil {
			p.Decided = nil
			r.PlanChanged = true
		}
	}
}

// decidePlan notes the answer to the request askSeq, when it is the one
// that carried the last plan.
func (s *State) decidePlan(askSeq int64, kind, name string, ts int64, r *Result) {
	if p := s.LastPlan; p != nil && askSeq != 0 && p.askSeq == askSeq {
		p.Decided = &PlanDecision{Kind: kind, Name: name, At: ts}
		r.PlanChanged = true
	}
}

// notePlanFile reads the plan files the harnesses write as tool calls
// (docs/spikes/claude-code.md, docs/spikes/antigravity.md):
//
//   - Claude edits ~/.claude/plans/<name>.md before it asks to leave plan
//     mode; the plan comes with the request, so the edit only names its
//     file (kept for the plan of this turn).
//   - Antigravity writes brain/<session>/implementation_plan.md and asks
//     nothing; the completed edit is the plan (rawInput.Content, also the
//     newText of its diff).
//
// A subagent's edits are not the agent's plan.
func (s *State) notePlanFile(u *acp.SessionUpdate, ts int64, r *Result) {
	if u.Kind != "edit" || acp.Subagent(u.Meta) != (acp.SubagentMark{}) {
		return
	}
	for _, l := range acp.ToolLocations(u.Content, u.Locations) {
		switch {
		case isClaudePlanFile(l.Path):
			s.planFile, s.planFileTurn = l.Path, s.TurnStartSeq
		case isAntigravityPlanFile(l.Path) && u.Status == "completed":
			text := planFileText(u)
			if strings.TrimSpace(text) == "" {
				continue
			}
			s.setPlanMarkdown(text, "", r)
			s.setLastPlan(text, l.Path, ts, 0, r)
		}
	}
}

// switchModePlan is the markdown plan a request to leave plan mode carries
// (Claude's "Approve Plan": kind switch_mode, rawInput.plan); false when
// the call is another kind or its plan is blank.
func switchModePlan(tc acp.ToolCallInfo) (string, bool) {
	if tc.Kind != "switch_mode" {
		return "", false
	}
	var in struct {
		Plan string `json:"plan"`
	}
	if json.Unmarshal(tc.RawInput, &in) != nil || strings.TrimSpace(in.Plan) == "" {
		return "", false
	}
	return in.Plan, true
}

// PlanHeading is the name of a markdown plan: its first non-empty line
// without heading marks, uncut. The TUI and the approval's detail name a
// plan by it.
func PlanHeading(md string) string {
	for _, l := range strings.Split(strings.TrimSpace(md), "\n") {
		if t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); t != "" {
			return t
		}
	}
	return ""
}

// PlanLines is the length of a markdown plan in lines, blank ones at its
// start and end left out.
func PlanLines(md string) int {
	return strings.Count(strings.TrimSpace(md), "\n") + 1
}

// planSummary is the detail of a request to approve a plan, "Round tax
// once per order · 21 lines", instead of the request's rawInput: the plan
// itself stays readable in full as LastPlan.
func planSummary(md string) string {
	n := PlanLines(md)
	lines := fmt.Sprintf("%d lines", n)
	if n == 1 {
		lines = "1 line"
	}
	return oneLine(PlanHeading(md), 60) + " · " + lines
}

func isClaudePlanFile(p string) bool {
	return path.Ext(p) == ".md" && strings.Contains(p, "/.claude/plans/")
}

func isAntigravityPlanFile(p string) bool {
	return path.Base(p) == "implementation_plan.md" && strings.Contains(p, "/brain/")
}

// planFileText is the whole text a completed write of a plan file left:
// Antigravity's rawInput.Content of an overwrite, else a diff's newText. A
// partial edit (Target/Replacement, Append) leaves no whole text in the
// log, so it yields none and the kept plan stays.
func planFileText(u *acp.SessionUpdate) string {
	var in struct {
		Content string `json:"Content"`
		Target  string `json:"Target"`
		Append  bool   `json:"Append"`
	}
	_ = json.Unmarshal(u.RawInput, &in)
	if in.Target != "" || in.Append {
		return ""
	}
	if in.Content != "" {
		return in.Content
	}
	var blocks []struct {
		Type    string `json:"type"`
		NewText string `json:"newText"`
	}
	if json.Unmarshal(u.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "diff" && b.NewText != "" {
				return b.NewText
			}
		}
	}
	return ""
}
