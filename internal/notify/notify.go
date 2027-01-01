// Package notify sends a notification when a session enters the inbox, a
// setup fails or an agent proposes a workspace or a pull request (macOS
// Notification Center, ntfy). It listens on the bus, lets the state
// settle briefly (so policy-approved permissions don't ping), and debounces
// per session (§13), proposals per workspace. Every notification is also
// published on the bus (topic "notify"), so a client such as the app can
// show it with actions; while one claims them, Notification Center is
// left to it.
package notify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	say "github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testhook"
)

// Notification is one message.
type Notification struct {
	Title    string
	Body     string // full text (may contain agent output / commands)
	Short    string // state only, for destinations without details
	Priority string // "high" | "default"
	Tags     []string
	// For clients that act on it (api.Notification).
	ApprovalID   string
	Actions      []string
	ActionTitles map[string]string
	// Lines says Body line by line in a form clients translate (the CLI
	// hint of an approval has none).
	Lines []say.Message
	// Event is the notification as clients get it; MacOS hands it to the
	// app's poster.
	Event *api.Notification
}

// Sender delivers notifications.
type Sender interface {
	Name() string
	Send(ctx context.Context, n Notification) error
}

type Notifier struct {
	Store  *store.Store
	Bus    *bus.Bus
	Config func() *config.Config
	Log    *slog.Logger
	// Settle delays the check after a state change (default 1.5s).
	Settle time.Duration
	// Senders overrides the config-derived senders (tests).
	Senders func(cfg *config.Config) []Sender
	// Shown reports whether a client shows notifications itself
	// (notify.claim); Notification Center is skipped then.
	Shown func() bool
	// Held reports whether a planner's wait holds the session's inbox
	// entry back (waits for input, the planner answers it): it is not
	// notified then. nil holds nothing.
	Held func(sessionID string) bool
	// App is sulky.app's executable when the daemon runs from inside the
	// app, else "": Notification Center posts then go through it (MacOS).
	App string
	// NtfyToken returns the bearer token for the ntfy server from the key
	// store, "" for none. Asked each time senders are built, so a token set
	// or removed applies to the next notification. nil: none.
	NtfyToken func() string

	mu       sync.Mutex
	pending  map[string]bool
	last     map[string]time.Time // session → last notification (debounce)
	notified map[string]int64     // session → state_since notified in this run (the store keeps it across restarts)
	// local: session → state_since of an approval already shown on this
	// machine inside min_interval; ntfy still waits for the interval.
	local map[string]int64
	// told: workspace → the agents' proposals waiting there that were
	// told (key → created_at), only those still waiting. Proposals made
	// before started (unix ms, this run's start) were told before.
	told    map[string]map[string]int64
	started int64
}

// Which senders a send reaches. An approval blocks an agent, so the person
// at the machine hears of it at once (the bus event for a claiming client
// and Notification Center); min_interval still holds back what leaves the
// machine (ntfy).
type reach int

const (
	reachAll reach = iota
	reachLocal
	reachRemote
)

