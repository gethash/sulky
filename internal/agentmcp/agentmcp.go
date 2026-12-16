// Package agentmcp is sulky's own MCP server for agent sessions (`sulky
// mcp --session <id>`, stdio): the agent commits, proposes a pull request
// and reads its state through sulky instead of git, gh or glab, so
// trailers, copy_files, the person's say before anything leaves the
// machine, and the forge sulky knows all hold. It also reads the
// workspace's terminals (read_terminal), such as the dev server's output,
// which the agent cannot see otherwise. With --orchestrate a
// planning agent also hands work to agents in other workspaces (any
// harness and model) and follows them. In a workspace without a git repo
// (--no-git) it offers no git tools, only read_terminal and orchestration.
// Every call goes to the daemon's API; the server keeps no state.
package agentmcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// Caller is one API call to the daemon.
type Caller func(method string, params, result any) error

// Server serves the tools for one session.
type Server struct {
	Session  string
	NoCommit bool // the harness runs MCP tools without asking in a project that asks
	// NoGit leaves out commit, pull_request and pr_status: the session's
	// workspace has no git repo, so they could only fail.
	NoGit bool
	// Orchestrate offers the orchestration tools (start_workspace, …).
	Orchestrate bool
	// WaitCap caps the tool wait in seconds (0: MaxWait).
	WaitCap int
	Call    Caller
	Version string
	// PollEvery is how often wait looks (0: every 2 s; tests go faster).
	PollEvery time.Duration
}

