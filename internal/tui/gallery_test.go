package tui

// The gallery renders every screen of the UI from staged data, for design
// reviews and before/after comparisons. It runs only when SULKY_GALLERY
// names an output directory (make gallery):
//
//	screens.json  every screen: id, title, size, theme and the screen as HTML
//	<id>.txt      the screen as plain text
//	index.html    all screens on one page

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// ---- staged data ----

// galleryConn answers like a daemon with a fixed state; transcripts, diffs
// and terminals are looked up by session or workspace.
type galleryConn struct {
	status      api.StatusResult
	inbox       []api.InboxEntry
	transcripts map[string][]attention.Entry           // by session id
	toolOuts    map[string]api.SessionToolOutputResult // session.tool_output by session id and "/" and tool call id
	diffs       map[string][]workspace.RepoDiff
	terms       map[string][]terminal.Info          // by workspace ref
	outputs     map[string]string                   // terminal output by terminal id
	options     map[string]api.SessionOptionsResult // by session id
	subagents   map[string][]attention.Subagent     // by session id
	runs        map[string][]store.Session          // earlier sessions by workspace ref, newest first
	branches    map[string][]workspace.Branch       // by project
	configs     map[string]api.ProjectConfig        // by project
	noCommits   map[string]bool                     // projects whose repo has no commit yet
	usage       []store.PlanWindow
	holders     map[string]*store.BranchHolder // by branch: where the dry run says it is checked out
	turns       map[string][]store.Turn        // finished turns by session id (session.context_history)
	beforeFirst map[string]bool                // session.context_history's before_first by session id
	harnesses   []api.HarnessInfo              // harness.list
	forks       []api.SessionForkParams        // session.fork as asked
	archived    map[string][]store.Workspace   // archived workspaces by project, newest first
	restoredOf  map[string][]store.Workspace   // workspace.sessions' restored_from by workspace
	dirty       map[string]bool                // by ref: archive_check finds uncommitted changes
	restores    []api.WorkspaceRestoreParams   // workspace.restore as asked, dry runs too
	histVariant string                         // workspace.history's staged state: "" (board 923), detached, shallow, empty
	watches     []api.WorkspaceWatchParams     // workspace.watch as asked
	fetches     []string                       // project.fetch as asked, by project
	fetchErr    error                          // what project.fetch answers instead of a fetch
	arranged    []api.ProjectArrangeParams     // project.arrange as asked
	arrangeErr  error                          // what project.arrange answers instead of a change
	events      chan api.Event
}

func (g *galleryConn) Call(_ context.Context, method string, params, result any) error {
	var p struct {
		Workspace string `json:"workspace"`
		Session   string `json:"session"`
		ID        string `json:"id"`
		Subagent  string `json:"subagent"`
		Project   string `json:"project"`
		Title     string `json:"title"`
	}
	b, _ := json.Marshal(params)
	json.Unmarshal(b, &p)
	var res any
	switch method {
	case api.MStatus:
		res = g.status
	case api.MInboxList:
		res = api.InboxResult{Entries: g.inbox}
	case api.MSessionTranscript:
		es := g.transcripts[p.Session]
		r := api.SessionTranscriptResult{Entries: es, LastSeq: int64(len(es))}
		if p.Subagent != "" { // its own entries, as the daemon filters them
			r.Entries = nil
			for _, a := range g.subagents[p.Session] {
				if a.ID == p.Subagent {
					r.Subagent = &a
					for _, e := range es {
						if e.Parent == a.Spawn {
							r.Entries = append(r.Entries, e)
						}
					}
				}
			}
		}
		res = r
	case api.MSessionToolOutput:
		var tp api.SessionToolOutputParams
		json.Unmarshal(b, &tp)
		out, ok := g.toolOuts[tp.Session+"/"+tp.ToolCallID]
		for _, e := range g.transcripts[tp.Session] { // a call that put out nothing answers empty
			ok = ok || (e.ToolCallID == tp.ToolCallID && e.ToolCallID != "")
		}
		if !ok {
			return &api.Error{Code: api.CodeNotFound, Message: "no such tool call"}
		}
		res = out
	case api.MSessionSubagents:
		res = api.SessionSubagentsResult{Subagents: g.subagents[p.Session]}
	case api.MWorkspaceSessions:
		res = api.WorkspaceSessionsResult{Workspace: p.Workspace, Sessions: g.runs[p.Workspace], RestoredFrom: g.restoredOf[p.Workspace]}
	case api.MAccountUsage:
		res = api.AccountUsageResult{Windows: g.usage}
	case api.MProjectConfig:
		res = g.configs[p.Project]
	case api.MProjectUpdate: // only the keys the TUI writes
		var q api.ProjectUpdateParams
		json.Unmarshal(b, &q)
		c := g.configs[q.Project]
		if q.AgentWorkspaces != nil {
			c.AgentWorkspaces = *q.AgentWorkspaces
		}
		if q.MaxAgentWorkspaces != nil {
			c.MaxAgentWorkspaces = *q.MaxAgentWorkspaces
		}
		g.configs[q.Project] = c
		res = c
	case api.MProjectBranches:
		res = api.ProjectBranchesResult{Project: p.Project, Repos: []api.RepoBranches{{Repo: p.Project + "/site", Branches: g.branches[p.Project], NoCommits: g.noCommits[p.Project]}}}
	case api.MConfigDaemon:
		res = api.DaemonConfig{PortBlock: 10}
	case api.MWorkspaceCreate: // only the dry run behind N's preview
		var q api.WorkspaceCreateParams
		json.Unmarshal(b, &q)
		if free := g.freeName(q); free != "" { // as the daemon refuses a name an active workspace holds
			return &api.Error{Code: acp.CodeInvalidParams, Message: "workspace " + q.Project + "/" + q.Name + " exists: choose another name, e.g. " + free,
				Msg: msg.New(msg.WorkspaceNameTaken, "name", q.Name, "suggestion", free)}
		}
		res = g.preview(q)
	case api.MWorkspaceDiff:
		var q api.WorkspaceDiffParams
		json.Unmarshal(b, &q)
		res = g.scopedDiff(q)
	case api.MSessionFork: // files want the person's yes, like the daemon
		var q api.SessionForkParams
		json.Unmarshal(b, &q)
		g.forks = append(g.forks, q)
		r, err := g.fork(q)
		if err != nil {
			return err
		}
		res = r
	case api.MTerminalList:
		res = g.terms[p.Workspace]
	case api.MTerminalRename:
		for ref, ts := range g.terms {
			for i := range ts {
				if ts[i].ID == p.ID {
					g.terms[ref][i].Title = p.Title
					res = g.terms[ref][i]
				}
			}
		}
	case api.MTerminalRead:
		res = api.TerminalReadResult{Output: []byte(g.outputs[p.ID])}
	case api.MWorkspaceHistory:
		var q api.WorkspaceHistoryParams
		json.Unmarshal(b, &q)
		res = g.history(q)
	case api.MWorkspaceFileHistory:
		var q api.WorkspaceFileHistoryParams
		json.Unmarshal(b, &q)
		res = g.fileHistory(q)
	case api.MWorkspaceWatch:
		var q api.WorkspaceWatchParams
		json.Unmarshal(b, &q)
		g.watches = append(g.watches, q)
		res = struct{}{}
	case api.MSessionOutline:
		res = api.SessionOutlineResult{Turns: g.outline(p.Session)}
	case api.MSessionContextHistory:
		res = api.SessionContextHistoryResult{Turns: g.turns[p.Session], BeforeFirst: g.beforeFirst[p.Session]}
	case api.MWorkspaceList: // Git: the board's rows of the project
		var q api.WorkspaceListParams
		json.Unmarshal(b, &q)
		if q.Archived {
			res = g.archivedPage(q)
			break
		}
		var ws []store.Workspace
		for _, r := range g.status.Rows {
			if p.Project == "" || r.Project.ID == p.Project {
				ws = append(ws, r.Workspace)
			}
		}
		res = ws
	case api.MProjectArrange:
		var q api.ProjectArrangeParams
		json.Unmarshal(b, &q)
		g.arranged = append(g.arranged, q)
		if g.arrangeErr != nil {
			return g.arrangeErr
		}
		res = g.arrange(q)
	case api.MProjectLayout:
		res = g.layout()
	case api.MProjectFetch:
		if g.fetchErr != nil {
			return g.fetchErr
		}
		res = g.fetch(p.Project)
	case api.MForgeStatus:
		res = gitHubForge("you")
	case api.MWorkspaceConflicts:
		res = api.ConflictsResult{CheckedAt: g.status.GitCheckedAt, Conflicts: g.status.Conflicts}
	case api.MWorkspacePrune: // the Git view asks without an age for the orphans: nothing to report
		var q api.WorkspacePruneParams
		json.Unmarshal(b, &q)
		res = g.pruneReport(q)
	case api.MProjectActivity:
		var ap api.ProjectActivityParams
		json.Unmarshal(b, &ap)
		res = g.activity(ap)
	case api.MWorkspaceArchive: // w: the daemon's Landed rule let it go
		res = api.WorkspaceArchiveResult{Teardown: "ok"}
	case api.MVersion: // a daemon on devbox (board 932); only asked over another socket
		res = api.VersionResult{API: api.Version, MachineID: "devbox-id", Home: "/home/berk"}
	case api.MSystemCheck:
		res = api.SystemCheckResult{Host: "devbox", OS: "Ubuntu 24.04", Arch: "amd64", MachineID: "devbox-id", Home: "/home/berk"}
	case api.MWorkspaceOpen:
		res = api.WorkspaceOpenResult{Target: "/home/berk/.sulky/worktrees/" + p.Workspace}
	case api.MWorkspaceArchiveCheck:
		var q api.WorkspaceArchiveParams
		json.Unmarshal(b, &q)
		res = g.archiveChecks(q)
	case api.MWorkspacePurge:
		var q api.WorkspacePurgeParams
		json.Unmarshal(b, &q)
		if q.Workspace == "" && !q.Confirm && (q.All || q.ArchivedBefore != 0) { // a filter without confirm lists
			res = api.WorkspacePurgeResult{Items: g.purgeList(q)}
			break
		}
		if !q.Confirm {
			return fmt.Errorf("purge requires confirmation")
		}
		var purged api.WorkspacePurgeResult
		for project, archived := range g.archived {
			g.archived[project] = slices.DeleteFunc(archived, func(w store.Workspace) bool {
				if w.ID != q.Workspace {
					return false
				}
				purged = api.WorkspacePurgeResult{ID: w.ID, Workspace: w.Ref()}
				return true
			})
		}
		if purged.ID == "" {
			return fmt.Errorf("missing archive")
		}
		res = purged
	case api.MWorkspaceRestore:
		var q api.WorkspaceRestoreParams
		json.Unmarshal(b, &q)
		g.restores = append(g.restores, q)
		r, err := g.restore(q)
		if err != nil { // a refusal's data goes into the result, as api.Client does
			out, _ := json.Marshal(r)
			json.Unmarshal(out, result)
			return err
		}
		res = r
	case api.MSessionCommands:
		res = api.SessionCommandsResult{SessionID: p.Session, Commands: []acp.Command{
			{Name: "compact", Description: "Clear the history but keep a summary in context"},
			{Name: "context", Description: "Show the current context usage"},
			{Name: "code-review", Description: "Review the current diff for bugs"},
		}}
	case api.MWorkspaceCommitCheck: // the dry run behind the commit composer
		res = api.WorkspaceCommitResult{DryRun: true, Trailers: []string{"Assisted-by: Claude Opus 5.5"}, Commits: []workspace.RepoCommit{
			{Repo: "shop/site", Files: []string{"src/cart/checkout.ts", "src/cart/AddressStep.tsx", "src/flags.ts"}, Excluded: []string{".env"}},
			{Repo: "shop/api", Files: []string{"routes/shipping.go", "routes/shipping_test.go"}},
		}}
	case api.MHarnessList:
		res = g.harnesses
	case api.MWorkspaceAcceptProposal:
		w, err := g.accept(b)
		if err != nil {
			return err
		}
		res = w
	case api.MWorkspaceAcceptProposals:
		res = g.acceptMany(b)
	case api.MWorkspaceCreateMany:
		r, err := g.createMany(b)
		if err != nil {
			return err
		}
		res = r
	case api.MSessionOptions:
		v, ok := g.options[p.Session]
		if !ok {
			return fmt.Errorf("session %s is not running", p.Session)
		}
		res = v
	case api.MApprovalDecide: // leaving plan mode for a mode that does not ask wants the person's yes
		var q api.ApprovalDecideParams
		json.Unmarshal(b, &q)
		for _, r := range g.status.Rows {
			for _, a := range r.Approvals {
				if a.ID == q.ID && a.ToolKind == "switch_mode" && q.Decision == "allow_always" && !q.Confirm {
					return &api.Error{Code: api.CodeConfirm, Message: "this answer switches the session to a mode that does not ask, and project shop has approvals = \"ask\""}
				}
			}
		}
	case api.MApprovalAnswer: // a question: checked and said in words, like the daemon
		var q api.ApprovalAnswerParams
		json.Unmarshal(b, &q)
		for _, r := range g.status.Rows {
			for _, a := range r.Approvals {
				if a.ID != q.ID || a.Question == nil {
					continue
				}
				if q.Action == acp.ElicitAccept {
					content, err := a.Question.ValidateAnswer(q.Answers)
					if err != nil {
						return &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
					}
					a.Answer = a.Question.AnswerText(content)
				}
				res = a
			}
		}
	case api.MSessionConfigure: // a stop: a locked one wants the person's yes, like the daemon
		var q api.SessionConfigureParams
		json.Unmarshal(b, &q)
		v := g.options[p.Session]
		for _, st := range v.Stops {
			if st.ID == q.Stop && st.Locked && !q.Confirm {
				return &api.Error{Code: api.CodeConfirm, Message: fmt.Sprintf("stop %s answers requests itself, and project shop has approvals = \"ask\"", st.Name)}
			}
		}
		v.Stop = q.Stop
		res = api.SessionConfigureResult{Options: v}
	}
	if result == nil || res == nil {
		return nil
	}
	out, _ := json.Marshal(res)
	return json.Unmarshal(out, result)
}
func (g *galleryConn) Events() <-chan api.Event { return g.events }
func (g *galleryConn) Close() error             { return nil }

