package tui

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
)

var update = flag.Bool("update", false, "rewrite docs/reference/tui-keys.md")

// keyCodes are the named keys the tests press, by their String() names.
var keyCodes = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
	"backspace": tea.KeyBackspace, "delete": tea.KeyDelete, "up": tea.KeyUp, "down": tea.KeyDown,
	"left": tea.KeyLeft, "right": tea.KeyRight, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"home": tea.KeyHome, "end": tea.KeyEnd, "f12": tea.KeyF12,
}

// keyMsg is the key event whose String() is s: a named key ("pgdown",
// "space"), one with modifiers ("ctrl+o", "alt+enter", "shift+tab"), or
// a rune.
func keyMsg(s string) (tea.KeyPressMsg, bool) {
	var k tea.Key
	rest := s
	for _, mod := range []struct {
		prefix string
		mod    tea.KeyMod
	}{{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift}} {
		if r, ok := strings.CutPrefix(rest, mod.prefix); ok && r != "" {
			k.Mod |= mod.mod
			rest = r
		}
	}
	if c, ok := keyCodes[rest]; ok {
		k.Code = c
		if c == tea.KeySpace && k.Mod == 0 {
			k.Text = " "
		}
	} else if r := []rune(rest); len(r) == 1 {
		k.Code = r[0]
		if k.Mod == 0 {
			k.Text = rest
		}
	} else {
		return tea.KeyPressMsg(k), false
	}
	msg := tea.KeyPressMsg(k)
	return msg, msg.String() == s
}

// kp is the key press whose String() is s, or text typed at once.
func kp(s string) tea.KeyPressMsg {
	if msg, ok := keyMsg(s); ok {
		return msg
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// countConn counts the calls a key makes: a refresh, a load and an action
// change nothing else the test can see.
type countConn struct {
	Conn
	n atomic.Int64
}

func (c *countConn) Call(ctx context.Context, method string, params, result any) error {
	c.n.Add(1)
	return c.Conn.Call(ctx, method, params, result)
}

// keyScene puts a model into a scope, on the gallery's staged data.
type keyScene struct {
	concept    bool
	archive    bool              // with archived workspaces
	data       func() []projSpec // nil: busyDay, or conceptDay with concept
	cols, rows int
	setup      func(t *testing.T, m *Model)
}

var keyScenes = map[keyScope]keyScene{
	scopeAnyView:  {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	scopeOverview: {concept: true, archive: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax") }},
	scopeBoard:    {concept: true, setup: func(t *testing.T, m *Model) { openBoard(m, "shop", "shop/round-tax") }},
	scopeGit:      {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "enter", "3") }},
	scopeActivity: {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "enter", "4") }},
	scopeDiff:     {cols: 80, rows: 16, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "d"); m.diffScroll = 3 }},
	scopeOptions:  {setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/checkout-v2"); key(t, m, "m", "j") }},
	// 120 × 14: a file's patch is taller than the right side.
	scopeHistory: {concept: true, data: rewindDay, cols: 120, rows: 14, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "d", "h") }},
	// 120 × 14: a commit's patch is taller than the right side.
	scopeTimeline:  {concept: true, data: rewindDay, cols: 120, rows: 14, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "d", "l") }},
	scopeTerminals: {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "t", "j") }},
	scopeSubagents: {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v") }},
	scopeSubagent:  {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v", "enter") }},
	// On the second of three questions, the cursor on its second option.
	scopeQuestion: {concept: true, data: questionsDay, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "a", "enter", "down") }},
	scopeBeside:   {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "v", "enter", "tab") }},
	scopeComposer: {setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/search-ui"); key(t, m, "p") }},
	scopeForm: {concept: true, setup: func(t *testing.T, m *Model) {
		pick(m, "board", "shop/round-tax")
		key(t, m, "N")
		formSettle(t, m)
	}},
	scopeConfirm: {concept: true, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "s") }},
	// 140 x 24: the plan is taller than the pager's body.
	scopePlan: {concept: true, data: planWindowDay, rows: 24, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/cart-tax"); key(t, m, "i") }},
	scopeWalk: {concept: true, data: toolOutDay, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O") }},
	// The pager over the npm run's 42 lines.
	scopeOutput:  {concept: true, data: toolOutDay, rows: 24, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "O", "enter", "enter") }},
	scopeRewind:  {concept: true, data: rewindDay, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "z") }},
	scopeOutline: {concept: true, data: outlineDay, setup: func(t *testing.T, m *Model) { pick(m, "inbox", "shop/round-tax"); key(t, m, "T") }},
	// 140 × 12: the eight tasks are taller than the pane.
	scopeTasks: {concept: true, data: tasksDay, rows: 12, setup: func(t *testing.T, m *Model) { pick(m, "board", "shop/cart-tax"); key(t, m, "L") }},
	// The pager over turn 4, whose reply is longer than the window.
	scopeTurn: {concept: true, data: outlineDay, rows: 20, setup: func(t *testing.T, m *Model) {
		pick(m, "inbox", "shop/round-tax")
		key(t, m, "T", "k", "k", "k", "k", "k", "k", "k", "k", "enter")
	}},
	scopeHelp: {cols: 80, rows: 24, setup: func(t *testing.T, m *Model) { key(t, m, "?") }},
	// 140 × 24: the archived pane's runs are taller than the pane.
	scopeArchived: {concept: true, archive: true, rows: 24, setup: func(t *testing.T, m *Model) { openArchivedRow(t, m, "shop", archTaxID) }},
	scopeRestore: {concept: true, archive: true, setup: func(t *testing.T, m *Model) {
		openArchivedRow(t, m, "shop", archTaxID)
		key(t, m, "R")
	}},
	scopePrune: {concept: true, archive: true, setup: func(t *testing.T, m *Model) { key(t, m, "W") }},
}