// Run processes bus events until ctx is done.
func (n *Notifier) Run(ctx context.Context) {
	if n.Settle == 0 {
		n.Settle = 1500 * time.Millisecond
	}
	if n.Log == nil {
		n.Log = slog.Default()
	}
	n.pending, n.last, n.notified, n.local = map[string]bool{}, map[string]time.Time{}, map[string]int64{}, map[string]int64{}
	n.told, n.started = map[string]map[string]int64{}, time.Now().UnixMilli()
	sub := n.Bus.Subscribe("all")
	defer n.Bus.Unsubscribe(sub)
	// Setups that failed while nobody listened (e.g. interrupted by the
	// restart): each is told once, the store remembers. Beside the loop, so
	// a slow sender does not hold up the events.
	go func() {
		if wss, err := n.Store.WorkspacesInState(store.WSError); err == nil {
			for _, w := range wss {
				n.checkSetup(ctx, w.ID)
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-sub.C:
			if e.Type == bus.WorkspaceChanged && e.WorkspaceID != "" {
				id := e.WorkspaceID
				n.later("ws:"+id, n.Settle, func() { n.checkSetup(ctx, id) })
				continue
			}
			if e.Type == bus.InboxChanged && e.WorkspaceID != "" {
				// An agent may have proposed a workspace or a pull request.
				id := e.WorkspaceID
				n.later(proposalKey(id), n.Settle, func() { n.checkProposals(ctx, id) })
				continue
			}
			if e.Type != bus.SessionStateChanged || e.SessionID == "" {
				continue
			}
			n.mu.Lock()
			if n.pending[e.SessionID] {
				n.mu.Unlock()
				continue
			}
			n.pending[e.SessionID] = true
			n.mu.Unlock()
			id := e.SessionID
			time.AfterFunc(n.Settle, func() { n.check(ctx, id) })
		}
	}
}

func (n *Notifier) check(ctx context.Context, sessionID string) {
	n.mu.Lock()
	delete(n.pending, sessionID)
	n.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	sess, err := n.Store.Session(sessionID)
	if err != nil || !attention.InInbox(sess.State) {
		n.forget(sessionID)
		return
	}
	if sess.State == attention.AwaitingInput && n.Held != nil && n.Held(sessionID) {
		return // nothing recorded: the planner answers it
	}
	ws, err := n.Store.Workspace(sess.WorkspaceID)
	if err != nil {
		return
	}
	cfg := n.Config()
	if p, ok := cfg.Project[ws.ProjectID]; ok && !p.NotifyEnabled() {
		return
	}
	if sess.NotifiedSince == sess.StateSince {
		return // already told about this state entry (also before a restart)
	}
	now := time.Now()
	n.mu.Lock()
	if n.notified[sessionID] == sess.StateSince {
		n.mu.Unlock()
		return // a concurrent check is already sending it
	}
	if t, ok := n.last[sessionID]; ok && now.Sub(t) < cfg.Notify.MinIntervalDuration() {
		// Debounced: look again once the interval is over, so a session that
		// is still waiting then is not missed.
		if !n.pending[sessionID] {
			n.pending[sessionID] = true
			time.AfterFunc(cfg.Notify.MinIntervalDuration()-now.Sub(t), func() { n.check(ctx, sessionID) })
		}
		showNow := sess.State == attention.NeedsApproval && n.local[sessionID] != sess.StateSince
		if showNow {
			n.local[sessionID] = sess.StateSince
		}
		n.mu.Unlock()
		if showNow {
			msg := n.compose(ws, sess)
			n.send(ctx, ws.ID, msg, event(ws, sess, msg), reachLocal)
		}
		return
	}
	r := reachAll
	if n.local[sessionID] == sess.StateSince {
		r = reachRemote // shown here already, inside the interval
	}
	delete(n.local, sessionID)
	n.last[sessionID] = now
	n.notified[sessionID] = sess.StateSince
	n.mu.Unlock()
	if err := n.Store.SetNotified(sessionID, sess.StateSince); err != nil {
		n.Log.Warn("record notification", "session", sessionID, "err", err)
	}
	msg := n.compose(ws, sess)
	n.send(ctx, ws.ID, msg, event(ws, sess, msg), r)
}

// event is what the bus carries for a session's notification.
func event(ws store.Workspace, sess store.Session, msg Notification) api.Notification {
	return api.Notification{
		SessionID: sess.ID, ProjectID: ws.ProjectID, Workspace: ws.Ref(), State: sess.State, StateSince: sess.StateSince,
		Title: msg.Title, Body: msg.Body, Priority: msg.Priority, ApprovalID: msg.ApprovalID, Actions: msg.Actions,
		ActionTitles: msg.ActionTitles, Lines: msg.Lines,
	}
}

// checkSetup tells about a workspace whose setup failed, once per failure
// (also across restarts). No debounce: a setup fails rarely, and each
// failure is a new state entry.
func (n *Notifier) checkSetup(ctx context.Context, wsID string) {
	if ctx.Err() != nil {
		return
	}
	ws, err := n.Store.Workspace(wsID)
	if err != nil || ws.State != store.WSError || ws.StateSince == 0 || ws.NotifiedSince == ws.StateSince {
		return
	}
	if p, ok := n.Config().Project[ws.ProjectID]; ok && !p.NotifyEnabled() {
		return
	}
	key := "ws:" + wsID
	n.mu.Lock()
	if n.notified[key] == ws.StateSince {
		n.mu.Unlock()
		return
	}
	n.notified[key] = ws.StateSince
	n.mu.Unlock()
	if err := n.Store.SetWorkspaceNotified(wsID, ws.StateSince); err != nil {
		n.Log.Warn("record notification", "workspace", ws.Ref(), "err", err)
	}
	msg := Notification{Title: "sulky · " + ws.Ref(), Short: "setup failed", Priority: "high", Tags: []string{"warning"},
		Body: "Setup failed: " + ws.StateDetail, Lines: []say.Message{orText(ws.StateMessage, ws.StateDetail)}}
	if ws.StateMessage != nil && ws.StateMessage.ID == say.StartFailed {
		// A held start refused after the setup went well: StateDetail says so.
		msg.Short, msg.Body = "agent did not start", ws.StateDetail
	}
	n.send(ctx, ws.ID, msg, api.Notification{ProjectID: ws.ProjectID, Workspace: ws.Ref(), State: attention.SetupFailed, StateSince: ws.StateSince,
		Title: msg.Title, Body: msg.Body, Priority: msg.Priority, Lines: msg.Lines}, reachAll)
}

// later runs f after d, once for key however often it is asked meanwhile.
func (n *Notifier) later(key string, d time.Duration, f func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pending[key] {
		return
	}
	n.pending[key] = true
	time.AfterFunc(d, func() {
		n.mu.Lock()
		delete(n.pending, key)
		n.mu.Unlock()
		f()
	})
}

func proposalKey(wsID string) string { return "prop:" + wsID }

// checkProposals tells about what the agents of a workspace proposed that
// nobody was told of yet: its new workspace proposals in one
// notification, a new pull request proposal in another. Each kind is
// debounced per workspace like a session's notifications; a proposal
// started or declined within the settle time is not told.
func (n *Notifier) checkProposals(ctx context.Context, wsID string) {
	if ctx.Err() != nil {
		return
	}
	ws, err := n.Store.Workspace(wsID)
	if err != nil {
		return
	}
	cfg := n.Config()
	if p, ok := cfg.Project[ws.ProjectID]; ok && !p.NotifyEnabled() {
		return
	}
	props, err := n.Store.WorkspaceProposals(wsID)
	if err != nil {
		return
	}
	waiting := map[string]int64{} // "ws:<proposal id>" or "pr" → created_at
	for _, p := range props {
		waiting["ws:"+p.ID] = p.CreatedAt
	}
	pr, err := n.Store.PRProposal(wsID)
	if err == nil {
		waiting["pr"] = pr.CreatedAt
	}
	now, interval := time.Now(), cfg.Notify.MinIntervalDuration()
	var again time.Duration
	n.mu.Lock()
	told := n.told[wsID]
	fresh := func(key string) bool {
		c, ok := waiting[key]
		return ok && c >= n.started && told[key] != c
	}
	due := func(kind string) bool {
		key := kind + ":" + wsID
		if t, ok := n.last[key]; ok && now.Sub(t) < interval {
			if r := interval - now.Sub(t); again == 0 || r < again {
				again = r
			}
			return false
		}
		n.last[key] = now
		return true
	}
	var wsNew []store.WorkspaceProposal
	for _, p := range props {
		if fresh("ws:" + p.ID) {
			wsNew = append(wsNew, p)
		}
	}
	sendWS := len(wsNew) > 0 && due("wsprop")
	sendPR := fresh("pr") && due("prprop")
	// What was told and still waits stays told; the rest is forgotten.
	next := map[string]int64{}
	for k, c := range told {
		if waiting[k] == c {
			next[k] = c
		}
	}
	if sendWS {
		for _, p := range wsNew {
			next["ws:"+p.ID] = p.CreatedAt
		}
	}
	if sendPR {
		next["pr"] = pr.CreatedAt
	}
	if len(next) == 0 {
		delete(n.told, wsID)
	} else {
		n.told[wsID] = next
	}
	n.mu.Unlock()
	if again > 0 { // debounced: look again once the interval is over
		n.later(proposalKey(wsID), again, func() { n.checkProposals(ctx, wsID) })
	}
	title := "sulky · " + ws.Ref()
	if sendWS {
		name, more := proposedName(wsNew[0]), ""
		body := "Workspace proposed: " + name
		if len(wsNew) > 1 {
			more = strconv.Itoa(len(wsNew) - 1)
			body += " (and " + more + " more)"
		}
		msg := Notification{Title: title, Short: "workspace proposed", Body: body, Priority: "default", Tags: []string{"bulb"},
			Lines: []say.Message{*say.New(say.WorkspaceProposed, "title", name, "more", more)}}
		n.send(ctx, ws.ID, msg, proposalEvent(ws, api.ReviewWorkspaceProposed, wsNew[len(wsNew)-1].CreatedAt, msg), reachAll)
	}
	if sendPR {
		msg := Notification{Title: title, Short: "pull request proposed", Body: "Pull request proposed: " + pr.Title, Priority: "default",
			Tags: []string{"bulb"}, Lines: []say.Message{*say.New(say.PRProposed, "title", pr.Title)}}
		n.send(ctx, ws.ID, msg, proposalEvent(ws, api.ReviewPRProposed, pr.CreatedAt, msg), reachAll)
	}
}

// proposalEvent is what the bus carries for a proposal's notification:
// the workspace whose agent proposed it, no session state.
func proposalEvent(ws store.Workspace, review string, since int64, msg Notification) api.Notification {
	return api.Notification{ProjectID: ws.ProjectID, Workspace: ws.Ref(), Review: review, StateSince: since,
		Title: msg.Title, Body: msg.Body, Priority: msg.Priority, Lines: msg.Lines}
}

// proposedName names a proposed workspace: the name the agent gave, else
// the start of its prompt.
func proposedName(p store.WorkspaceProposal) string {
	var req struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	_ = json.Unmarshal(p.Params, &req)
	if req.Name != "" {
		return req.Name
	}
	s := strings.Join(strings.Fields(req.Prompt), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:59]) + "…"
	}
	return s
}