type wsSpec struct {
	name, kind, state, detail string
	title                     string
	port                      int
	repos                     []store.WorkspaceRepo
	sess                      *store.Session
	approvals                 []store.Approval
	transcript                []attention.Entry
	toolOuts                  map[string]api.SessionToolOutputResult // by tool call id
	proposal                  *api.InboxReview                       // the agent's pull request proposal
	proposalErr               *msg.Message                           // why opening it failed (LastError says it in English)
	message                   *msg.Message                           // the workspace's state message (start_failed)
	wsProposals               []api.InboxReview                      // the agent's proposals of new workspaces
	startedBy                 string                                 // the planner's ref: an agent started this workspace
	turns                     []store.Turn                           // the session's finished turns (session.context_history)
	beforeFirst               bool                                   // a snapshot from before its first turn (context_history's before_first)
	diff                      []workspace.RepoDiff                   // workspace.diff, when not stagedDiff's
	age                       time.Duration                          // how long ago the workspace was made (0: by its place in the list)
	overlapsWith              string                                 // the ref of a workspace whose files this one changes too
}

type projSpec struct {
	id, name string
	group    string // the sidebar group; "" ungrouped
	ws       []wsSpec
}

// layout is project.layout of the staged projects.
func (g *galleryConn) layout() api.ProjectLayout {
	l := api.ProjectLayout{Projects: []string{}, Groups: []api.ProjectGroup{}}
	for _, p := range g.status.Projects {
		if p.Group == "" {
			l.Projects = append(l.Projects, p.ID)
			continue
		}
		i := slices.IndexFunc(l.Groups, func(x api.ProjectGroup) bool { return x.Name == p.Group })
		if i < 0 {
			l.Groups = append(l.Groups, api.ProjectGroup{Name: p.Group})
			i = len(l.Groups) - 1
		}
		l.Groups[i].Projects = append(l.Groups[i].Projects, p.ID)
	}
	return l
}

// arrange is project.arrange: the projects and rows in the new order, each
// project with its group; a project the layout does not name goes last.
func (g *galleryConn) arrange(q api.ProjectArrangeParams) api.ProjectLayout {
	var order, groups []string
	for _, id := range q.Projects {
		order, groups = append(order, id), append(groups, "")
	}
	for _, gr := range q.Groups {
		for _, id := range gr.Projects {
			order, groups = append(order, id), append(groups, gr.Name)
		}
	}
	byID := map[string]api.ProjectSummary{}
	for _, p := range g.status.Projects {
		byID[p.ID] = p
	}
	var out []api.ProjectSummary
	for i, id := range order {
		if p, ok := byID[id]; ok {
			p.Group = groups[i]
			out = append(out, p)
			delete(byID, id)
		}
	}
	for _, p := range g.status.Projects {
		if _, ok := byID[p.ID]; ok {
			out = append(out, p)
		}
	}
	g.status.Projects = out
	rank := map[string]int{}
	for i, p := range out {
		rank[p.ID] = i
	}
	slices.SortStableFunc(g.status.Rows, func(a, b api.BoardRow) int { return rank[a.Project.ID] - rank[b.Project.ID] })
	return g.layout()
}

// inLayoutOrder puts staged projects in the order the daemon lists them:
// the ungrouped ones, then each group's, in the order of their first project.
func inLayoutOrder(ps []projSpec) []projSpec {
	var out, grouped []projSpec
	var names []string
	for _, p := range ps {
		if p.group == "" {
			out = append(out, p)
			continue
		}
		if !slices.Contains(names, p.group) {
			names = append(names, p.group)
		}
		grouped = append(grouped, p)
	}
	for _, n := range names {
		for _, p := range grouped {
			if p.group == n {
				out = append(out, p)
			}
		}
	}
	return out
}

// activity stages project.activity from the board: a session's finished
// turns are runs with idle between them, then its state since StateSince
// (without turns: a run of 40 minutes before it); a workspace ahead of its
// base made one commit 10 minutes before its state began.
func (g *galleryConn) activity(p api.ProjectActivityParams) api.ProjectActivityResult {
	res := api.ProjectActivityResult{Project: p.Project, From: p.From, To: p.To}
	clip := func(spans []store.StateSpan, s store.StateSpan) []store.StateSpan {
		s.From, s.To = max(s.From, p.From), min(s.To, p.To)
		if s.From >= s.To {
			return spans
		}
		return append(spans, s)
	}
	for _, r := range g.status.Rows {
		if r.Project.ID != p.Project || r.Session == nil {
			continue
		}
		s := r.Session
		lane := api.ActivityLane{Workspace: r.Workspace.Ref(), WorkspaceID: r.Workspace.ID}
		since := s.StateSince
		if turns := g.turns[s.ID]; len(turns) > 0 {
			last := int64(0)
			for _, t := range turns {
				if last > 0 {
					lane.Spans = clip(lane.Spans, store.StateSpan{Session: s.ID, State: "idle", From: last, To: t.StartedAt})
				}
				lane.Spans = clip(lane.Spans, store.StateSpan{Session: s.ID, State: "running", From: t.StartedAt, To: t.TS})
				last = t.TS
			}
			if last < since {
				lane.Spans = clip(lane.Spans, store.StateSpan{Session: s.ID, State: "idle", From: last, To: since})
			}
		} else {
			lane.Spans = clip(lane.Spans, store.StateSpan{Session: s.ID, State: "running", From: since - (40 * time.Minute).Milliseconds(), To: since})
		}
		lane.Spans = clip(lane.Spans, store.StateSpan{Session: s.ID, State: s.State, From: since, To: p.To})
		for _, rp := range r.Workspace.Repos {
			if rp.Ahead > 0 {
				at := since - (10 * time.Minute).Milliseconds()
				if at >= p.From && at < p.To {
					lane.Commits = append(lane.Commits, workspace.CommitInfo{Repo: rp.RepoID, SHA: "a1b2c3d", Subject: r.Workspace.Title, Time: at})
				}
				break
			}
		}
		if len(lane.Spans) > 0 || len(lane.Commits) > 0 {
			res.Lanes = append(res.Lanes, lane)
		}
	}
	return res
}

// galleryNow is the staged data's clock, and the test models': pinned,
// so two runs draw the same screens (ages and times of day alike).
var galleryNow = time.Date(2026, 12, 9, 13, 57, 0, 0, time.Local)

func before(d time.Duration) int64 { return galleryNow.Add(-d).UnixMilli() }

func sess(id, harness, auth, state string, since time.Duration, summary string) *store.Session {
	s := &store.Session{ID: id, Harness: harness, AuthMode: auth, State: state, StateSince: before(since), LastSummary: summary, Driver: "sulky"}
	switch harness {
	case "claude":
		s.AdapterVersion, s.HarnessVersion, s.Model, s.Mode, s.Effort = "@agentclientprotocol/claude-agent-acp@0.31.0", "2.3.4", "opus", "default", "high"
	case "opencode":
		s.AdapterVersion, s.HarnessVersion, s.Model, s.Mode, s.Effort = "opencode 1.4.2", "1.4.2", "anthropic/claude-sonnet-5-5", "build", "default"
	}
	return s
}