// keyPre readies a scope for a key that would do nothing in it as the
// scene leaves it (the top of a list, nothing attached).
var keyPre = map[string]func(t *testing.T, m *Model){
	"Inbox|space": func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax") },
	// M marks a row of Projects; esc has marks to clear.
	"Inbox|M": func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax") },
	// D purges the marked archives.
	"Inbox|D":   func(t *testing.T, m *Model) { openArchivedRow(t, m, "shop", archTaxID); markArch(t, m, archTaxID) },
	"Inbox|esc": func(t *testing.T, m *Model) { pick(m, "board", "shop/round-tax"); key(t, m, "M") },
	// The view a key shows is shown already: another first.
	"Inbox|1":      func(t *testing.T, m *Model) { key(t, m, "2") },
	"Board|2":      func(t *testing.T, m *Model) { key(t, m, "1") },
	"Git|3":        func(t *testing.T, m *Model) { key(t, m, "1") },
	"Activity|4":   func(t *testing.T, m *Model) { key(t, m, "1") },
	"subagents|k":  func(t *testing.T, m *Model) { key(t, m, "j") },
	"subagents|up": func(t *testing.T, m *Model) { key(t, m, "j") },
	"rewind|k":     func(t *testing.T, m *Model) { key(t, m, "j") },
	"rewind|up":    func(t *testing.T, m *Model) { key(t, m, "j") },
	"Git|k":        func(t *testing.T, m *Model) { key(t, m, "j") },
	"Git|up":       func(t *testing.T, m *Model) { key(t, m, "j") },
	"Activity|k":   func(t *testing.T, m *Model) { key(t, m, "j") },
	"Activity|up":  func(t *testing.T, m *Model) { key(t, m, "j") },
	// Activity starts on the lane's last event.
	"Activity|l":     func(t *testing.T, m *Model) { key(t, m, "h") },
	"Activity|right": func(t *testing.T, m *Model) { key(t, m, "h") },
	"composer|tab": func(t *testing.T, m *Model) {
		key(t, m, "esc")
		pick(m, "board", "shop/checkout-v2")
		key(t, m, "p")
		typeText(m, "/co")
	},
	"composer|ctrl+x":      func(t *testing.T, m *Model) { m.attachments = []string{"mock.png"} },
	"new workspace|ctrl+x": func(t *testing.T, m *Model) { m.attachments = []string{"mock.png"} },
	"new workspace|down":   func(t *testing.T, m *Model) { key(t, m, "tab") },
	"new workspace|ctrl+n": func(t *testing.T, m *Model) { key(t, m, "tab") },
	"new workspace|up":     func(t *testing.T, m *Model) { key(t, m, "tab", "down") },
	"new workspace|ctrl+p": func(t *testing.T, m *Model) { key(t, m, "tab", "down") },
	// The archived pane shows its last lines first: scrolled up, pgdown
	// goes back.
	"archived workspace|pgdown": func(t *testing.T, m *Model) { key(t, m, "pgup") },
	// History: the patch of the newest commit's first file, to scroll.
	"History in the diff|pgdown": func(t *testing.T, m *Model) { key(t, m, "enter", "j", "enter") },
	"History in the diff|pgup":   func(t *testing.T, m *Model) { key(t, m, "enter", "j", "enter", "pgdown") },
	"History in the diff|k":      func(t *testing.T, m *Model) { key(t, m, "j") },
	"History in the diff|up":     func(t *testing.T, m *Model) { key(t, m, "j") },
	// The Timeline: the patch of tax.ts's newest commit, to scroll.
	"Timeline in the diff|pgdown": func(t *testing.T, m *Model) { key(t, m, "j", "j", "enter") },
	"Timeline in the diff|pgup":   func(t *testing.T, m *Model) { key(t, m, "j", "j", "enter", "pgdown") },
	"Timeline in the diff|k":      func(t *testing.T, m *Model) { key(t, m, "j") },
	"Timeline in the diff|up":     func(t *testing.T, m *Model) { key(t, m, "j") },
	// The walk starts on the newest call: up first, and a call open to close.
	"tool calls|j":    func(t *testing.T, m *Model) { key(t, m, "k") },
	"tool calls|down": func(t *testing.T, m *Model) { key(t, m, "k") },
	"tool calls|h":    func(t *testing.T, m *Model) { key(t, m, "enter") },
	"tool calls|left": func(t *testing.T, m *Model) { key(t, m, "enter") },
	// The pager starts at the top.
	"tool output|k":    func(t *testing.T, m *Model) { key(t, m, "j") },
	"tool output|up":   func(t *testing.T, m *Model) { key(t, m, "j") },
	"tool output|b":    func(t *testing.T, m *Model) { key(t, m, "j") },
	"tool output|pgup": func(t *testing.T, m *Model) { key(t, m, "j") },
	"tool output|g":    func(t *testing.T, m *Model) { key(t, m, "j") },
	// b cycles the purge section's age: it is on first.
	"prune|b": func(t *testing.T, m *Model) { key(t, m, "u") },
	// The outline opens on its newest turn, which has no headings: up first
	// (k and up are then moves, h and left step out of a heading).
	"outline|j":     func(t *testing.T, m *Model) { key(t, m, "k") },
	"outline|down":  func(t *testing.T, m *Model) { key(t, m, "k") },
	"outline|h":     func(t *testing.T, m *Model) { key(t, m, "k", "k", "k", "k", "k", "k", "k", "k", "l") },
	"outline|left":  func(t *testing.T, m *Model) { key(t, m, "k", "k", "k", "k", "k", "k", "k", "k", "l") },
	"outline|l":     func(t *testing.T, m *Model) { key(t, m, "k", "k", "k", "k", "k", "k", "k", "k") },
	"outline|right": func(t *testing.T, m *Model) { key(t, m, "k", "k", "k", "k", "k", "k", "k", "k") },
	// The list opens at its top: down first.
	"tasks|k":  func(t *testing.T, m *Model) { key(t, m, "j") },
	"tasks|up": func(t *testing.T, m *Model) { key(t, m, "j") },
	// The pager starts at the top.
	"a turn of the outline|k":    func(t *testing.T, m *Model) { key(t, m, "j") },
	"a turn of the outline|up":   func(t *testing.T, m *Model) { key(t, m, "j") },
	"a turn of the outline|b":    func(t *testing.T, m *Model) { key(t, m, "j") },
	"a turn of the outline|pgup": func(t *testing.T, m *Model) { key(t, m, "j") },
	"a turn of the outline|g":    func(t *testing.T, m *Model) { key(t, m, "j") },
	// Enter does nothing in the pager but in the reason line.
	"plan|enter": func(t *testing.T, m *Model) { key(t, m, "x") },
}

