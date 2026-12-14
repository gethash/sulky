package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/store"
)

// registerPolicies serves the approval rules of a project
// ([[project.<id>.policy]]). Writes edit the blocks as text like the
// repos: a rule's own block moves or goes with it, comments between blocks
// stay. Order matters (the first match wins), so every result is the
// whole list.
func (d *Daemon) registerPolicies() {
	h := d.api.Handle
	h(api.MPolicyList, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.ProjectRef
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.policyList(q.Project)
	})
	h(api.MPolicyAdd, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.PolicyAddParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		rule, err := checkPolicy(q.Rule)
		if err != nil {
			return nil, err
		}
		return d.editPolicies(q.Project, func(_ config.Project, blocks []string) ([]string, error) {
			i := len(blocks)
			if q.Index != nil {
				if i = *q.Index; i < 0 || i > len(blocks) {
					return nil, badIndex("index", i, len(blocks)+1)
				}
			}
			return slices.Insert(blocks, i, config.PolicyBlock(q.Project, rule)), nil
		})
	})
	h(api.MPolicyUpdate, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.PolicyUpdateParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		rule, err := checkPolicy(q.Rule)
		if err != nil {
			return nil, err
		}
		return d.editPolicies(q.Project, func(p config.Project, blocks []string) ([]string, error) {
			i, err := ruleAt(p, "index", q.Index, q.Hash)
			if err != nil {
				return nil, err
			}
			// The comment lines that describe the rule stay with it.
			blocks[i] = leadingComments(blocks[i]) + config.PolicyBlock(q.Project, rule)
			return blocks, nil
		})
	})
	h(api.MPolicyRemove, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.PolicyRemoveParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.editPolicies(q.Project, func(p config.Project, blocks []string) ([]string, error) {
			i, err := ruleAt(p, "index", q.Index, q.Hash)
			if err != nil {
				return nil, err
			}
			return slices.Delete(blocks, i, i+1), nil
		})
	})
	h(api.MPolicyMove, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.PolicyMoveParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.editPolicies(q.Project, func(p config.Project, blocks []string) ([]string, error) {
			from, err := ruleAt(p, "from", q.From, q.Hash)
			if err != nil {
				return nil, err
			}
			to, err := ruleAt(p, "to", q.To, "")
			if err != nil {
				return nil, err
			}
			b := blocks[from]
			return slices.Insert(slices.Delete(blocks, from, from+1), to, b), nil
		})
	})
	h(api.MPolicyTest, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.PolicyTestParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		proj, ok := d.config().Project[q.Project]
		if !ok {
			return nil, noProject(q.Project)
		}
		rules := proj.Policy
		if q.Rules != nil {
			rules = nil
			for i, r := range *q.Rules {
				cr, err := checkPolicy(r)
				if err != nil {
					return nil, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("rule %d: %s", i, err.(*api.Error).Message)}
				}
				rules = append(rules, cr)
			}
		}
		in := attention.PolicyInput{Kind: q.Kind, Command: q.Command, Paths: q.Paths}
		if q.Tool != "" {
			// The neutral name stands for what any harness would send.
			in.ToolForm = config.MCPToolNeutral
			if in.Tool = config.MCPToolName(in.ToolForm, q.Tool); in.Tool == "" {
				return nil, invalid("tool %q: name an MCP tool as <server>.<tool>, e.g. sulky.commit", q.Tool)
			}
		}
		var dec attention.PolicyDecision
		var trace []attention.RuleCheck
		if q.Stop == "" {
			dec, trace = attention.Trace(rules, in)
		} else {
			sc, err := d.testStop(q)
			if err != nil {
				return nil, err
			}
			dec, trace = attention.TraceStop(rules, in, sc)
		}
		res := api.PolicyTestResult{Action: dec.Action, Rule: dec.Rule, Trace: trace, Stop: dec.Stop}
		if res.Trace == nil {
			res.Trace = []attention.RuleCheck{} // no rules: an empty list, not null
		}
		switch {
		case dec.Stop != "":
			res.Reason = fmt.Sprintf("no rule decides; stop %s allows it (once)", dec.Stop)
		case dec.Reason != "":
			res.Reason = fmt.Sprintf("rule %d does not apply: %s; sulky asks", dec.Rule, dec.Reason)
		case dec.Rule < 0 && q.Stop != "":
			res.Reason = fmt.Sprintf("no rule matches and stop %s does not answer it; sulky asks", q.Stop)
		case dec.Rule < 0:
			res.Reason = "no rule matches; sulky asks"
		default:
			res.Reason = fmt.Sprintf("rule %d matches: %s", dec.Rule, dec.Action)
		}
		return res, nil
	})
}

// testStop is the stop policy.test adds: the stop and the worktree of
// the workspace named (the project's main one by default).
func (d *Daemon) testStop(q api.PolicyTestParams) (attention.StopContext, error) {
	if !slices.Contains(config.StopIDs, q.Stop) {
		return attention.StopContext{}, invalid("stop %q: plan, ask, edits or auto", q.Stop)
	}
	w, err := d.resolveWS(cmp.Or(q.Workspace, q.Project))
	if err != nil {
		return attention.StopContext{}, err
	}
	if w.ProjectID != q.Project {
		return attention.StopContext{}, invalid("workspace %s is not in project %s", w.Ref(), q.Project)
	}
	roots := []string{w.Path}
	for _, r := range w.Repos {
		roots = append(roots, r.Path)
	}
	return attention.StopContext{Stop: q.Stop, Roots: roots, Base: w.Path}, nil
}