// stagedOptions is what the agent of s offers: Claude's options with
// approvals = "ask" in the shop (guarded), OpenCode's elsewhere.
func stagedOptions(s store.Session, guarded bool) api.SessionOptionsResult {
	vals := func(asks []string, vs ...string) []attention.OptionValue {
		var out []attention.OptionValue
		for _, v := range vs {
			out = append(out, attention.OptionValue{Value: v, Asks: guarded && slices.Contains(asks, v)})
		}
		return out
	}
	v := api.SessionOptionsResult{SessionID: s.ID}
	if s.Harness != "claude" {
		v.Options = []attention.SessionOption{
			{ID: "model", Name: "Model", Kind: attention.OptionModel, Current: s.Model, Values: vals(nil, "anthropic/claude-sonnet-5-5", "anthropic/claude-haiku-5-5")},
			{ID: "effort", Name: "Effort", Kind: attention.OptionEffort, Current: s.Effort, Values: vals(nil, "low", "medium", "high", "default")},
			{ID: "mode", Name: "Mode", Kind: attention.OptionMode, Current: s.Mode, Values: vals(nil, "build", "plan")},
		}
		v.Stops, v.Stop = stagedStops(s.Stop, guarded, "plan", "build", "build", "build"), s.Stop
		return v
	}
	asks := []string{"default", "plan"}
	v.Guarded, v.ApprovalsOff = guarded, guarded && !slices.Contains(asks, s.Mode)
	v.Stops, v.Stop = stagedStops(s.Stop, guarded, "plan", "default", "acceptEdits", "auto"), s.Stop
	v.Options = []attention.SessionOption{
		{ID: "model", Name: "Model", Kind: attention.OptionModel, Current: s.Model, Values: []attention.OptionValue{
			{Value: "default", Name: "Default (recommended)"}, {Value: "opus", Name: "Opus 5.5"}, {Value: "sonnet", Name: "Sonnet 5.5"}, {Value: "haiku", Name: "Haiku 5.5"}}},
		{ID: "mode", Name: "Mode", Kind: attention.OptionMode, Current: s.Mode, Values: vals(asks, "default", "acceptEdits", "plan", "auto", "bypassPermissions")},
		{ID: "effort", Name: "Effort", Kind: attention.OptionEffort, Current: s.Effort, Values: vals(nil, "default", "low", "medium", "high", "xhigh", "max")},
		{ID: "fast", Name: "Fast mode", Kind: attention.OptionOther, Current: "off", Values: vals(nil, "off", "on")},
	}
	return v
}

// stagedStops is the ring as a harness resolves it, with the modes of
// Plan, Ask, Edits and Auto; edits and auto are locked where the project
// asks.
func stagedStops(current string, guarded bool, modes ...string) []attention.Stop {
	var out []attention.Stop
	for i, id := range stopOrder {
		out = append(out, attention.Stop{ID: id, Name: attention.StopNames[id], Mode: modes[i], Available: true,
			Locked: guarded && (id == "edits" || id == "auto"), Current: id == current})
	}
	return out
}

func tr(pairs ...string) []attention.Entry {
	var out []attention.Entry
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, attention.Entry{Seq: int64(len(out) + 1), Kind: pairs[i], Text: pairs[i+1]})
	}
	return out
}

const (
	kP  = attention.KindPrompt
	kM  = attention.KindMessage
	kTh = attention.KindThought
	kT  = attention.KindToolCall
	kPm = attention.KindPermission
	kD  = attention.KindDecision
	kE  = attention.KindError
	kTE = attention.KindTurnEnd
	kS  = attention.KindSystem
)

func repos(project, ws string, names ...string) []store.WorkspaceRepo {
	var out []store.WorkspaceRepo
	for _, n := range names {
		r := store.WorkspaceRepo{RepoID: project + "/" + n, Path: "~/.sulky/ws/" + project + "/" + ws + "/" + n}
		if ws != "main" {
			r.Branch, r.Base, r.IsWorktree = "sulky/"+ws, "main", true
		} else {
			r.Branch, r.IsGit = "main", true
		}
		out = append(out, r)
	}
	return out
}

// subagentDay: shop/main's agent started a subagent, whose write waits for
// approval.
func subagentDay() []projSpec {
	ps := busyDay()
	for pi := range ps {
		for wi := range ps[pi].ws {
			w := &ps[pi].ws[wi]
			if ps[pi].id != "shop" || w.name != "main" {
				continue
			}
			sub := func(e attention.Entry, id, parent string) attention.Entry {
				e.ToolCallID, e.Parent = id, parent
				return e
			}
			w.transcript = []attention.Entry{
				{Seq: 1, Kind: kP, Text: "Find every place that rounds VAT and make them use roundVat()."},
				{Seq: 2, Kind: kM, Text: "I'll have a subagent survey the call sites while I fix the helper."},
				sub(attention.Entry{Seq: 3, Kind: attention.KindSubagent, Text: "Find VAT rounding call sites"}, "task1", ""),
				sub(attention.Entry{Seq: 4, Kind: kT, Text: "Grep \"Math.round\" in src/"}, "g1", "task1"),
				sub(attention.Entry{Seq: 5, Kind: kT, Text: "Read src/cart/tax.ts"}, "r1", "task1"),
				{Seq: 6, Kind: kT, Text: "Edit src/cart/round.ts"},
				sub(attention.Entry{Seq: 7, Kind: kPm, Text: "Write notes/vat-call-sites.md"}, "w1", "task1"),
			}
			if len(w.approvals) > 0 {
				w.approvals[0].Title, w.approvals[0].Detail, w.approvals[0].Subagent = "Write notes/vat-call-sites.md", "notes/vat-call-sites.md", "Find VAT rounding call sites"
			}
		}
	}
	return ps
}

// busyDay is a typical afternoon: three projects, sessions in every state.
func busyDay() []projSpec {
	checkout := repos("shop", "checkout-v2", "site", "api")
	checkout[0].PRNumber, checkout[0].PRState, checkout[0].PRURL = 142, "open", "https://github.com/acme/shop-site/pull/142"
	limited := sess("s4", "claude", "api_key", attention.RateLimited, 25*time.Minute, "rate limited")
	limited.ContextUsed, limited.ContextSize, limited.Cost, limited.CostCurrency = 182000, 200000, 4.37, "USD"
	running := sess("s2", "claude", "subscription", attention.Running, 40*time.Second, "⚙ Edit src/cart/checkout.ts")
	running.ContextUsed, running.ContextSize, running.Cost, running.Title = 34000, 1000000, 0.41, "Checkout step 2 behind a flag"
	limited.LastError = "Rate limit reached for claude-opus-5-5"
	limited.RateLimitResetsAt = galleryNow.Add(23 * time.Minute).Unix()
	limited.PromptQueuedFor = limited.RateLimitResetsAt + 10
	broken := sess("s6", "claude", "subscription", attention.Error, 4*time.Minute, "")
	broken.LastError = "adapter exited with code 1: theme.toml: no such file or directory"
	broken.EndedAt = before(4 * time.Minute)
	handed := sess("s7", "claude", "subscription", attention.External, time.Hour, "handed off to terminal")
	handed.ResumeHint = "cd ~/.sulky/ws/blog/drafts/site && claude --resume 7f3a2c19-5b1e-4d0a-9c3e-2b8f6a1d4e90"
	done := sess("s8", "claude", "subscription", attention.Stopped, 49*time.Hour, "Upgraded the AWS provider to 6.2 and fixed two deprecations.")
	done.EndedAt = before(49 * time.Hour)

	return []projSpec{
		{id: "shop", name: "Shop", ws: []wsSpec{
			{name: "main", kind: "main", port: 20000, repos: repos("shop", "main", "site", "api"),
				sess:      sess("s1", "claude", "subscription", attention.NeedsApproval, 3*time.Minute, "⏸ Run npm test -- --watch=false"),
				approvals: []store.Approval{{ID: "s1:41", SessionID: "s1", Title: "Run npm test -- --watch=false", Detail: "npm test -- --watch=false", ToolKind: "execute"}},
				transcript: tr(
					kP, "The cart total is off by one cent for some EU countries (issue #388). Find out why and fix it, with a test.",
					kTh, "Rounding probably happens per line item. Let me look at the VAT code first.",
					kT, "Read src/cart/tax.ts",
					kT, "Grep \"roundVat\" in src/",
					kM, "Found it: roundVat rounds every line item and then sums them, so a basket with three items at 19 % VAT can drift by a cent. I'll round once on the total and add a test with the basket from the issue.",
					kT, "Edit src/cart/tax.ts",
					kT, "Edit src/cart/tax.test.ts",
					kPm, "Run npm test -- --watch=false",
				)},
			{name: "checkout-v2", kind: "worktree", port: 20010, repos: checkout,
				sess: running,
				transcript: tr(
					kP, "Build step 2 of the new checkout (address and shipping) behind the checkout_v2 flag. Keep the old flow untouched.",
					kM, "I'll add an AddressStep component, a shipping-rate endpoint in api, and wire both behind the flag.",
					kT, "Read src/cart/checkout.ts",
					kT, "Edit api/routes/shipping.go",
					kD, "allow_once: Run go test ./routes/...",
					kT, "Run go test ./routes/...",
					kM, "The shipping endpoint passes its tests. Now the address form.",
					kT, "Edit src/cart/checkout.ts",
				)},
			{name: "search-ui", kind: "worktree", port: 20020, repos: repos("shop", "search-ui", "site"),
				sess: sess("s3", "opencode", "provider", attention.AwaitingInput, 12*time.Minute, "Should I keep the old /search endpoint for the mobile app?"),
				transcript: tr(
					kP, "Replace the search page with the new instant search. Use the existing /api/search2 endpoint.",
					kT, "Read src/search/SearchPage.tsx",
					kT, "Edit src/search/SearchPage.tsx",
					kT, "Edit src/search/useInstantSearch.ts",
					kM, "The new search page is in place and the old one is removed from the router.\n\nOne question before I clean up: the mobile app still calls the old /search endpoint (see mobile/api.ts). Should I keep it, or remove it as well?",
					kTE, "end_turn",
				)},
			{name: "fix-tax", kind: "worktree", port: 20030, repos: repos("shop", "fix-tax", "api"),
				sess: limited,
				transcript: tr(
					kP, "Port the tax table update for 2027 from the spreadsheet in docs/tax-2027.csv.",
					kT, "Read docs/tax-2027.csv",
					kM, "I'll generate the Go table from the CSV.",
					kE, "Rate limit reached for claude-opus-5-5 – resets at 14:20",
				)},
			{name: "old-banner", kind: "worktree", port: 20040, repos: repos("shop", "old-banner", "site")},
		}},
		{id: "blog", name: "Blog", ws: []wsSpec{
			{name: "main", kind: "main", port: 20100, repos: repos("blog", "main", "site"),
				sess: sess("s5", "claude", "subscription", attention.Stalled, 18*time.Minute, "⚙ Run hugo server -D"),
				transcript: tr(
					kP, "Check that all posts from 2025 still build and fix broken shortcodes.",
					kT, "Run hugo --printPathWarnings",
					kM, "Two posts use the removed gist shortcode. I'll replace them and start the dev server to check the pages.",
					kT, "Edit content/posts/2025-03-ssh-certs.md",
					kT, "Run hugo server -D",
				)},
			{name: "redesign", kind: "worktree", port: 20110, repos: repos("blog", "redesign", "site"),
				sess: broken,
				transcript: tr(
					kP, "Switch the blog to the new theme in themes/paper.",
					kT, "Edit hugo.toml",
					kE, "adapter exited with code 1: theme.toml: no such file or directory",
					kS, "harness exited (1)",
				)},
			{name: "drafts", kind: "worktree", port: 20120, repos: repos("blog", "drafts", "site"),
				sess: handed,
				transcript: tr(
					kP, "Draft a post about our move to worktrees, from the notes in drafts/worktrees.md.",
					kM, "Here is a first outline with five sections. Shall I write it out?",
					kTE, "end_turn",
					kS, "handed off to the terminal",
				)},
		}},
		{id: "infra", name: "Infra", ws: []wsSpec{
			{name: "main", kind: "main", port: 20200, repos: repos("infra", "main", "terraform"),
				sess: done,
				transcript: tr(
					kP, "Upgrade the AWS provider to 6.2.",
					kM, "Upgraded the AWS provider to 6.2 and fixed two deprecations.",
					kTE, "end_turn",
					kS, "harness exited (0)",
				)},
			{name: "tf-upgrade", kind: "worktree", state: store.WSSettingUp, port: 20210, repos: repos("infra", "tf-upgrade", "terraform")},
			{name: "vpn-certs", kind: "worktree", state: store.WSError, detail: "setup failed: ./scripts/setup.sh exited with 2", port: 20220, repos: repos("infra", "vpn-certs", "terraform")},
		}},
	}
}