func init() {
	for _, k := range []string{"k", "up", "h", "left"} {
		keyPre["Inbox|"+k] = func(t *testing.T, m *Model) { key(t, m, "j") }
	}
	for _, k := range []string{"k", "up", "b", "pgup", "g"} {
		keyPre["help|"+k] = func(t *testing.T, m *Model) { m.helpScroll = 3 }
		keyPre["plan|"+k] = func(t *testing.T, m *Model) { m.plan.scroll = 3 }
	}
}

// scopeModel is a model in the scope sc, ready for the key k.
func scopeModel(t *testing.T, sc keyScope, k string) (*Model, *countConn) {
	t.Helper()
	ks, ok := keyScenes[sc]
	if !ok {
		t.Fatalf("no key scene for scope %q", sc)
	}
	g := &galleryConn{events: make(chan api.Event)}
	data := busyDay
	if ks.concept {
		data = conceptDay
	}
	if ks.data != nil {
		data = ks.data
	}
	g.load(data())
	if ks.concept {
		g.loadConcept()
	}
	if ks.archive {
		g.loadArchive()
	}
	c := &countConn{Conn: g}
	m := newTestModel(func() (Conn, error) { return c, nil })
	m.Update(tea.WindowSizeMsg{Width: cmp.Or(ks.cols, 140), Height: cmp.Or(ks.rows, 40)})
	drive(t, m, m.Init(), 0)
	ks.setup(t, m)
	if pre := keyPre[string(sc)+"|"+k]; pre != nil {
		pre(t, m)
	}
	drive(t, m, m.afterSelection(), 0)
	m.flash, m.flashErr = "", false
	return m, c
}