// policyList is the project's rules as loaded, with their recent hits.
func (d *Daemon) policyList(id string) (api.PolicyListResult, error) {
	p, ok := d.config().Project[id]
	if !ok {
		return api.PolicyListResult{}, noProject(id)
	}
	return api.PolicyListResult{Project: id, Rules: d.policyRules(id, p.Policy)}, nil
}

// policyRules adds each rule's decisions of the last 7 days. Two rules
// with the same text share a hash; the count goes to the first, which is
// the one that decides.
func (d *Daemon) policyRules(id string, rules []config.Policy) []api.PolicyRule {
	out := []api.PolicyRule{}
	if len(rules) == 0 {
		return out
	}
	hits, err := d.store.RuleHits(id, time.Now().Add(-7*24*time.Hour).UnixMilli())
	if err != nil {
		d.log.Warn("count policy hits", "project", id, "err", err)
	}
	seen := map[string]bool{}
	for i, r := range rules {
		h := r.Hash()
		pr := api.PolicyRule{Index: i, Hash: h, Policy: api.Policy{Name: r.Name, Kind: r.Kind, Command: r.Command, Path: r.Path, Tool: r.Tool, Action: r.Action, AllowCompound: r.AllowCompound}}
		if !seen[h] {
			seen[h] = true
			pr.Hits7d = hits[h]
		}
		out = append(out, pr)
	}
	return out
}

// editPolicies edits the project's policy blocks and returns the new
// list. fn gets the project and the blocks as the file has them now, so
// indexes are checked against the file, not against what was loaded.
func (d *Daemon) editPolicies(id string, fn func(p config.Project, blocks []string) ([]string, error)) (api.PolicyListResult, error) {
	if _, ok := d.config().Project[id]; !ok {
		return api.PolicyListResult{}, noProject(id)
	}
	err := d.editBlocks(id, "policy", "rules", func(p config.Project) int { return len(p.Policy) }, fn)
	if err != nil {
		return api.PolicyListResult{}, err
	}
	reloadErr := d.reload()
	res, err := d.policyList(id)
	if err != nil {
		return res, err
	}
	return res, reloadErr
}

// checkPolicy validates a rule from a client before it is written.
func checkPolicy(p api.Policy) (config.Policy, error) {
	r := config.Policy{Name: strings.TrimSpace(p.Name), Kind: p.Kind, Command: p.Command, Path: p.Path, Tool: strings.TrimSpace(p.Tool), Action: p.Action, AllowCompound: p.AllowCompound}
	if err := r.Check(); err != nil {
		return r, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
	}
	return r, nil
}

// ruleAt checks an index into the project's rules as the file has them;
// with hash, the rule there must be that one (the person picked it from a
// list that may be stale: config.toml edited by hand, or by another
// client).
func ruleAt(p config.Project, name string, idx *int, hash string) (int, error) {
	if idx == nil {
		return 0, &api.Error{Code: acp.CodeInvalidParams, Message: name + " is missing"}
	}
	i := *idx
	if i < 0 || i >= len(p.Policy) {
		return 0, badIndex(name, i, len(p.Policy))
	}
	if hash != "" && p.Policy[i].Hash() != hash {
		return 0, &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("rule %d is no longer the rule you picked (config.toml changed) – list the rules again", i)}
	}
	return i, nil
}

// leadingComments is the comment lines a block starts with.
func leadingComments(block string) string {
	var out strings.Builder
	for _, l := range strings.SplitAfter(block, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			break
		}
		out.WriteString(l)
	}
	return out.String()
}

func badIndex(name string, i, n int) error {
	if n == 0 {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%s %d: the project has no rules", name, i)}
	}
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("%s %d is out of range 0–%d", name, i, n-1)}
}

func noProject(id string) error {
	return &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no project %q", id)}
}

// noteDeciders says on each decision entry who answered and, for a rule,
// which one: its name, else its pattern. A rule edited or removed since
// matches no hash and stays unnamed.
func (d *Daemon) noteDeciders(s store.Session, entries []attention.Entry) {
	var any bool
	for _, e := range entries {
		any = any || e.Approval != ""
	}
	if !any {
		return
	}
	list, err := d.store.Approvals(false, s.ID)
	if err != nil {
		d.log.Warn("approvals for transcript", "session", s.ID, "err", err)
		return
	}
	rows := make(map[string]store.Approval, len(list))
	for _, a := range list {
		rows[a.ID] = a
	}
	var rules []config.Policy
	if p, ok := d.config().Project[d.projectOf(s)]; ok {
		rules = p.Policy
	}
	for i, e := range entries {
		a, ok := rows[e.Approval]
		if !ok {
			continue
		}
		entries[i].DecidedBy = a.DecidedBy
		if a.DecidedBy != "policy" || a.RuleHash == "" {
			continue
		}
		for _, r := range rules {
			if r.Hash() == a.RuleHash {
				entries[i].Rule = cmp.Or(r.Name, r.Command, r.Path, r.Kind)
				break
			}
		}
	}
}