// send publishes a notification on the bus and posts it to the senders r
// reaches: local is the bus event and Notification Center, remote the rest.
func (n *Notifier) send(ctx context.Context, wsID string, msg Notification, ev api.Notification, r reach) {
	// Asked before the event goes out: a claiming client that gets it and
	// disconnects at once must not leave it to Notification Center as well.
	shown := n.Shown != nil && n.Shown()
	if r != reachRemote {
		n.Bus.Publish(bus.Event{Type: bus.Notification, ProjectID: ev.ProjectID, WorkspaceID: wsID, SessionID: ev.SessionID, Data: ev})
	}
	msg.Event = &ev
	for _, s := range n.senders(n.Config()) {
		local := s.Name() == (MacOS{}).Name()
		if (r == reachLocal && !local) || (r == reachRemote && local) {
			continue
		}
		if shown && local {
			continue // the client shows it, with actions
		}
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := s.Send(sctx, msg); errors.Is(err, ErrDenied) {
			n.Log.Debug("notification not posted", "sender", s.Name(), "err", err)
		} else if err != nil {
			n.Log.Warn("notification failed", "sender", s.Name(), "workspace", ev.Workspace, "session", ev.SessionID, "err", err)
		}
		cancel()
	}
}

func (n *Notifier) senders(cfg *config.Config) []Sender {
	if n.Senders != nil {
		return n.Senders(cfg)
	}
	out := DefaultSenders(cfg, n.App, n.Log)
	if n.NtfyToken != nil {
		for _, s := range out {
			if t, ok := s.(*Ntfy); ok {
				t.Token = n.NtfyToken()
			}
		}
	}
	return out
}