// fingerprint is the model as far as a key can change it, with the calls
// made so far.
func fingerprint(m *Model, c *countConn) string {
	var b strings.Builder
	fmt.Fprintf(&b, "view=%v/%v scope=%q mode=%v sel=%d/%d diff=%d/%d help=%d flash=%q confirm=%q calls=%d attach=%v/%v text=%q/%q folded=%v marks=%d",
		m.view, m.prevView, m.scope, m.mode, m.sel, m.boardSel, m.diffScroll, m.diffCur, m.helpScroll, m.flash, m.confirmText,
		c.n.Load(), m.attachments, m.attaching, m.ta.Value(), m.input.Value(), m.folded, len(m.marks))
	if p := m.picker; p != nil {
		fmt.Fprintf(&b, " picker=%d", p.cur)
		for _, r := range p.rows {
			fmt.Fprintf(&b, ",%d", r.idx)
		}
	}
	if p := m.terms; p != nil {
		fmt.Fprintf(&b, " terms=%d", p.sel)
	}
	if l := m.subs; l != nil {
		fmt.Fprintf(&b, " subs=%s/%v", l.selID, m.subTimeline)
	}
	if f := m.focus; f != nil {
		fmt.Fprintf(&b, " focus=%s/%v/%v/%v", f.agent.ID, f.stack, f.wsSide, f.wide)
	}
	if f := m.form; f != nil {
		fmt.Fprintf(&b, " form=%s/%d/%d/%v/%v", f.place, f.pi, f.bsel, f.picking, f.chosen != nil)
	}
	if r := m.rew; r != nil {
		fmt.Fprintf(&b, " rewind=%d/%v/%d", r.sel, r.choosing, r.choice)
	}
	if p := m.plan; p != nil {
		fmt.Fprintf(&b, " plan=%s/%d", p.ref, p.scroll)
	}
	if o := m.outl; o != nil {
		fmt.Fprintf(&b, " outline=%d/%d", o.selNum, o.selHead)
	}
	if t := m.tasks; t != nil {
		fmt.Fprintf(&b, " tasks=%s/%d", t.ref, t.top)
	}
	if w := m.walk; w != nil {
		fmt.Fprintf(&b, " walk=%s/%s", w.ref, w.sel)
	}
	for sid, byCall := range m.toolOuts {
		for id, o := range byCall {
			fmt.Fprintf(&b, " out=%s/%s/%v/%v", sid, id, o.open, o.loaded)
		}
	}
	if r := m.diffRail; r != nil {
		fmt.Fprintf(&b, " rail=%d", r.at)
	}
	if g := m.git; g != nil {
		fmt.Fprintf(&b, " git=%d/%s/%d", g.sel, g.selKey, g.top)
	}
	if h := m.hist; h != nil {
		fmt.Fprintf(&b, " hist=%s/%s/%s/%s/%v/%d/%v/%d", h.repo, h.scope, h.sel, h.open, h.pane != nil, h.scroll, h.narrowPatch, len(h.data.Commits))
	}
	if l := m.tl; l != nil {
		fmt.Fprintf(&b, " tl=%s/%s/%s/%v/%d/%v/%d", l.repo, l.path, l.sel, l.pane != nil, l.scroll, l.narrowPatch, len(l.data.Entries))
	}
	if a := m.act; a != nil {
		fmt.Fprintf(&b, " act=%+v/%v", a.sel, a.rng)
	}
	if f := m.qf; f != nil {
		fmt.Fprintf(&b, " question=%d/%d/%v/%v/%v/%q", f.step, f.cursor, f.picks, f.texts, f.editing, f.err)
	}
	fmt.Fprintf(&b, " archOpen=%v", m.archOpen)
	if it, ok := m.selectedAny(); ok && it.archived && m.archPanes[it.wsID] != nil {
		p := m.archPanes[it.wsID]
		fmt.Fprintf(&b, " arch=%d/%d", p.scroll, len(p.sessions))
	}
	if r := m.restore; r != nil {
		fmt.Fprintf(&b, " restore=%s/%s/%q", r.name, r.editing, r.prompt)
	}
	if p := m.prune; p != nil {
		fmt.Fprintf(&b, " prune=%d/%v/%v/%d/%v", p.age, p.stop, p.purge, p.purgeAge, p.report != nil)
	}
	return b.String()
}