type rpc struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func object(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

// gitTools are the tools a workspace without a git repo does without.
var gitTools = []string{"commit", "pull_request", "pr_status"}

// errNoGit answers a git tool in a workspace without git, without asking
// the daemon.
var errNoGit = fmt.Errorf("this workspace has no git repo, so sulky offers no %s here", strings.Join(gitTools, ", "))

func (s *Server) tools() []tool {
	var out []tool
	if !s.NoCommit && !s.NoGit {
		out = append(out, tool{Name: "commit",
			Description: "Commit all changes of this sulky workspace (every repo of it) with the message. sulky adds the Assisted-by trailers " +
				"the project wants and never commits files copied in by copy_files. Use this instead of git commit.",
			InputSchema: object(map[string]any{"message": map[string]any{"type": "string", "description": "The commit message: a subject line, optionally a blank line and a body."}}, "message")})
	}
	if !s.NoGit {
		out = append(out, prTools()...)
	}
	out = append(out, readTerminalTool())
	if s.Orchestrate {
		out = append(out, s.orchestrationTools()...)
	}
	return out
}

// prTools are pull_request and pr_status.
func prTools() []tool {
	return []tool{
		{Name: "pull_request",
			Description: "Propose a pull request (merge request on GitLab) for this workspace's commits on GitHub, GitLab or Forgejo. " +
				"Use this instead of gh, glab, tea or git push: sulky pushes the branches and opens one pull request per repo, " +
				"linked to each other. Usually the person opens it from sulky's inbox; the result says whether it is open already. Commit first.",
			InputSchema: object(map[string]any{
				"title": map[string]any{"type": "string", "description": "Title of the pull request."},
				"body":  map[string]any{"type": "string", "description": "Description in Markdown: what changed and why."},
				"draft": map[string]any{"type": "boolean", "description": "Open it as a draft."},
			}, "title")},
		{Name: "pr_status",
			Description: "The pull requests of this workspace as sulky knows them: number, URL, state (open, merged, closed), " +
				"checks (none, pending, success, failure) and whether the forge can merge it; also a proposal still waiting for the person.",
			InputSchema: object(map[string]any{})},
	}
}

// Serve answers MCP requests from in until it ends.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	enc := json.NewEncoder(out)
	var encMu sync.Mutex // a wait answers from its own goroutine
	reply := func(id json.RawMessage, result any) error {
		encMu.Lock()
		defer encMu.Unlock()
		return enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	// The input ended (the client is gone): a running wait ends too.
	var running sync.WaitGroup
	defer running.Wait()
	ctx, cancelAll := context.WithCancel(context.Background())
	defer cancelAll()
	var waitsMu sync.Mutex
	waits := map[string]context.CancelFunc{} // request id → cancel of a running wait
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var m rpc
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" {
			continue
		}
		var err error
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(m.Params, &p)
			v := p.ProtocolVersion
			if v == "" {
				v = "2025-06-18"
			}
			instructions := "read_terminal shows the workspace's terminals, such as the dev server's output."
			if !s.NoGit {
				instructions = "sulky runs this session in a git worktree of its own. Commit and open pull requests with these tools, " +
					"not with git commit, git push, gh, glab or tea. " + instructions
			}
			if s.Orchestrate {
				instructions += orchestrationNote
			}
			err = reply(m.ID, map[string]any{
				"protocolVersion": v,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
				"serverInfo":      map[string]any{"name": "sulky", "version": s.Version},
				"instructions":    instructions,
			})
		case "tools/list":
			err = reply(m.ID, map[string]any{"tools": s.tools()})
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			_ = json.Unmarshal(m.Params, &p)
			answer := func(text string, cerr error) error {
				if cerr != nil {
					text = cerr.Error()
				}
				return reply(m.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": cerr != nil})
			}
			if p.Name != "wait" || !s.Orchestrate {
				err = answer(s.call(ctx, p.Name, p.Arguments))
				break
			}
			// A wait runs for minutes: the server keeps answering pings
			// and the client may cancel it meanwhile.
			wctx, cancel := context.WithCancel(ctx)
			key := string(m.ID)
			waitsMu.Lock()
			waits[key] = cancel
			waitsMu.Unlock()
			running.Add(1)
			go func(id json.RawMessage, args json.RawMessage) {
				defer running.Done()
				text, cerr := s.call(wctx, "wait", args)
				waitsMu.Lock()
				delete(waits, key)
				waitsMu.Unlock()
				cancelled := wctx.Err() != nil && ctx.Err() == nil
				cancel()
				if cancelled {
					return // by the client: no answer
				}
				_ = answer(text, cerr)
			}(m.ID, p.Arguments)
		case "notifications/cancelled":
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			waitsMu.Lock()
			if cancel, ok := waits[string(p.RequestID)]; ok {
				cancel()
			}
			waitsMu.Unlock()
		case "ping":
			err = reply(m.ID, map[string]any{})
		default:
			if len(m.ID) > 0 {
				encMu.Lock()
				err = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found: " + m.Method}})
				encMu.Unlock()
			}
		}
		if err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *Server) call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	if s.NoGit && slices.Contains(gitTools, name) {
		return "", errNoGit
	}
	if text, ok, err := s.callOrchestration(ctx, name, args); ok {
		return text, err
	}
	switch name {
	case "commit":
		if s.NoCommit {
			break
		}
		var a struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "", err
		}
		return s.commit(a.Message)
	case "pull_request":
		var a struct {
			Title string `json:"title"`
			Body  string `json:"body"`
			Draft bool   `json:"draft"`
		}
		if err := json.Unmarshal(args, &a); err != nil {
			return "", err
		}
		return s.pullRequest(a.Title, a.Body, a.Draft)
	case "pr_status":
		return s.prStatus()
	case "read_terminal":
		return s.readTerminal(args)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// workspace finds the session's workspace with its repos.
func (s *Server) workspace() (store.Workspace, error) {
	var sess store.Session
	if err := s.Call(api.MSessionGet, api.Target{Session: s.Session}, &sess); err != nil {
		return store.Workspace{}, err
	}
	var wss []store.Workspace
	if err := s.Call(api.MWorkspaceList, api.WorkspaceListParams{}, &wss); err != nil {
		return store.Workspace{}, err
	}
	for _, w := range wss {
		if w.ID == sess.WorkspaceID {
			return w, nil
		}
	}
	return store.Workspace{}, fmt.Errorf("the workspace of session %s is gone", s.Session)
}