// Test sends a test notification the way a real one goes: an event on the
// topic notify (a client holding notify.claim shows it), then each sender
// that is on. only limits it to "macos" or "ntfy". No project's notify
// switch applies, and nothing is debounced or remembered.
func (n *Notifier) Test(ctx context.Context, only string) []api.NotifySend {
	cfg := n.Config()
	msg := Notification{Title: "sulky", Short: "test notification", Body: "Test notification: this is how sulky tells you that something waits.",
		Priority: "default", Tags: []string{"bell"}}
	byName := map[string]Sender{}
	for _, s := range n.senders(cfg) {
		byName[s.Name()] = s
	}
	shown := n.Shown != nil && n.Shown()
	ev := api.Notification{Title: msg.Title, Body: msg.Body, Priority: msg.Priority,
		StateSince: time.Now().UnixMilli(), Test: true, Lines: []say.Message{*say.New(say.Test)}}
	msg.Event = &ev
	if only == "" || only == (MacOS{}).Name() {
		n.Bus.Publish(bus.Event{Type: bus.Notification, Data: ev})
	}
	var out []api.NotifySend
	for _, name := range []string{(MacOS{}).Name(), (&Ntfy{}).Name()} {
		if only != "" && only != name {
			continue
		}
		r := api.NotifySend{Sender: name, Status: "sent"}
		s, on := byName[name]
		switch {
		case name == (MacOS{}).Name() && shown:
			r.Detail = "as an event to the client that holds notify.claim"
		case !on && name == (MacOS{}).Name() && !cfg.Notify.MacOSEnabled():
			r.Status, r.Detail = "skipped", "off ([notify] macos = false)"
		case !on && name == (MacOS{}).Name():
			r.Status, r.Detail = "skipped", "Notification Center exists only on macOS"
		case !on:
			r.Status, r.Detail = "skipped", "no ntfy_url in [notify]"
		default:
			sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := s.Send(sctx, msg); errors.Is(err, ErrDenied) {
				r.Status, r.Detail = "skipped", err.Error()
			} else if err != nil {
				r.Status, r.Detail = "failed", err.Error()
			}
			cancel()
		}
		out = append(out, r)
	}
	return out
}