// press sends one key and runs what it returns; quit reports tea.Quit.
func press(t *testing.T, m *Model, msg tea.KeyPressMsg) (quit bool) {
	t.Helper()
	_, cmd := m.Update(msg)
	quit = cmd != nil && reflect.ValueOf(cmd).Pointer() == reflect.ValueOf(tea.Quit).Pointer()
	drive(t, m, cmd, 0)
	return quit
}

// Every key in the table does something in each of its scopes, where a
// key nobody binds does nothing: a row for a key that lost its case fails.
func TestKeysAreHandled(t *testing.T) {
	unbound := kp("f12")
	for sc := range keyScenes {
		if sc == scopeHelp || sc == scopeConfirm { // any other key closes them
			continue
		}
		m, c := scopeModel(t, sc, "")
		before := fingerprint(m, c)
		if quit := press(t, m, unbound); quit || fingerprint(m, c) != before {
			t.Errorf("%s: an unbound key changed the model:\n%s\n%s", sc, before, fingerprint(m, c))
		}
	}
	for _, r := range keyTable {
		for _, sc := range r.scopes {
			for _, k := range r.keys {
				msg, ok := keyMsg(k)
				if !ok || msg.String() != k {
					t.Errorf("%s %q: no key event names it", sc, k)
					continue
				}
				m, c := scopeModel(t, sc, k)
				before := fingerprint(m, c)
				if quit := press(t, m, msg); !quit && fingerprint(m, c) == before {
					t.Errorf("%s: %q (%s) did nothing:\n%s", sc, k, r.what, before)
				}
			}
		}
	}
}

// handlerScopes are the functions that take keys, and the scopes whose
// rows name them.
var handlerScopes = map[string][]keyScope{
	"updateKey":            {scopeAnyView, scopeOverview, scopeBoard, scopeDiff},
	"diffViewKey":          {scopeDiff},
	"frameViewKey":         {scopeOverview, scopeBoard},
	"plannerKey":           {scopeOverview},
	"historyKey":           {scopeHistory},
	"timelineKey":          {scopeTimeline},
	"frameKey":             inViews,
	"gitKey":               {scopeGit},
	"activityKey":          {scopeActivity},
	"helpKey":              {scopeHelp},
	"sessionKey":           inList,
	"decideKey":            inList,
	"agentKey":             inList,
	"workspaceKey":         inList,
	"wsProposalKey":        inList,
	"plannerProposal":      inList,
	"startKey":             {scopeOptions},
	"pickerKey":            {scopeOptions},
	"termsKey":             {scopeTerminals},
	"questionKey":          {scopeQuestion},
	"questionSyntheticKey": {scopeQuestion},
	"subsKey":              {scopeSubagents},
	"focusKey":             {scopeSubagent},
	"besideKey":            {scopeBeside},
	"rewindKey":            {scopeRewind},
	"outlineKey":           {scopeOutline},
	"tasksKey":             {scopeTasks},
	"turnKey":              {scopeTurn},
	"planKey":              {scopePlan},
	"walkKey":              {scopeWalk},
	"outKey":               {scopeOutput},
	"argsKey":              {scopePlan},
	"formKey":              {scopeForm},
	"nameKey":              {scopeForm},
	"updateInput":          {scopeComposer, scopeForm, scopeConfirm},
	"archivedKey":          {scopeOverview, scopeArchived},
	"restoreKey":           {scopeRestore},
	"pruneKey":             {scopePrune},
}