// calmDay has nothing waiting: two sessions at work, one done.
// startFailedDay: the busy day, but vpn-certs' setup went well and its
// first prompt could not start (an unknown harness).
func startFailedDay() []projSpec {
	ps := busyDay()
	for i := range ps {
		for j := range ps[i].ws {
			if w := &ps[i].ws[j]; w.name == "vpn-certs" {
				w.detail = `the agent did not start: unknown harness "codex-beta"`
				w.message = msg.New(msg.StartFailed, "error", `unknown harness "codex-beta"`)
			}
		}
	}
	return ps
}

func calmDay() []projSpec {
	ps := busyDay()
	for pi := range ps {
		var keep []wsSpec
		for _, w := range ps[pi].ws {
			if w.sess != nil && attention.InInbox(w.sess.State) {
				continue
			}
			keep = append(keep, w)
		}
		ps[pi].ws = keep
	}
	return ps
}

// crowded has long names and many projects, for layout edges.
func crowded() []projSpec {
	ps := busyDay()
	for i, n := range []string{"customer-portal-frontend", "data-warehouse-migrations", "marketing-site", "internal-tools", "mobile-app"} {
		id := strings.Split(n, "-")[0] + fmt.Sprint(i)
		ws := "refactor-authentication-middleware-for-sso"
		group := ""
		if i >= 3 { // two groups: one with a name that does not fit
			group = map[int]string{3: "Internal tools", 4: "Internal tools and the mobile work that ships with them every other week"}[i]
		}
		ps = append(ps, projSpec{id: n, name: id, group: group, ws: []wsSpec{
			{name: "main", kind: "main", port: 20300 + i*10, repos: repos(n, "main", "app"),
				sess: sess(fmt.Sprintf("c%d", i), "claude", "subscription", attention.Running, time.Duration(i+1)*time.Minute, "⚙ Edit src/very/deep/nested/directory/structure/with/a/long/file/name.ts")},
			{name: ws, kind: "worktree", port: 20305 + i*10, repos: repos(n, ws, "app"),
				sess: sess(fmt.Sprintf("d%d", i), "opencode", "provider", attention.AwaitingInput, time.Duration(i+2)*time.Hour, "I found three different places where tokens are validated. Which one should be the source of truth?")},
		}})
	}
	return ps
}