// forget drops what is kept about a session that no longer waits, once
// its debounce interval is over, so the maps stay as small as the inbox.
func (n *Notifier) forget(sessionID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if t, ok := n.last[sessionID]; ok && time.Since(t) < n.Config().Notify.MinIntervalDuration() {
		return
	}
	delete(n.last, sessionID)
	delete(n.notified, sessionID)
	delete(n.local, sessionID)
}

// composeQuestion words the notification of a question (board 318, 937):
// the question, and a button per option where it is one single choice of
// at most three options; any other form is answered in sulky. An MCP
// server's or the harness's question says who asks. A confirmation gets a
// Continue button (declining is in sulky); a page to open gets no button:
// the person opens it from sulky, where its host shows, and only then
// accepts.
func composeQuestion(msg *Notification, a store.Approval, harness string) {
	q := a.Question
	who := q.Asker(harness)
	msg.Short = "choose"
	msg.Tags = []string{"question"}
	msg.ApprovalID = a.ID
	hint := "\nsulky answer " + a.ID
	switch {
	case q.Link != nil:
		text := cmp.Or(q.Message, a.Title)
		msg.Short = "open a page"
		msg.Body = "Open " + q.Link.Host + ": " + text + hint
		if who != "" {
			msg.Body = who + " asks you to open " + q.Link.Host + ": " + text + hint
		}
		msg.Lines = []say.Message{*say.New(say.QuestionLink, "host", q.Link.Host, "message", text, "who", who)}
		return
	case q.Confirm:
		text := cmp.Or(q.Message, a.Title)
		msg.Short = "confirm"
		msg.Body = asks(who, text) + hint
		msg.Lines = []say.Message{*say.New(say.QuestionConfirm, "message", text, "who", who)}
		action := api.ActionAnswer + "0"
		msg.Actions = []string{action}
		msg.ActionTitles = map[string]string{action: "Continue"}
		return
	}
	msg.Body = asks(who, a.Title) + hint
	if who == "" {
		msg.Body = "Choose: " + a.Title + hint
	}
	msg.Lines = []say.Message{*say.New(say.QuestionAsked, "question", a.Title, "who", who)}
	if f := q.Fields; len(f) == 1 && f[0].Kind == acp.FieldChoice && len(f[0].Options) <= 3 {
		msg.ActionTitles = map[string]string{}
		for i, o := range f[0].Options {
			action := api.ActionAnswer + strconv.Itoa(i)
			msg.Actions = append(msg.Actions, action)
			msg.ActionTitles[action] = o.Label
		}
	}
}