// notInHelp are keys handlers take that help leaves out, by handler.
var notInHelp = map[string][]string{
	// p in one subagent only says that you can't write to a subagent.
	"focusKey": {"p"},
	// Editing a name: backspace is text editing, not a command.
	"nameKey": {"backspace"},
	// Typing into the question's free text: text editing, and ctrl+c quits
	// as everywhere.
	"questionKey": {"ctrl+c", "backspace", "ctrl+u"},
}

// packageFiles parses the package's non-test files.
func packageFiles(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return fset, files
}

// isKeyExpr: key, or k.String().
func isKeyExpr(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name == "key"
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "String" || len(e.Args) != 0 {
			return false
		}
		x, ok := sel.X.(*ast.Ident)
		return ok && x.Name == "k"
	}
	return false
}

func stringLit(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

// caseKeys lists, by function, the key strings its switches on the key
// and its comparisons with it name.
func caseKeys(files []*ast.File) map[string][]string {
	out := map[string][]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			add := func(e ast.Expr) {
				if s, ok := stringLit(e); ok && !slices.Contains(out[name], s) {
					out[name] = append(out[name], s)
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SwitchStmt:
					if n.Tag == nil || !isKeyExpr(n.Tag) {
						return true
					}
					for _, st := range n.Body.List {
						for _, e := range st.(*ast.CaseClause).List {
							add(e)
						}
					}
				case *ast.BinaryExpr:
					if n.Op != token.EQL && n.Op != token.NEQ {
						return true
					}
					if isKeyExpr(n.X) {
						add(n.Y)
					} else if isKeyExpr(n.Y) {
						add(n.X)
					}
				}
				return true
			})
		}
	}
	return out
}

// Every key a handler takes has a row in one of the handler's scopes, or
// is in notInHelp with a reason: a new case without a help row fails.
func TestEveryCaseHasARow(t *testing.T) {
	_, files := packageFiles(t)
	found := caseKeys(files)
	for fn, keys := range found {
		scopes, ok := handlerScopes[fn]
		if !ok {
			t.Errorf("%s takes keys %q but is not in handlerScopes", fn, keys)
			continue
		}
		for _, k := range keys {
			if slices.Contains(notInHelp[fn], k) {
				continue
			}
			if !slices.ContainsFunc(keyTable, func(r keyRow) bool {
				return r.has(k) && slices.ContainsFunc(scopes, r.in)
			}) {
				t.Errorf("%s takes %q, but no row of %v has it: add one to keyTable (or to notInHelp, with why)", fn, k, scopes)
			}
		}
	}
	for fn, keys := range notInHelp {
		for _, k := range keys {
			if !slices.Contains(found[fn], k) {
				t.Errorf("notInHelp lists %q for %s, which no longer takes it", k, fn)
			}
		}
	}
	for fn := range handlerScopes {
		if _, ok := found[fn]; !ok {
			t.Errorf("handlerScopes names %s, which takes no keys", fn)
		}
	}
}