func (s *Server) commit(message string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", fmt.Errorf("a commit needs a message")
	}
	w, err := s.workspace()
	if err != nil {
		return "", err
	}
	var res api.WorkspaceCommitResult
	err = s.Call(api.MWorkspaceCommit, api.WorkspaceCommitParams{Workspace: w.Ref(), Message: message, Session: s.Session}, &res)
	var b strings.Builder
	if len(res.Trailers) > 0 {
		b.WriteString("trailers: " + strings.Join(res.Trailers, "; ") + "\n")
	}
	for _, c := range res.Commits {
		switch {
		case c.Commit != "":
			fmt.Fprintf(&b, "%s: committed %s (%d files)", c.Repo, c.Commit, len(c.Files))
			if len(c.Excluded) > 0 {
				fmt.Fprintf(&b, "; left out (copy_files): %s", strings.Join(c.Excluded, ", "))
			}
		case c.Skipped != "":
			fmt.Fprintf(&b, "%s: %s", c.Repo, c.Skipped)
		default:
			fmt.Fprintf(&b, "%s: nothing to commit", c.Repo)
		}
		b.WriteString("\n")
	}
	if err != nil {
		return "", fmt.Errorf("%s%v", b.String(), err)
	}
	return strings.TrimSpace(b.String()), nil
}

func (s *Server) pullRequest(title, body string, draft bool) (string, error) {
	var res api.WorkspaceProposePRResult
	if err := s.Call(api.MWorkspaceProposePR, api.WorkspaceProposePRParams{Session: s.Session, Title: title, Body: body, Draft: draft}, &res); err != nil {
		return "", err
	}
	if !res.Opened {
		return fmt.Sprintf("Proposed the pull request %q for %s. It waits in sulky's inbox until the person opens or declines it; "+
			"do not push or open it another way. pr_status shows when it is open.", title, res.Workspace), nil
	}
	var b strings.Builder
	for _, p := range res.PRs {
		switch {
		case p.URL != "" && p.Created:
			fmt.Fprintf(&b, "%s: opened #%d %s\n", p.Repo, p.Number, p.URL)
		case p.URL != "":
			fmt.Fprintf(&b, "%s: already open #%d %s\n", p.Repo, p.Number, p.URL)
		case p.Skipped != "":
			fmt.Fprintf(&b, "%s: %s\n", p.Repo, p.Skipped)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func (s *Server) prStatus() (string, error) {
	w, err := s.workspace()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range w.Repos {
		if !r.HasGit() {
			continue
		}
		if r.PRNumber == 0 {
			fmt.Fprintf(&b, "%s (%s): no pull request\n", r.RepoID, r.Branch)
			continue
		}
		fmt.Fprintf(&b, "%s (%s): #%d %s, %s", r.RepoID, r.Branch, r.PRNumber, r.PRURL, r.PRState)
		if r.PRState == "open" {
			checks := r.PRChecks
			if checks == "" {
				checks = "not known yet"
			}
			fmt.Fprintf(&b, ", checks %s", checks)
			switch {
			case r.PRMergeable == nil:
			case *r.PRMergeable:
				b.WriteString(", can be merged")
			default:
				b.WriteString(", cannot be merged yet (draft, conflicts or required reviews)")
			}
		}
		b.WriteString("\n")
	}
	var inbox api.InboxResult
	if s.Call(api.MInboxList, api.InboxListParams{All: true}, &inbox) == nil {
		for _, e := range inbox.Entries {
			if e.Workspace == w.Ref() && e.Review != nil && e.Review.Kind == api.ReviewPRProposed {
				fmt.Fprintf(&b, "proposed, waiting for the person: %q\n", e.Review.Title)
			}
		}
	}
	if b.Len() == 0 {
		return "this workspace has no worktree repos", nil
	}
	return strings.TrimSpace(b.String()), nil
}