// asks puts who asks before the words: "linear asks: Create it?".
func asks(who, text string) string {
	if who == "" {
		return text
	}
	return who + " asks: " + text
}

func (n *Notifier) compose(ws store.Workspace, s store.Session) Notification {
	msg := Notification{Title: "sulky · " + ws.Ref(), Priority: "default"}
	switch s.State {
	case attention.NeedsApproval:
		msg.Short = "needs approval"
		msg.Priority, msg.Tags = "high", []string{"raised_hand"}
		msg.Body = "Approval needed"
		msg.Lines = []say.Message{*say.New(say.ApprovalNeeded)}
		if aps, err := n.Store.Approvals(true, s.ID); err == nil && len(aps) > 0 && aps[0].Question != nil {
			composeQuestion(&msg, aps[0], s.Harness)
		} else if err == nil && len(aps) > 0 {
			msg.Body = fmt.Sprintf("Approval needed: %s", aps[0].Title)
			detail := ""
			if aps[0].Detail != "" && aps[0].Detail != aps[0].Title && !strings.Contains(aps[0].Title, aps[0].Detail) {
				msg.Body += "\n" + aps[0].Detail
				detail = aps[0].Detail
			}
			msg.Lines = []say.Message{*say.New(say.ApprovalNeeded, "title", aps[0].Title, "detail", detail)}
			msg.Body += "\nsulky approve " + aps[0].ID
			msg.ApprovalID = aps[0].ID
			var opts []acp.PermissionOption
			_ = json.Unmarshal([]byte(aps[0].Options), &opts)
			// A notification button cannot confirm: in a guarded project,
			// leaving plan mode for a mode that does not ask stays in sulky.
			cfg := n.Config()
			guarded := aps[0].ToolKind == "switch_mode" && config.ModeGuarded(cfg.Project[ws.ProjectID], cfg.Harness[s.Harness])
			for _, o := range opts {
				switch o.Kind {
				case "allow_always":
					if guarded {
						continue
					}
					fallthrough
				case "allow_once", "reject_once", "reject_always":
					if !slices.Contains(msg.Actions, o.Kind) {
						msg.Actions = append(msg.Actions, o.Kind)
						// Approve Plan: “Allow Once” would not say which
						// mode it enters; the agent's name does.
						if aps[0].ToolKind == "switch_mode" && o.Name != "" {
							if msg.ActionTitles == nil {
								msg.ActionTitles = map[string]string{}
							}
							msg.ActionTitles[o.Kind] = o.Name
						}
					}
				}
			}
		}
	case attention.AwaitingInput:
		msg.Short = "waiting for input"
		msg.Tags = []string{"speech_balloon"}
		msg.Body = "Waiting for input"
		if s.LastSummary != "" {
			msg.Body += ": " + s.LastSummary
		}
		msg.Lines = []say.Message{*say.New(say.WaitingForInput, "summary", s.LastSummary)}
		if s.EndedAt == 0 {
			msg.Actions = []string{api.ActionReply}
		}
	case attention.RateLimited:
		msg.Short = "rate limited"
		msg.Tags = []string{"hourglass"}
		msg.Body = "Rate limited: " + s.LastError
		if s.RateLimitResetsAt > 0 {
			// Local time: the notification is read on the person's machine.
			// The error first, then when it lifts.
			msg.Body = "Rate limited: " + s.LastError + " – resets at " + time.Unix(s.RateLimitResetsAt, 0).Format("15:04")
		}
		resets := ""
		if s.RateLimitResetsAt > 0 {
			resets = strconv.FormatInt(s.RateLimitResetsAt, 10)
		}
		msg.Lines = []say.Message{*say.New(say.RateLimited, "error", s.LastError, "resets_at", resets)}
	case attention.Stalled:
		msg.Short = "stalled"
		msg.Tags = []string{"zzz"}
		msg.Body = "No activity for a while (stalled)"
		msg.Lines = []say.Message{*say.New(say.Stalled)}
	case attention.Error:
		msg.Short = "error"
		msg.Priority, msg.Tags = "high", []string{"warning"}
		msg.Body = "Error: " + s.LastError
		msg.Lines = []say.Message{orText(s.LastErrorMessage, s.LastError)}
	default:
		msg.Short, msg.Body = s.State, s.State
	}
	// A session that waits with a nearly full context: the next turn may
	// compact. The context only grows during a turn, so this
	// rides on the notification of the wait that follows it.
	if (s.State == attention.NeedsApproval || s.State == attention.AwaitingInput) && s.ContextSize > 0 {
		if pct := s.ContextUsed * 100 / s.ContextSize; pct >= 90 {
			msg.Body += fmt.Sprintf("\nContext %d %% – the next turn may compact. Answer or start fresh.", pct)
			msg.Lines = append(msg.Lines, *say.New(say.ContextFull, "percent", strconv.FormatInt(pct, 10)))
		}
	}
	return msg
}