// Every hint a footer asks for has a row with a hint: hint(scope, "key"),
// hints(scope, "key", …), and closures that call hint with a fixed scope.
func TestHintsHaveRows(t *testing.T) {
	fs, files := packageFiles(t)
	scopes := map[string]keyScope{} // scopeX → its value
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, sp := range g.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i < len(vs.Values) && strings.HasPrefix(n.Name, "scope") {
						if s, ok := stringLit(vs.Values[i]); ok {
							scopes[n.Name] = keyScope(s)
						}
					}
				}
			}
		}
	}
	check := func(pos token.Pos, fset *token.FileSet, sc keyScope, k string) {
		if !slices.ContainsFunc(keyTable, func(r keyRow) bool { return r.foot != "" && r.in(sc) && r.has(k) }) {
			t.Errorf("%s: no row of %s has %q with a hint", fset.Position(pos), sc, k)
		}
	}
	calls := 0
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			aliases := map[string]keyScope{} // k := func(key string, …) { return hint(scopeX, key, …) }
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
					if lit, ok := as.Rhs[0].(*ast.FuncLit); ok && len(lit.Body.List) == 1 {
						if ret, ok := lit.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
							if c, ok := ret.Results[0].(*ast.CallExpr); ok && len(c.Args) > 0 {
								if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "hint" {
									if sc, ok := c.Args[0].(*ast.Ident); ok {
										aliases[as.Lhs[0].(*ast.Ident).Name] = scopes[sc.Name]
									}
								}
							}
						}
					}
				}
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				id, ok := c.Fun.(*ast.Ident)
				if !ok {
					return true
				}
				if sc, ok := aliases[id.Name]; ok && len(c.Args) > 0 {
					if k, ok := stringLit(c.Args[0]); ok {
						calls++
						check(c.Pos(), fs, sc, k)
					}
					return true
				}
				if (id.Name != "hint" && id.Name != "hints") || len(c.Args) < 2 {
					return true
				}
				scID, ok := c.Args[0].(*ast.Ident)
				if !ok {
					return true
				}
				sc, ok := scopes[scID.Name]
				if !ok && !strings.HasPrefix(scID.Name, "scope") {
					return true // hints passing its own parameter on
				}
				if !ok {
					t.Errorf("%s: %s is not a scope", fs.Position(c.Pos()), scID.Name)
					return true
				}
				args := c.Args[1:]
				if id.Name == "hint" {
					args = args[:1] // the rest are words
				}
				for _, a := range args {
					if k, ok := stringLit(a); ok {
						calls++
						check(c.Pos(), fs, sc, k)
					}
				}
				return true
			})
			return false
		})
	}
	if calls < 30 {
		t.Fatalf("found only %d hint calls: the test no longer sees them", calls)
	}
}

// The table is whole: every row has keys, words and scopes, and a
// section's rows stand together.
func TestKeyTable(t *testing.T) {
	seen := map[string]bool{}
	last := ""
	for _, r := range keyTable {
		if r.show == "" || r.what == "" || len(r.keys) == 0 || len(r.scopes) == 0 || r.section == "" {
			t.Errorf("incomplete row %+v", r)
		}
		if r.section != last && seen[r.section] {
			t.Errorf("section %q is split; its rows must stand together", r.section)
		}
		seen[r.section], last = true, r.section
		for _, sc := range r.scopes {
			if _, ok := keyScenes[sc]; !ok {
				t.Errorf("%q: scope %q has no key scene", r.show, sc)
			}
		}
	}
}

// keyReference is docs/reference/tui-keys.md, from keyTable.
func keyReference() string {
	var b strings.Builder
	b.WriteString("# sulky ui: keys\n\n")
	b.WriteString("Generated from internal/tui/keys.go by `go test ./internal/tui -run TestTUIKeys -update`; do not edit.\n")
	b.WriteString("\n`?` in `sulky ui` shows the same table.\n")
	for _, sec := range keySections() {
		b.WriteString("\n## " + sec + "\n\n| Keys | What | Where |\n|---|---|---|\n")
		for _, r := range keyTable {
			if r.section != sec {
				continue
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", r.show, r.what, r.where())
		}
	}
	return b.String()
}

// docs/reference/tui-keys.md is the table as it is; -update rewrites it.
func TestTUIKeys(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "reference", "tui-keys.md")
	want := keyReference()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s is stale: run go test ./internal/tui -run TestTUIKeys -update", path)
	}
}

// ? opens help from the diff with its keys first, closes back to the
// diff, and esc then leaves the diff as before.
func TestHelpFromAView(t *testing.T) {
	m, _ := scopeModel(t, scopeDiff, "")
	key(t, m, "?")
	if lines, _ := m.helpPage(); m.view != viewHelp || !strings.Contains(lines[1], "Diff") {
		t.Fatalf("help from the diff must start with its keys: %q", lines[:2])
	}
	key(t, m, "x")
	if m.view != viewDiff {
		t.Fatalf("help went back to view %v, not the diff", m.view)
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatalf("esc in the diff went to view %v after help", m.view)
	}
}