func (g *galleryConn) load(ps []projSpec) {
	ps = inLayoutOrder(ps)
	g.transcripts = map[string][]attention.Entry{}
	g.toolOuts = map[string]api.SessionToolOutputResult{}
	g.diffs = map[string][]workspace.RepoDiff{}
	g.terms = map[string][]terminal.Info{}
	g.status = api.StatusResult{Conflicts: map[string][]workspace.Conflict{}}
	g.options = map[string]api.SessionOptionsResult{}
	g.subagents = map[string][]attention.Subagent{}
	g.runs = map[string][]store.Session{}
	g.branches = map[string][]workspace.Branch{}
	g.configs = map[string]api.ProjectConfig{}
	g.noCommits = map[string]bool{}
	g.usage = nil
	g.turns = stagedTurns()
	g.harnesses = stagedHarnesses()
	g.inbox = nil
	g.archived = map[string][]store.Workspace{}
	g.restoredOf = map[string][]store.Workspace{}
	g.dirty = map[string]bool{}
	for _, p := range ps {
		proj := store.Project{ID: p.id, Name: p.name}
		var states []string
		inbox := 0
		// As the daemon lists them: main first, then newest first (the
		// staged order is newest first already).
		notMain := func(w wsSpec) int {
			if w.kind == "main" {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(p.ws, func(a, b wsSpec) int { return cmp.Compare(notMain(a), notMain(b)) })
		for i, w := range p.ws {
			ws := store.Workspace{ID: p.id + "-" + w.name, ProjectID: p.id, Name: w.name, Kind: w.kind, Path: "~/.sulky/ws/" + p.id + "/" + w.name,
				PortBase: w.port, State: store.WSReady, StateDetail: w.detail, Repos: w.repos, CreatedAt: before(time.Duration(i+1) * 24 * time.Hour), Title: w.title}
			if w.kind == "main" {
				ws.Path = "~/git/" + p.id
			}
			if w.age > 0 {
				ws.CreatedAt = before(w.age)
			}
			if w.overlapsWith != "" {
				g.status.Conflicts[ws.Ref()] = []workspace.Conflict{{With: w.overlapsWith, Repo: p.id + "/site", Files: []string{"src/cart.ts"}}}
			}
			if w.state != "" {
				ws.State = w.state
			}
			ws.StateMessage = w.message
			ws.StartPending = w.message != nil && w.message.ID == msg.StartFailed
			if w.startedBy != "" {
				ws.SpawnedBy, ws.SpawnedByWorkspace = "s-"+w.startedBy, w.startedBy
			}
			row := api.BoardRow{BoardRow: store.BoardRow{Project: proj, Workspace: ws, Approvals: w.approvals}}
			if w.sess != nil {
				s := *w.sess
				s.WorkspaceID = ws.ID
				row.Session = &s
				states = append(states, s.State)
				if s.EndedAt == 0 && s.State != attention.External {
					g.options[s.ID] = stagedOptions(s, p.id == "shop")
				}
				g.transcripts[s.ID] = w.transcript
				for call, out := range w.toolOuts {
					g.toolOuts[s.ID+"/"+call] = out
				}
				if w.turns != nil {
					g.turns[s.ID] = w.turns
				}
				if w.beforeFirst {
					if g.beforeFirst == nil {
						g.beforeFirst = map[string]bool{}
					}
					g.beforeFirst[s.ID] = true
				}
				if attention.InInbox(s.State) {
					inbox++
					g.inbox = append(g.inbox, api.InboxEntry{ProjectID: p.id, ProjectName: p.name, Workspace: ws.Ref(), SessionID: s.ID,
						State: s.State, Since: s.StateSince, Harness: s.Harness, Summary: s.LastSummary, LastError: s.LastError, Ended: s.EndedAt != 0, Approvals: w.approvals})
				}
			}
			if ws.State == store.WSError {
				g.inbox = append(g.inbox, api.InboxEntry{ProjectID: p.id, ProjectName: p.name, Workspace: ws.Ref(), State: attention.SetupFailed, Since: before(5 * time.Minute), LastError: ws.StateDetail, LastErrorMessage: ws.StateMessage})
			}
			if w.proposal != nil {
				e := api.InboxEntry{ID: "proposal:" + ws.ID, ProjectID: p.id, ProjectName: p.name, Workspace: ws.Ref(), Since: before(6 * time.Minute), Review: w.proposal}
				if row.Session != nil {
					e.SessionID, e.State, e.Harness = row.Session.ID, row.Session.State, row.Session.Harness
				}
				if w.proposalErr != nil {
					e.LastError, e.LastErrorMessage = "push rejected in "+w.proposalErr.Args["repo"]+": origin/"+w.proposalErr.Args["branch"]+" has 2 commits that are not here – the branch was rebased or amended after it was pushed", w.proposalErr
				}
				g.inbox = append(g.inbox, e)
			}
			for i, r := range w.wsProposals {
				e := api.InboxEntry{ID: "wsproposal:" + r.Proposal, ProjectID: p.id, ProjectName: p.name, Workspace: ws.Ref(), Since: before(time.Duration(3+i) * time.Minute), Review: &w.wsProposals[i]}
				if row.Session != nil {
					e.SessionID, e.State, e.Harness = row.Session.ID, row.Session.State, row.Session.Harness
				}
				g.inbox = append(g.inbox, e)
			}
			g.status.Rows = append(g.status.Rows, row)
			g.diffs[ws.Ref()] = stagedDiff(ws)
			if w.diff != nil {
				g.diffs[ws.Ref()] = w.diff
			}
		}
		counts := map[string]int{}
		for _, st := range states {
			counts[st]++
		}
		g.status.Projects = append(g.status.Projects, api.ProjectSummary{ID: p.id, Name: p.name, State: attention.Rollup(states), Label: attention.CountLabel(states), Counts: counts, Inbox: inbox, Group: p.group})
	}
	// Most urgent first, as the daemon orders the inbox.
	attention.SortInbox(g.inbox)
	g.status.Conflicts["shop/checkout-v2"] = []workspace.Conflict{{With: "shop/search-ui", Repo: "shop/site", Files: []string{"src/cart.ts", "src/search/index.ts"}}}
	g.status.Conflicts["shop/search-ui"] = []workspace.Conflict{{With: "shop/checkout-v2", Repo: "shop/site", Files: []string{"src/cart.ts", "src/search/index.ts"}}}
	exit0, exit2 := 0, 2
	g.terms["shop/checkout-v2"] = []terminal.Info{
		{Name: "setup", ExitCode: &exit0},
		{Name: "run", Running: true},
		{Name: "shell", Running: true},
	}
	g.terms["infra/vpn-certs"] = []terminal.Info{{ID: "infra-vpn-certs:setup", Name: "setup", ExitCode: &exit2, EndedAt: before(2 * time.Hour)}}
	for i := range g.status.Rows {
		g.status.Rows[i].Terminals = g.terms[g.status.Rows[i].Workspace.Ref()]
	}
	g.outputs = map[string]string{"infra-vpn-certs:setup": "\x1b[1m==> checking tools\x1b[0m\r\nterraform 1.9.8\r\naws-vault 7.2.0\r\n==> fetching the VPN CA from the vault\r\nError: secret/vpn/ca: permission denied (token expired?)\r\nhint: run `vault login -method=oidc` and try again\r\n"}
}

// withTurns is workspace.diff's provenance for a staged patch: its hunks
// in order, each written by the turns of the given session that ended at
// the given seqs.
func withTurns(patch, session string, turns ...[]int64) []workspace.Hunk {
	hs := workspace.ParseHunks(patch)
	for i := range hs {
		if i < len(turns) {
			hs[i].Turns = turns[i]
			for _, seq := range turns[i] {
				hs[i].TurnRefs = append(hs[i].TurnRefs, workspace.TurnRef{Seq: seq, Session: session})
			}
		}
	}
	return hs
}

// stagedTurns are session.context_history's turns: checkout-v2's three
// (the diff's turn numbers), and a turn of “Tidy the invoice module” whose
// snapshot holds the other direct workspace's edits too.
func stagedTurns() map[string][]store.Turn {
	return map[string][]store.Turn{
		"s2": {{Seq: 10, Files: 1}, {Seq: 20, Files: 1}, {Seq: 30, Files: 2}},
		"d2": {{Seq: 6, Files: 2, Shared: true}},
	}
}

func stagedDiff(ws store.Workspace) []workspace.RepoDiff {
	var out []workspace.RepoDiff
	for _, r := range ws.Repos {
		d := workspace.RepoDiff{Repo: r.RepoID, Path: r.Path, Branch: r.Branch, Base: "main", MergeBase: "4be1c0d"}
		switch ws.Ref() + "|" + r.RepoID {
		case "shop/checkout-v2|shop/site":
			d.Files = []string{"src/cart/checkout.ts", "src/cart/AddressStep.tsx", "src/flags.ts"}
			d.Stat = " src/cart/AddressStep.tsx | 48 ++++++++++++\n src/cart/checkout.ts     | 21 +++--\n src/flags.ts             |  1 +\n 3 files changed, 64 insertions(+), 6 deletions(-)\n"
			d.Patch = checkoutPatch
			d.Numstat = []workspace.FileStat{{Path: "src/cart/checkout.ts", Added: 15, Deleted: 6}, {Path: "src/cart/AddressStep.tsx", Added: 48}, {Path: "src/flags.ts", Added: 1}}
			d.Ahead, d.BehindOrigin = 2, 1
			d.Hunks = withTurns(d.Patch, "s2", []int64{20}, []int64{20, 30}, []int64{30}, []int64{10})
		case "shop/checkout-v2|shop/api":
			d.Files = []string{"routes/shipping.go", "routes/shipping_test.go"}
			d.Stat = " routes/shipping.go      | 37 ++++++++++\n routes/shipping_test.go | 29 ++++++++\n 2 files changed, 66 insertions(+)\n"
			d.Patch = shippingPatch
			d.Numstat = []workspace.FileStat{{Path: "routes/shipping.go", Added: 37}, {Path: "routes/shipping_test.go", Added: 29}}
			d.Hunks = withTurns(d.Patch, "s0", []int64{10}) // an earlier run of the workspace: its seq 10 is not s2's
		case "shop/main|shop/site":
			d.Files = []string{"src/cart/tax.ts", "src/cart/tax.test.ts"}
			d.Stat = " src/cart/tax.test.ts | 14 ++++++++++\n src/cart/tax.ts      |  9 +++---\n 2 files changed, 20 insertions(+), 3 deletions(-)\n"
			d.Numstat = []workspace.FileStat{{Path: "src/cart/tax.ts", Added: 6, Deleted: 3}, {Path: "src/cart/tax.test.ts", Added: 14}}
		case "shop/search-ui|shop/site":
			d.Files = []string{"src/search/SearchPage.tsx", "src/search/useInstantSearch.ts", "src/search/index.ts", "src/cart.ts"}
			d.Untracked = []string{"src/search/useInstantSearch.ts"}
			d.Stat = " src/cart.ts               |  2 +-\n src/search/SearchPage.tsx | 88 +++++++++-----------\n src/search/index.ts       |  4 +-\n 3 files changed, 41 insertions(+), 53 deletions(-)\n?? src/search/useInstantSearch.ts\n"
			d.Numstat = []workspace.FileStat{{Path: "src/cart.ts", Added: 1, Deleted: 1}, {Path: "src/search/SearchPage.tsx", Added: 37, Deleted: 51}, {Path: "src/search/index.ts", Added: 3, Deleted: 1}, {Path: "src/search/useInstantSearch.ts", Added: 22}}
			d.Behind = 3
		}
		out = append(out, d)
	}
	return out
}

const checkoutPatch = `diff --git a/src/cart/checkout.ts b/src/cart/checkout.ts
index 3f2a1c4..9b7e0d2 100644
--- a/src/cart/checkout.ts
+++ b/src/cart/checkout.ts
@@ -1,9 +1,12 @@
 import { Cart } from "./cart";
 import { PaymentStep } from "./PaymentStep";
+import { AddressStep } from "./AddressStep";
+import { flags } from "../flags";

 export function steps(cart: Cart) {
-  return [new PaymentStep(cart)];
+  if (!flags.checkout_v2) {
+    return [new PaymentStep(cart)];
+  }
+  return [new AddressStep(cart), new PaymentStep(cart)];
 }
@@ -24,7 +27,10 @@ export async function submit(cart: Cart) {
   const order = await api.post("/orders", cart.toOrder());
-  return order.id;
+  if (flags.checkout_v2) {
+    await api.post("/orders/" + order.id + "/shipping", cart.shipping);
+  }
+  return order.id;
 }
diff --git a/src/cart/AddressStep.tsx b/src/cart/AddressStep.tsx
new file mode 100644
index 0000000..1d4c2b7
--- /dev/null
+++ b/src/cart/AddressStep.tsx
@@ -0,0 +1,48 @@
+import { useState } from "react";
+import { Cart, Address } from "./cart";
+
+export function AddressStep({ cart, onNext }: { cart: Cart; onNext: () => void }) {
+  const [address, setAddress] = useState<Address>(cart.address ?? emptyAddress());
+  const [rates, setRates] = useState<ShippingRate[]>([]);
+
+  async function loadRates(a: Address) {
+    const res = await fetch("/api/shipping/rates?country=" + a.country);
+    setRates(await res.json());
+  }
+
+  return (
+    <form onSubmit={(e) => { e.preventDefault(); cart.address = address; onNext(); }}>
+      <AddressFields value={address} onChange={(a) => { setAddress(a); loadRates(a); }} />
+      <RatePicker rates={rates} value={cart.shipping} onChange={(r) => (cart.shipping = r)} />
+      <button type="submit">Continue to payment</button>
+    </form>
+  );
+}
diff --git a/src/flags.ts b/src/flags.ts
index 77d0a3e..c1f9b52 100644
--- a/src/flags.ts
+++ b/src/flags.ts
@@ -3,4 +3,5 @@ export const flags = {
   newHeader: true,
   instantSearch: false,
+  checkout_v2: process.env.CHECKOUT_V2 === "1",
 };
`

const shippingPatch = `diff --git a/routes/shipping.go b/routes/shipping.go
new file mode 100644
index 0000000..5e2f8a1
--- /dev/null
+++ b/routes/shipping.go
@@ -0,0 +1,37 @@
+package routes
+
+// Rates returns the shipping rates for a destination country.
+func (s *Server) Rates(w http.ResponseWriter, r *http.Request) {
+	country := r.URL.Query().Get("country")
+	if len(country) != 2 {
+		http.Error(w, "country must be an ISO 3166 code", http.StatusBadRequest)
+		return
+	}
+	rates, err := s.carriers.Rates(r.Context(), country)
+	if err != nil {
+		http.Error(w, err.Error(), http.StatusBadGateway)
+		return
+	}
+	writeJSON(w, rates)
+}
`

// ---- scenes ----

type scene struct {
	id, group, title string
	cols, rows       int
	light            bool
	data             func() []projSpec // nil: busyDay
	concept          bool              // include workspace details (earlier runs, subagents, terminals, branches, plan windows)
	archive          bool              // with archived workspaces (boards 925 and 926)
	offline          bool
	noCommits        bool // shop's repo has no commit yet (board 909)
	noColor          bool
	setup            func(t *testing.T, m *Model)
	after            func() []projSpec // the data after setup (an answered session runs again)
}

// profile is the colour profile the scene renders in.
func (sc scene) profile() colorprofile.Profile {
	if sc.noColor {
		return colorprofile.ASCII
	}
	return colorprofile.TrueColor
}

func pick(m *Model, section, ref string) {
	for i, it := range m.items {
		if (it.section == section || (section == "inbox" && it.section == "review")) && it.ref == ref && !it.header {
			m.sel = i
			return
		}
	}
}

// contextOf selects the waiting search-ui session and gives it a context
// fill (and, when compactedAt is not 0, a compaction at that unix ms).
func contextOf(t *testing.T, m *Model, used, size, compactedAt int64) {
	t.Helper()
	pick(m, "inbox", "shop/search-ui")
	it, ok := m.selected()
	if !ok || it.session == nil {
		t.Fatal("no session on shop/search-ui")
	}
	it.session.ContextUsed, it.session.ContextSize, it.session.CompactedAt = used, size, compactedAt
}

// pickEntry selects an inbox entry (Needs you or Review) by its id (a workspace can list a
// session and a proposal).
func pickEntry(m *Model, id string) {
	for i, it := range m.items {
		if (it.section == "inbox" || it.section == "review") && it.entryID == id {
			m.sel = i
			return
		}
	}
}

// pickHeader selects a project's line in Projects.
func pickHeader(m *Model, project string) {
	for i, it := range m.items {
		if it.header && it.projectID == project {
			m.sel = i
			return
		}
	}
}

// formSettle runs the preview N asks for after typing (a timer the tests
// never wait out).
func formSettle(t *testing.T, m *Model) {
	t.Helper()
	drive(t, m, m.formPreview(), 0)
}

// openBoard shows the Board narrowed to project, ref's pane focused.
func openBoard(m *Model, project, ref string) {
	m.view, m.scope, m.boardSel = viewBoard, project, 0
	for i, it := range m.boardItems() {
		if it.ref == ref {
			m.boardSel = i
		}
	}
}

// changed returns busyDay with one workspace changed by fn.
func changed(ref string, fn func(w *wsSpec)) func() []projSpec {
	return func() []projSpec {
		ps := busyDay()
		for pi := range ps {
			for wi := range ps[pi].ws {
				if ps[pi].id+"/"+ps[pi].ws[wi].name == ref {
					fn(&ps[pi].ws[wi])
				}
			}
		}
		return ps
	}
}

// fixTaxRuns: you sent the rate-limited session its prompt again and it runs.
var fixTaxRuns = changed("shop/fix-tax", func(w *wsSpec) {
	s := *w.sess
	s.State, s.StateSince, s.LastError, s.LastSummary = attention.Running, before(2*time.Second), "", "⚙ Read docs/tax-2027.csv"
	w.sess = &s
	w.transcript = append(w.transcript, tr(kP, "The limit is reset, go on.", kT, "Read docs/tax-2027.csv")...)
})

// mainApproved: you allowed the test run and the session goes on.
var mainApproved = changed("shop/main", func(w *wsSpec) {
	s := *w.sess
	s.State, s.StateSince, s.LastSummary = attention.Running, before(time.Second), "⚙ Run npm test -- --watch=false"
	w.sess, w.approvals = &s, nil
	w.transcript = append(w.transcript, tr(kD, "allow_once: Run npm test -- --watch=false", kT, "Run npm test -- --watch=false")...)
})

// checkoutAuto: you switched shop/checkout-v2 to auto mode, confirmed.
var checkoutAuto = changed("shop/checkout-v2", func(w *wsSpec) {
	s := *w.sess
	s.Mode = "auto"
	w.sess = &s
})

// checkoutProposes: shop/checkout-v2's agent committed and proposes a
// draft pull request; its session waits in the Ask stop.
var checkoutProposes = changed("shop/checkout-v2", func(w *wsSpec) {
	s := *w.sess
	s.State, s.StateSince, s.LastSummary, s.Stop = attention.AwaitingInput, before(6*time.Minute), "Proposed a draft pull request: Checkout step 2 behind a flag", "ask"
	w.sess = &s
	w.proposal = &api.InboxReview{Kind: api.ReviewPRProposed, Title: "Checkout step 2: address and shipping behind checkout_v2", Draft: true,
		Body: "Adds the address step and a shipping-rate endpoint, both behind the checkout_v2 flag; the old flow stays the default.\n\n- AddressStep component with rate picker\n- GET /api/shipping/rates\n- tests for the endpoint"}
	es := tr(kT, "sulky: commit", kT, "sulky: pull_request", kM, "Proposed a draft pull request: Checkout step 2 behind a flag", kTE, "end_turn")
	es[0].ToolStatus, es[0].Sulky = "completed", &attention.SulkyCall{Tool: attention.ToolCommit,
		Input: &attention.SulkyInput{Message: "Add the address step behind checkout_v2"}, Result: "shop: committed 4be1c09 (5 files)"}
	es[1].ToolStatus, es[1].Sulky = "completed", &attention.SulkyCall{Tool: attention.ToolPullRequest,
		Input:  &attention.SulkyInput{Title: "Checkout step 2: address and shipping behind checkout_v2", Draft: true},
		Result: `Proposed the pull request "Checkout step 2: address and shipping behind checkout_v2" for shop/checkout-v2.`}
	w.transcript = append(w.transcript, es...)
})

// checkoutRejected: its pull request failed to open because origin refused
// the push; sent: the person has already sent the reason to the agent.
func checkoutRejected(sent bool) func() []projSpec {
	return func() []projSpec {
		ps := checkoutProposes()
		for pi := range ps {
			for wi := range ps[pi].ws {
				w := &ps[pi].ws[wi]
				if w.proposal == nil {
					continue
				}
				w.proposalErr = msg.New(msg.PushRejected, "repo", "shop/web", "branch", "sulky/checkout-v2", "commits", "2", "cause", "rewritten")
				if sent {
					r := *w.proposal
					r.SentBackAt = galleryNow.Add(-2 * time.Minute).Unix()
					w.proposal = &r
				}
			}
		}
		return ps
	}
}

// stopsDay: sessions outside the Ask stop name theirs in the rows.
var stopsDay = func() []projSpec {
	ps := busyDay()
	for pi := range ps {
		for wi := range ps[pi].ws {
			w := &ps[pi].ws[wi]
			if w.sess == nil {
				continue
			}
			s := *w.sess
			s.Stop = map[string]string{"shop/checkout-v2": "edits", "shop/search-ui": "plan", "blog/main": "auto"}[ps[pi].id+"/"+w.name]
			if s.Stop == "" && s.Harness == "claude" {
				s.Stop = "ask"
			}
			w.sess = &s
		}
	}
	return ps
}

func altEnter(t *testing.T, m *Model) {
	_, cmd := m.Update(kp("alt+enter"))
	drive(t, m, cmd, 0)
}

const longAnswer = "Keep it for now, but mark it deprecated: add a comment that points to the new endpoint, and a TODO with the mobile release (4.12) that removes it."

func multiLineAnswer(t *testing.T, m *Model) {
	pick(m, "inbox", "shop/search-ui")
	key(t, m, "p")
	typeText(m, longAnswer)
	altEnter(t, m)
	altEnter(t, m)
	typeText(m, "Then run the search tests.")
}

var scenes = []scene{
	{id: "overview", group: "Overview", title: "A busy afternoon", cols: 140, rows: 40},
	{id: "overview-light", group: "Overview", title: "A busy afternoon, light theme", cols: 140, rows: 40, light: true},
	{id: "overview-waiting", group: "Overview", title: "A session asks a question", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/search-ui") }},
	{id: "overview-running", group: "Overview", title: "A running session with a pull request and a conflict", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2") }},
	{id: "overview-limit", group: "Overview", title: "Rate limited on an API key", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/fix-tax") }},
	{id: "overview-error", group: "Overview", title: "A session that crashed", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "blog/redesign") }},
	{id: "overview-external", group: "Overview", title: "Handed off to the terminal", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "blog/drafts") }},
	{id: "overview-ws-error", group: "Overview", title: "A workspace whose setup failed: the end of its output, u runs it again", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "infra/vpn-certs") }},
	{id: "overview-start-failed", group: "Overview", title: "A first prompt the daemon could not start: u starts it again", cols: 140, rows: 40, data: startFailedDay,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "infra/vpn-certs") }},
	{id: "overview-answered", group: "Overview", title: "After you answer: the selection stays with the workspace", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/fix-tax") }, after: fixTaxRuns},
	{id: "overview-calm", group: "Overview", title: "Nothing waits", cols: 140, rows: 40, data: calmDay},
	{id: "overview-subagent", group: "Overview", title: "A subagent's work hangs under it; its approval says so", cols: 140, rows: 40, data: subagentDay,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/main") }},
	{id: "overview-80", group: "Sizes", title: "80 × 24: the list alone", cols: 80, rows: 24},
	{id: "overview-wide", group: "Sizes", title: "200 × 50", cols: 200, rows: 50},
	{id: "overview-crowded", group: "Sizes", title: "Eight projects and long names, 120 × 36", cols: 120, rows: 36, data: crowded,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "customer-portal-frontend/refactor-authentication-middleware-for-sso")
		}},
	{id: "overview-nocolor", group: "Sizes", title: "NO_COLOR: a > marks the selection", cols: 120, rows: 30, noColor: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2") }},
	{id: "first-start", group: "Empty and offline", title: "First start, no projects", cols: 120, rows: 30, data: func() []projSpec { return nil }},
	{id: "offline", group: "Empty and offline", title: "Daemon not reachable", cols: 120, rows: 30, offline: true},
	{id: "detail-shop", group: "Board", title: "enter in the Inbox narrows to shop: its Board, the panes by urgency under the view line (boards 904, T1)", cols: 160, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/round-tax") }},
	{id: "board-all", group: "Board", title: "esc, or [ from shop: every project – the most urgent workspaces of all projects, each chip line starting with its project (board T1)", cols: 160, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { key(t, m, "2") }},
	{id: "board-90", group: "Board", title: "Below 100 columns line 1 shows only the views' keys, the shown one bold (board T0)", cols: 90, rows: 24, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { openBoard(m, "blog", "blog/rss-dates") }},
	{id: "detail-clean-up", group: "Board", title: "w on a landed workspace: the dry run, then archive it and delete its branch (boards 904 and 925)", cols: 160, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/coupon-api"); key(t, m, "w") }},
	{id: "detail-busy", group: "Board", title: "Four sessions side by side", cols: 160, rows: 46,
		setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/checkout-v2") }},
	{id: "detail-blog", group: "Board", title: "Three sessions, 120 × 36", cols: 120, rows: 36,
		setup: func(t *testing.T, m *Model) { openBoard(m, "blog", "blog/redesign") }},
	{id: "detail-80", group: "Board", title: "Four sessions at 80 × 24", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/main") }},
	{id: "git-shop", group: "Git", title: "3 on shop: every branch with its pull request, overlaps first; the forge and the next check under it (boards 922, T2)", cols: 160, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "enter", "3") }},
	{id: "git-all", group: "Git", title: "3 across every project: a section per project (board T2)", cols: 160, rows: 40, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { key(t, m, "3") }},
	{id: "git-100", group: "Git", title: "Git at 100 columns: Repo and Behind go, the pull request shortens (board T2)", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "enter", "3") }},
	{id: "activity-shop", group: "Activity", title: "4 on shop: a lane per workspace over the last 4 hours, the selected event's trail below (boards 924, T3)", cols: 160, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "enter", "4") }},
	{id: "activity-all", group: "Activity", title: "4 across every project, t: today (board T3)", cols: 160, rows: 40, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { key(t, m, "4", "t") }},
	{id: "diff", group: "Diff", title: "d, then T: the branch against main on the turn rail; each hunk names the turn that wrote it", cols: 120, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "d", "T") }},
	{id: "diff-run", group: "Diff", title: "d: all turns of the agent's run, a repo it did not touch has no changes", cols: 120, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "d") }},
	{id: "diff-scrolled", group: "Diff", title: "] twice: the second file, marked in the list", cols: 120, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "d", "T", "]", "]") }},
	{id: "diff-80", group: "Diff", title: "80 × 24: no file list, the title says where you are", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/checkout-v2")
			key(t, m, "d", "T", "]", "]", "]", "]")
		}},
	{id: "options", group: "Session options", title: "m: model, mode and effort of a running session", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "m", "j") }},
	{id: "options-off", group: "Session options", title: "A mode that turns approvals off (approvals = \"ask\")", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "m", "j", "l", "l", "l") }},
	{id: "options-confirm", group: "Session options", title: "enter: confirm before approvals go off", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/checkout-v2")
			key(t, m, "m", "j", "l", "l", "l", "enter")
		}},
	{id: "options-80", group: "Session options", title: "The options at 80 × 24", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "m", "j", "l", "l", "l") }},
	{id: "options-header", group: "Session options", title: "Approvals off: the header says so", cols: 140, rows: 40, data: checkoutAuto,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2") }},
	{id: "help", group: "Help", title: "? over the view it came from, which stays behind it, dimmed (board 906); one column at 120", cols: 120, rows: 36,
		setup: func(t *testing.T, m *Model) { key(t, m, "?") }},
	{id: "help-160", group: "Help", title: "160 × 45: two columns in the frame, the view's own keys first", cols: 160, rows: 45, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "?") }},
	{id: "help-100", group: "Help", title: "100 × 30: one column that scrolls; the footer says where and how it closes", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "?") }},
	{id: "help-diff", group: "Help", title: "? in the diff: its keys first, the diff behind", cols: 120, rows: 36,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "d", "?") }},
	{id: "help-terminals", group: "Help", title: "? in the terminals: their keys first", cols: 120, rows: 36, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "t", "?") }},
	{id: "help-80", group: "Help", title: "Help at 80 × 24: the narrowest frame", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) { key(t, m, "?") }},
	{id: "help-80-end", group: "Help", title: "G: the end of help at 80 × 24", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) { key(t, m, "?", "G") }},
	{id: "help-78", group: "Help", title: "Below 80 columns help takes the screen, as before", cols: 78, rows: 16,
		setup: func(t *testing.T, m *Model) { key(t, m, "?") }},
	{id: "help-wide", group: "Help", title: "200 × 50: the frame stays two columns wide, centred", cols: 200, rows: 50,
		setup: func(t *testing.T, m *Model) { key(t, m, "?") }},
	{id: "input-prompt", group: "Input", title: "p: answer a waiting session (alt+enter starts a new line)", cols: 140, rows: 40, setup: multiLineAnswer},
	{id: "input-80", group: "Input", title: "The composer at 80 × 24", cols: 80, rows: 24, setup: multiLineAnswer},
	{id: "input-new", group: "New workspace", title: "N: a new branch from main; the prompt names it (board 907)", cols: 100, rows: 17, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N")
			typeText(m, "Round the tax per order, not per line item. Fix the callers and run the tests.")
			formSettle(t, m)
		}},
	{id: "input-new-empty", group: "New workspace", title: "N with nothing typed: enter creates it at once, the folder is a word, the first prompt renames the branch (board 907)", cols: 100, rows: 17, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N")
			formSettle(t, m)
		}},
	{id: "input-new-name", group: "New workspace", title: "ctrl+r: the branch's name is a field; empty follows the prompt (board 907)", cols: 100, rows: 17, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N")
			typeText(m, "Round the tax per order, not per line item. Fix the callers and run the tests.")
			key(t, m, "ctrl+r")
			typeText(m, "Tax per order")
			formSettle(t, m)
		}},
	{id: "input-new-name-taken", group: "New workspace", title: "A name an active workspace holds: tab takes the free one, enter waits", cols: 100, rows: 17, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N")
			typeText(m, "Round the tax per order, not per line item. Fix the callers and run the tests.")
			key(t, m, "ctrl+r")
			typeText(m, "round-tax")
			formSettle(t, m)
		}},
	{id: "input-new-place", group: "New workspace", title: "tab: an existing branch, newest first, filtered", cols: 100, rows: 18, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N", "tab", "down")
		}},
	{id: "input-new-goes", group: "New workspace", title: "A branch open in another workspace: enter goes there", cols: 100, rows: 18, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N", "tab", "enter")
			typeText(m, "Look at the rounding again, the cart total is still off.")
			formSettle(t, m)
		}},
	{id: "input-new-direct", group: "New workspace", title: "Direct in the project folder, while another workspace works there", cols: 100, rows: 17, data: directDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/main")
			key(t, m, "N", "tab", "tab")
			typeText(m, "Split the invoice helpers into their own module, keep the exports.")
			formSettle(t, m)
		}},
	{id: "input-new-nocommits", group: "New workspace", title: "N in a repo without commits: direct, and why (board 909)", cols: 100, rows: 13, data: conceptDay, concept: true, noCommits: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N")
			typeText(m, "Add a README and a first page.")
			formSettle(t, m)
		}},
	{id: "input-new-nocommits-tab", group: "New workspace", title: "tab keeps direct and says why, dim (board 909)", cols: 100, rows: 14, data: conceptDay, concept: true, noCommits: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "N", "tab")
			typeText(m, "Add a README and a first page.")
			formSettle(t, m)
		}},
	{id: "input-attach", group: "Input", title: "ctrl+o: a file for the prompt (an image, a spec)", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/search-ui")
			key(t, m, "p")
			typeText(m, "The mockup shows the result list below the filters; match it.")
			mock := filepath.Join(t.TempDir(), "search-mockup.png") // exists, so no "not found here"
			os.WriteFile(mock, []byte("png"), 0o644)
			m.attachments = []string{mock}
			m.Update(kp("ctrl+o"))
			typeText(m, "docs/search-spec.md")
		}},
	{id: "input-slash", group: "Input", title: "/ suggests the agent's commands and skills, tab completes", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/checkout-v2")
			key(t, m, "p")
			typeText(m, "/co")
		}},
	{id: "input-context", group: "Input", title: "p: the composer's first line names the session's context (always, not only from 60 %)", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { contextOf(t, m, 122000, 200000, 0); key(t, m, "p") }},
	{id: "input-context-full", group: "Input", title: "From 90 % the composer says the next turn may compact", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { contextOf(t, m, 186000, 200000, 0); key(t, m, "p") }},
	{id: "input-context-compacted", group: "Input", title: "After a compaction the composer says when, once", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			contextOf(t, m, 42000, 200000, galleryNow.Add(-4*time.Minute).UnixMilli())
			key(t, m, "p")
		}},
	{id: "input-context-80", group: "Input", title: "At 80 columns the rule shrinks first, then the context goes", cols: 80, rows: 24,
		setup: func(t *testing.T, m *Model) { contextOf(t, m, 122000, 200000, 0); key(t, m, "p") }},
	{id: "footer-compact", group: "Agent", title: "Z compact in the footer: the agent idles and offers /compact", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { contextOf(t, m, 122000, 200000, 0) }},
	{id: "input-commit", group: "Input", title: "C: commit message", cols: 160, rows: 46,
		setup: func(t *testing.T, m *Model) {
			openBoard(m, "shop", "shop/checkout-v2")
			key(t, m, "C")
			typeText(m, "Add checkout step 2 (address, shipping) behind checkout_v2")
			altEnter(t, m)
			altEnter(t, m)
			typeText(m, "The old flow stays the default until the flag is on.")
		}},
	{id: "confirm-pr", group: "Input", title: "P: confirm push and pull requests", cols: 160, rows: 46,
		setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/checkout-v2"); key(t, m, "P") }},
	{id: "proposal", group: "Agent proposals", title: "The agent proposes a pull request: P opens it as proposed, x declines", cols: 140, rows: 40, data: checkoutProposes,
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2") }},
	{id: "proposal-open", group: "Agent proposals", title: "P: open it with the agent's title, text and draft flag", cols: 140, rows: 40, data: checkoutProposes,
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2"); key(t, m, "P") }},
	{id: "proposal-opening", group: "Agent proposals", title: "y: the status line says it is opening the pull request until the answer comes", cols: 140, rows: 40, data: checkoutProposes,
		setup: func(t *testing.T, m *Model) {
			pickEntry(m, "proposal:shop-checkout-v2")
			key(t, m, "P")
			m.Update(kp("y")) // the request is left unanswered
		}},
	{id: "proposal-decline", group: "Agent proposals", title: "x: decline, with a reason the agent gets after its turn", cols: 140, rows: 40, data: checkoutProposes,
		setup: func(t *testing.T, m *Model) {
			pickEntry(m, "proposal:shop-checkout-v2")
			key(t, m, "x")
			typeText(m, "split the endpoint into its own pull request")
		}},
	{id: "proposal-rejected", group: "Agent proposals", title: "A rejected push: the reason in the pane, b sends it to the agent", cols: 140, rows: 40, data: checkoutRejected(false),
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2") }},
	{id: "proposal-rejected-80", group: "Agent proposals", title: "A rejected push at 80 × 24: the row says so", cols: 80, rows: 24, data: checkoutRejected(false),
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2") }},
	{id: "proposal-sent-back", group: "Agent proposals", title: "After b: the block says it was sent, the footer loses b", cols: 140, rows: 40, data: checkoutRejected(true),
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2") }},
	{id: "proposal-80", group: "Agent proposals", title: "A proposal at 80 × 24", cols: 80, rows: 24, data: checkoutProposes,
		setup: func(t *testing.T, m *Model) { pickEntry(m, "proposal:shop-checkout-v2") }},
	{id: "stops-rows", group: "Stops", title: "Rows name a stop other than Ask; Edits and Auto stand out", cols: 140, rows: 40, data: stopsDay,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2") }},
	{id: "stops-confirm", group: "Stops", title: "shift+tab from Ask to Edits where the project asks: confirm first", cols: 140, rows: 40, data: stopsDay,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/main"); key(t, m, "shift+tab") }},
	{id: "stops-switched", group: "Stops", title: "shift+tab from Plan: Ask, no confirmation needed", cols: 140, rows: 40, data: stopsDay,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/search-ui"); key(t, m, "shift+tab") }},
	{id: "flash-ok", group: "Messages", title: "After an approval", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/main"); key(t, m, "a") }, after: mainApproved},
	{id: "flash-later", group: "Messages", title: "5 seconds later the footer shows the keys again", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/main")
			key(t, m, "a")
			m.Update(flashExpireMsg{m.flashAt})
		}, after: mainApproved},
	{id: "flash-err", group: "Messages", title: "An action that does not apply", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/checkout-v2")
			key(t, m, "R")
		}},
	{id: "input-idle", group: "Input", title: "p on an idle workspace starts the agent; @opencode picks another", cols: 140, rows: 40,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/old-banner")
			key(t, m, "p")
			typeText(m, "@opencode Remove the summer banner and its feature flag")
		}},
	{id: "overview-tree", group: "Concept", title: "Needs you and Projects, every project open (board 901)", cols: 160, rows: 45, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	{id: "overview-collapsed", group: "Concept", title: "space folds blog and infra to their rollup line (board 901)", cols: 160, rows: 45, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pickHeader(m, "blog")
			key(t, m, "space")
			pickHeader(m, "infra")
			key(t, m, "space")
			pick(m, "inbox", "shop/round-tax")
		}},
	{id: "trail", group: "Concept", title: "The pane at 110 cells: chip line, step trail, subagents, earlier runs (board 902)", cols: 200, rows: 40, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	{id: "trail-fork", group: "Concept", title: "A fork: its divider names the run it came from, which is not shown twice; a new process in a run draws none", cols: 200, rows: 40, data: forkDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	{id: "footer-usage", group: "Concept", title: "The plan windows at the footer's right", cols: 140, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-tax") }},
	{id: "footer-usage-three", group: "Concept", title: "Three accounts in a fixed order, Antigravity with only its week", cols: 200, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { withAntigravity(m); pick(m, "board", "shop/cart-tax") }},
	{id: "footer-usage-three-weeks", group: "Concept", title: "Short of room the weeks go, but not Antigravity's: it binds", cols: 170, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { withAntigravity(m); pick(m, "board", "shop/cart-tax") }},
	{id: "footer-usage-three-narrow", group: "Concept", title: "Shorter still, the account with the most reserve goes", cols: 150, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { withAntigravity(m); pick(m, "board", "shop/cart-tax") }},
	{id: "terminals", group: "Concept", title: "t: the workspace's terminals (board 910)", cols: 100, rows: 12, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "t", "j") }},
	{id: "terminals-rename", group: "Concept", title: "e renames in place; the daemon keeps the name", cols: 100, rows: 12, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "t", "j", "j", "j", "e") }},
	{id: "terminals-new", group: "Concept", title: "n opens a terminal with a command (nothing: a shell)", cols: 100, rows: 14, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "board", "shop/round-tax")
			key(t, m, "t", "j", "n")
			typeText(m, "npm run storybook")
		}},
	{id: "terminals-stop", group: "Concept", title: "x on a running one asks first", cols: 100, rows: 13, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "t", "j", "x") }},
	{id: "subagents", group: "Concept", title: "v: the subagent list over the pane, newest first (board 915)", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v") }},
	{id: "subagent-focus", group: "Concept", title: "↩: one subagent – its task, its trail, its report", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v", "j", "enter") }},
	{id: "subagent-focus-running", group: "Concept", title: "While it runs and Claude offers it, x stop is in the keys of one subagent too", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v", "enter") }},
	{id: "subagent-stopped", group: "Concept", title: "x stops the selected subagent without asking: it reads cancelled, the agent goes on", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			key(t, m, "v", "x")
			// what the agent then reports (session.subagent)
			a := roundTaxAgents()[1]
			a.Status, a.Cancellable, a.EndedAt = attention.SubagentCancelled, false, before(time.Second)
			m.noteSubagent("r1", a)
		}},
	{id: "subagent-beside", group: "Concept", title: "↩ on a subagent from 120 columns: the pane stays on the left, the subagent opens beside it (board 916)", cols: 140, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, false)
			key(t, m, "v", "enter")
		}},
	{id: "subagent-beside-workspace", group: "Concept", title: "tab gives the workspace's side the keys: a, A, x and p answer and prompt its agent", cols: 140, rows: 34, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, false)
			key(t, m, "v", "enter", "tab")
		}},
	{id: "subagent-widened", group: "Concept", title: "w widens the subagent over the whole screen; w or esc goes back to the split", cols: 140, rows: 24, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, false)
			key(t, m, "v", "j", "enter", "w")
		}},
	{id: "subagent-strip", group: "Concept", title: "While subagents run, the pane's last line names them: the one that waits first, quiet ones in yellow", cols: 160, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, true)
		}},
	{id: "subagent-strip-narrow", group: "Concept", title: "A narrow pane drops the newest calls first, then shortens the tasks", cols: 100, rows: 30, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, true)
		}},
	{id: "subagent-timeline", group: "Concept", title: "t in the list: the turn over time, a bar per subagent, ◆ where it waits, ┄ where it went quiet", cols: 120, rows: 20, data: conceptDay, concept: true,
		setup: func(t *testing.T, m *Model) {
			pick(m, "inbox", "shop/round-tax")
			stageLanes(t, m, true)
			key(t, m, "v", "t")
		}},
	{id: "direct-shared", group: "Concept", title: "Two direct workspaces share the project folder; a turn's changes may hold the other's (board 908)", cols: 100, rows: 30, data: directDay, concept: true,
		setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/invoice") }},
}