// orText is m, or the text itself as msg.Error where sulky has no id for
// it (an agent's own error).
func orText(m *say.Message, text string) say.Message {
	if m != nil {
		return *m
	}
	return *say.New(say.Error, "error", text)
}

// DefaultSenders builds the senders from config. app is sulky.app's
// executable, or "" when the daemon runs on its own.
func DefaultSenders(cfg *config.Config, app string, log *slog.Logger) []Sender {
	var out []Sender
	// SULKY_TEST_OSASCRIPT and SULKY_TEST_APP_POSTER are for tests only:
	// stand-ins for osascript and the app's poster, so a test can see what
	// would be posted (on any OS) without posting it.
	fake := testhook.Get("SULKY_TEST_OSASCRIPT")
	if p := testhook.Get("SULKY_TEST_APP_POSTER"); p != "" {
		app = p
	}
	if (runtime.GOOS == "darwin" || fake != "") && cfg.Notify.MacOSEnabled() {
		out = append(out, MacOS{Command: fake, App: app, Log: log})
	}
	if cfg.Notify.NtfyURL != "" {
		out = append(out, &Ntfy{URL: cfg.Notify.NtfyURL, Details: cfg.Notify.NtfyDetails})
	}
	return out
}

// ErrDenied says notifications are off for sulky in macOS. Nothing is
// posted around that no, not even through osascript.
var ErrDenied = errors.New("off for sulky in macOS (System Settings › Notifications)")

// errNotAsked: macOS has not asked about sulky's notifications yet (the app
// asks in its first-run setup).
var errNotAsked = errors.New("macOS has not asked about sulky's notifications yet")

// MacOS posts to Notification Center. With App set (the daemon runs from
// inside sulky.app) it runs the app's executable as a headless poster, so
// the notification shows as sulky; osascript would post it as Script
// Editor. osascript remains for a daemon without the app, before macOS has
// asked, and when the poster fails, so a broken bundle never silences a
// notification.
type MacOS struct {
	Command string // default osascript
	// App is sulky.app's executable; "" posts through osascript.
	App string
	Log *slog.Logger
}

func (MacOS) Name() string { return "macos" }

// The poster's exit statuses (HeadlessPoster.Exit in the app).
const (
	posterNotAsked = 3
	posterDenied   = 4
)

func (m MacOS) Send(ctx context.Context, n Notification) error {
	if m.App != "" && n.Event != nil {
		err := m.throughApp(ctx, *n.Event)
		switch {
		case err == nil, errors.Is(err, ErrDenied):
			return err
		case errors.Is(err, errNotAsked):
		default:
			if m.Log != nil {
				m.Log.Warn("posting through sulky.app failed, osascript instead", "err", err)
			}
		}
	}
	return m.osascript(ctx, n)
}

// throughApp runs the app's executable with --post-notification and the
// event as JSON on stdin. The environment is a whitelist: the poster
// needs the user's home for its settings, nothing of the daemon's own.
func (m MacOS) throughApp(ctx context.Context, ev api.Notification) error {
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, m.App, "--post-notification")
	cmd.Stdin = bytes.NewReader(data)
	cmd.Env = posterEnv()
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exit) && exit.ExitCode() == posterNotAsked:
		return errNotAsked
	case errors.As(err, &exit) && exit.ExitCode() == posterDenied:
		return ErrDenied
	}
	return fmt.Errorf("%s: %v: %s", filepath.Base(m.App), err, strings.TrimSpace(string(out)))
}

// posterEnv is the poster's environment: who and where the user is, so it
// finds the app's settings. No test hook goes along: the app honours its
// hooks only in a Debug build driven by a UI test, which the poster never is.
func posterEnv() []string {
	var env []string
	for _, k := range []string{"HOME", "USER", "LOGNAME", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "PATH=/usr/bin:/bin")
}

func (m MacOS) osascript(ctx context.Context, n Notification) error {
	body := strings.ReplaceAll(n.Body, "\n", " – ")
	script := fmt.Sprintf("display notification %s with title %s", appleQuote(body), appleQuote(n.Title))
	cmd := m.Command
	if cmd == "" {
		cmd = "osascript"
	}
	if out, err := exec.CommandContext(ctx, cmd, "-e", script).CombinedOutput(); err != nil {
		return fmt.Errorf("osascript: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func appleQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	if r := []rune(s); len(r) > 240 {
		s = string(r[:239]) + "…"
	}
	return `"` + s + `"`
}

// Ntfy publishes to an ntfy topic URL. A Token is sent as a bearer token
// and wins over user info in the URL (which Go's client would send as
// Basic auth when no Authorization header is set).
type Ntfy struct {
	URL     string
	Details bool
	Token   string
	Client  *http.Client
}

func (*Ntfy) Name() string { return "ntfy" }

func (t *Ntfy) Send(ctx context.Context, n Notification) error {
	body := n.Short
	if t.Details {
		body = n.Body
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, strings.NewReader(body))
	if err != nil {
		return redactURLError(err)
	}
	req.Header.Set("Title", mime.QEncoding.Encode("utf-8", n.Title))
	req.Header.Set("Priority", n.Priority)
	if len(n.Tags) > 0 {
		req.Header.Set("Tags", strings.Join(n.Tags, ","))
	}
	if t.Token != "" {
		req.Header.Set("Authorization", "Bearer "+t.Token)
	}
	c := t.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return redactURLError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy: HTTP %d", resp.StatusCode)
	}
	return nil
}

// redactURLError hides the topic URL's credentials in an error of Go's
// HTTP client, which names the URL with its query (ntfy's ?auth=) and
// keeps a user name: the error goes to the log and to notify.test's result.
func redactURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = forge.Redact(ue.URL)
	}
	return err
}