// ---- rendering ----

type shot struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Title string `json:"title"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	Theme string `json:"theme"`
	HTML  string `json:"html"`
}

func TestGallery(t *testing.T) {
	dir := os.Getenv("SULKY_GALLERY")
	if dir == "" {
		t.Skip("set SULKY_GALLERY=<dir> to render the screen gallery")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	defer setLook(true, colorprofile.ASCII)

	var shots []shot
	for _, sc := range scenes {
		setLook(!sc.light, sc.profile())
		_, out := renderScene(t, sc)
		theme := "dark"
		if sc.light {
			theme = "light"
		}
		if err := os.WriteFile(filepath.Join(dir, sc.id+".txt"), []byte(ansi.Strip(out)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		shots = append(shots, shot{ID: sc.id, Group: sc.group, Title: sc.title, Cols: sc.cols, Rows: sc.rows, Theme: theme, HTML: ansiHTML(out)})
	}
	b, _ := json.MarshalIndent(shots, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "screens.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(galleryPage(shots)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d screens in %s", len(shots), dir)
}

// renderScene builds the model for a scene against staged data and
// returns it with its rendered view.
func renderScene(t *testing.T, sc scene) (*Model, string) {
	t.Helper()
	g := &galleryConn{events: make(chan api.Event)}
	data := busyDay
	if sc.data != nil {
		data = sc.data
	}
	g.load(data())
	if sc.concept {
		g.loadConcept()
	}
	if sc.archive {
		g.loadArchive()
	}
	g.noCommits["shop"] = sc.noCommits
	dial := func() (Conn, error) { return g, nil }
	if sc.offline {
		dial = func() (Conn, error) {
			return nil, fmt.Errorf("dial unix ~/.sulky/run/sulky.sock: connect: no such file or directory")
		}
	}
	m := newTestModel(dial)
	m.Update(tea.WindowSizeMsg{Width: sc.cols, Height: sc.rows})
	drive(t, m, m.Init(), 0)
	if sc.setup != nil {
		sc.setup(t, m)
	}
	if sc.after != nil {
		g.load(sc.after())
		if sc.concept {
			g.loadConcept()
		}
		if sc.archive {
			g.loadArchive()
		}
		drive(t, m, m.fetchSnapshot(), 0)
	}
	drive(t, m, m.afterSelection(), 0)
	if m.view == viewBoard {
		if it, ok := m.selected(); ok {
			drive(t, m, m.loadDetail(it), 0)
		}
	}
	return m, m.render()
}

// sceneView renders the scene with the given id in true color.
func sceneView(t *testing.T, id string) string {
	t.Helper()
	defer setLook(true, colorprofile.ASCII)
	for _, sc := range scenes {
		if sc.id == id {
			setLook(true, sc.profile())
			_, out := renderScene(t, sc)
			return out
		}
	}
	t.Fatalf("no scene %q", id)
	return ""
}

// ansiHTML turns SGR-styled terminal output into HTML spans. Colors without
// an explicit value use the CSS variables --term-fg and --term-bg, so
// reverse video works in both themes.
func ansiHTML(s string) string {
	type style struct {
		fg, bg                                   string
		bold, faint, italic, underline, reversed bool
	}
	var b strings.Builder
	var st style
	open := false
	flush := func() {
		if open {
			b.WriteString("</span>")
			open = false
		}
		fg, bg := st.fg, st.bg
		if st.reversed {
			fg, bg = cmpOr(bg, "var(--term-bg)"), cmpOr(fg, "var(--term-fg)")
		}
		var css []string
		if fg != "" {
			css = append(css, "color:"+fg)
		}
		if bg != "" {
			css = append(css, "background:"+bg)
		}
		if st.bold {
			css = append(css, "font-weight:700")
		}
		if st.faint {
			css = append(css, "opacity:.6")
		}
		if st.italic {
			css = append(css, "font-style:italic")
		}
		if st.underline {
			css = append(css, "text-decoration:underline")
		}
		if len(css) > 0 {
			b.WriteString(`<span style="` + strings.Join(css, ";") + `">`)
			open = true
		}
	}
	basic := []string{"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5"}
	for len(s) > 0 {
		i := strings.IndexByte(s, 0x1b)
		if i < 0 {
			b.WriteString(html.EscapeString(s))
			break
		}
		b.WriteString(html.EscapeString(s[:i]))
		s = s[i:]
		if len(s) < 2 || s[1] != '[' {
			s = s[1:]
			continue
		}
		end := strings.IndexFunc(s[2:], func(r rune) bool { return r >= 0x40 && r <= 0x7e })
		if end < 0 {
			break
		}
		seq, final := s[2:2+end], s[2+end]
		s = s[3+end:]
		if final != 'm' {
			continue // cursor movement and the like
		}
		ps := strings.Split(seq, ";")
		for j := 0; j < len(ps); j++ {
			n, _ := strconv.Atoi(ps[j])
			switch {
			case n == 0:
				st = style{}
			case n == 1:
				st.bold = true
			case n == 2:
				st.faint = true
			case n == 3:
				st.italic = true
			case n == 4:
				st.underline = true
			case n == 7:
				st.reversed = true
			case n == 22:
				st.bold, st.faint = false, false
			case n == 23:
				st.italic = false
			case n == 24:
				st.underline = false
			case n == 27:
				st.reversed = false
			case n >= 30 && n <= 37:
				st.fg = basic[n-30]
			case n >= 90 && n <= 97:
				st.fg = basic[n-90]
			case n == 39:
				st.fg = ""
			case n >= 40 && n <= 47:
				st.bg = basic[n-40]
			case n == 49:
				st.bg = ""
			case (n == 38 || n == 48) && j+4 < len(ps) && ps[j+1] == "2":
				r, _ := strconv.Atoi(ps[j+2])
				g, _ := strconv.Atoi(ps[j+3])
				bl, _ := strconv.Atoi(ps[j+4])
				c := fmt.Sprintf("#%02x%02x%02x", r, g, bl)
				if n == 38 {
					st.fg = c
				} else {
					st.bg = c
				}
				j += 4
			case (n == 38 || n == 48) && j+2 < len(ps) && ps[j+1] == "5":
				j += 2 // 256-color palette: not used by sulky
			}
		}
		flush()
	}
	if open {
		b.WriteString("</span>")
	}
	return b.String()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func galleryPage(shots []shot) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><meta charset="utf-8"><title>sulky ui gallery</title><style>
body{font:14px system-ui;margin:24px;background:#eee}
figure{margin:0 0 32px}figcaption{margin:0 0 6px;font-weight:600}
pre{font:12px/1.25 ui-monospace,Menlo,monospace;padding:8px;margin:0;display:inline-block}
.dark{--term-fg:#d7d7db;--term-bg:#16171b;color:var(--term-fg);background:var(--term-bg)}
.light{--term-fg:#1f2023;--term-bg:#fbfbf8;color:var(--term-fg);background:var(--term-bg)}
</style>`)
	group := ""
	for _, s := range shots {
		if s.Group != group {
			group = s.Group
			b.WriteString("<h2>" + html.EscapeString(group) + "</h2>")
		}
		fmt.Fprintf(&b, `<figure id="%s"><figcaption>%s <small>(%d × %d, %s)</small></figcaption><pre class="%s">%s</pre></figure>`,
			s.ID, html.EscapeString(s.Title), s.Cols, s.Rows, s.Theme, s.Theme, s.HTML)
	}
	return b.String()
}
