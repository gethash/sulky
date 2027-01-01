package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
)

// A daemon on another machine takes what does not fit as content by
// upload (board 932): one line per file with its bar, ↩ while they run
// holds the message, and the prompt carries the paths the daemon returned.

// upConn is a daemon that takes uploads: it names each file as the daemon
// would, can refuse a begin, and holds a put at an offset until released.
type upConn struct {
	*fakeConn
	umu     sync.Mutex
	n       int
	files   map[string]*upFile // by upload id
	refuse  map[string]error   // by file name: what upload.begin answers
	gates   map[string]*upGate // by file name
	aborted []string           // ids of the uploads upload.abort dropped
	// created: the workspaces workspace.create made (by ref); a dry run
	// answers the name without making one.
	created []string
}

type upFile struct {
	name string
	size int64
	got  int64
}

// upGate holds the puts of a file at or after offset until open is closed,
// then fails them with err, if one is set.
type upGate struct {
	offset int64
	open   chan struct{}
	err    error
}

const upBase = "/home/berk/.sulky/worktrees/shop/feat/.sulky/uploads/"

func (c *upConn) Call(ctx context.Context, method string, params, result any) error {
	if method == api.MWorkspaceCreate {
		return c.create(ctx, params.(api.WorkspaceCreateParams), result.(*store.Workspace))
	}
	if !strings.HasPrefix(method, "upload.") {
		return c.fakeConn.Call(ctx, method, params, result)
	}
	if err := c.fakeConn.Call(ctx, method, params, nil); err != nil { // logs the call, and a test's failure
		return err
	}
	switch method {
	case api.MUploadBegin:
		p := params.(api.UploadBeginParams)
		c.umu.Lock()
		defer c.umu.Unlock()
		if err := c.refuse[p.Name]; err != nil {
			return err
		}
		c.n++
		id := fmt.Sprintf("u%d", c.n)
		c.files[id] = &upFile{name: p.Name, size: p.Size}
		*result.(*api.UploadBeginResult) = api.UploadBeginResult{ID: id, Chunk: api.UploadChunk, Max: 200 << 20, Free: 1 << 30}
	case api.MUploadPut:
		p := params.(api.UploadPutParams)
		c.umu.Lock()
		f, g := c.files[p.ID], c.gates[c.files[p.ID].name]
		c.umu.Unlock()
		if g != nil && p.Offset >= g.offset {
			select {
			case <-g.open:
			case <-ctx.Done():
				return ctx.Err()
			}
			if g.err != nil {
				return g.err
			}
		}
		c.umu.Lock()
		f.got += int64(len(p.Data))
		c.umu.Unlock()
	case api.MUploadCommit:
		p := params.(api.UploadCommitParams)
		c.umu.Lock()
		defer c.umu.Unlock()
		f := c.files[p.ID]
		rel := ".sulky/uploads/" + p.ID + "-" + f.name
		*result.(*api.UploadCommitResult) = api.UploadCommitResult{Path: upBase + p.ID + "-" + f.name, Relative: rel, Name: f.name, Size: f.got}
	case api.MUploadAbort:
		c.umu.Lock()
		c.aborted = append(c.aborted, params.(api.UploadAbortParams).ID)
		c.umu.Unlock()
	}
	return nil
}

// create answers workspace.create as the daemon does for a new worktree of
// shop: the dry run names it from the prompt, the real one adds its row to
// the board.
func (c *upConn) create(ctx context.Context, q api.WorkspaceCreateParams, res *store.Workspace) error {
	if err := c.fakeConn.Call(ctx, api.MWorkspaceCreate, q, nil); err != nil {
		return err
	}
	name := q.Name
	if name == "" {
		name = "compare-notes"
	}
	w := store.Workspace{ID: "w9", ProjectID: q.Project, Name: name, Kind: "worktree", State: store.WSReady}
	*res = w
	if q.DryRun {
		return nil
	}
	c.umu.Lock()
	c.created = append(c.created, w.Ref())
	c.umu.Unlock()
	c.fakeConn.mu.Lock()
	defer c.fakeConn.mu.Unlock()
	st := c.fakeConn.data[api.MStatus].(api.StatusResult)
	st.Rows = append(slices.Clone(st.Rows), api.BoardRow{Project: store.Project{ID: q.Project, Name: "Shop"}, Workspace: w})
	c.fakeConn.data[api.MStatus] = st
	return nil
}

func (c *upConn) abortedIDs() []string {
	c.umu.Lock()
	defer c.umu.Unlock()
	return append([]string(nil), c.aborted...)
}

// hold makes the puts of a file wait at offset until release.
func (c *upConn) hold(name string, offset int64, err error) *upGate {
	g := &upGate{offset: offset, open: make(chan struct{}), err: err}
	c.umu.Lock()
	c.gates[name] = g
	c.umu.Unlock()
	return g
}

// pump runs the commands of a model on goroutines, as Bubble Tea does,
// and feeds their messages back: a test that holds an upload midway
// cannot use drive, which waits for every command to finish.
type pump struct {
	t    *testing.T
	m    *Model
	msgs chan tea.Msg
}

func (p *pump) run(cmd tea.Cmd) {
	if cmd == nil || blocks(cmd) {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				p.run(c)
			}
		default:
			p.msgs <- msg
		}
	}()
}

func (p *pump) key(k string) {
	p.t.Helper()
	_, cmd := p.m.Update(kp(k))
	p.run(cmd)
}

// attach adds a file through the path line, as ctrl+o does.
func (p *pump) attach(path string) {
	p.t.Helper()
	p.key("ctrl+o")
	typeText(p.m, path)
	p.key("enter")
}

// until feeds messages to the model until ok holds.
func (p *pump) until(what string, ok func() bool) {
	p.t.Helper()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond) // a command may end without a message (a delete)
	defer tick.Stop()
	for !ok() {
		select {
		case msg := <-p.msgs:
			_, cmd := p.m.Update(msg)
			p.run(cmd)
		case <-tick.C:
		case <-deadline:
			p.t.Fatalf("timed out waiting for %s:\n%s", what, ansi.Strip(p.m.render()))
		}
	}
}

// upModel is the board of a daemon on another machine (devbox) that takes
// uploads and answers system.check as given.
func upModel(t *testing.T, check api.SystemCheckResult) (*Model, *upConn, *pump) {
	t.Helper()
	f := fixture()
	f.data[api.MVersion] = api.VersionResult{API: api.Version, MachineID: "there", Home: "/home/berk"}
	check.Host, check.MachineID = "devbox", "there"
	f.data[api.MSystemCheck] = check
	c := &upConn{fakeConn: f, files: map[string]*upFile{}, refuse: map[string]error{}, gates: map[string]*upGate{}}
	m := New(func() (Conn, error) { return c, nil }, nil, OtherSocket())
	m.after = testAfter
	m.now = func() time.Time { return galleryNow }
	m.machine.localID = func() string { return "here" }
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	drive(t, m, m.Init(), 0)
	return m, c, &pump{t: t, m: m, msgs: make(chan tea.Msg, 64)}
}

// upSetup is the composer of shop/feat on devbox, a daemon on another
// machine that takes uploads, with "compare" typed.
func upSetup(t *testing.T) (*Model, *upConn, *pump) {
	t.Helper()
	m, c, p := upModel(t, api.SystemCheckResult{})
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	typeText(m, "compare")
	return m, c, p
}

// mkfile writes a file of size bytes (sparse) and returns its path.
func mkfile(t *testing.T, dir, name string, size int64, head string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, size); err != nil {
		t.Fatal(err)
	}
	return p
}

func tooLarge(name string, size, limit int64) error {
	return &api.Error{Code: api.CodeApp, Message: name + " is over the limit", Msg: msg.New(msg.UploadTooLarge, "name", name, "size", fmt.Sprint(size), "limit", fmt.Sprint(limit))}
}

// A file that goes as content shows its kind and size; a large one has its
// line with a bar, the percent and the bytes sent; a refused one has the
// red dot and what the daemon said; the foot says what ↩ waits for.
func TestUploadLines(t *testing.T) {
	dir := t.TempDir()
	m, c, p := upSetup(t)
	note := mkfile(t, dir, "note.txt", 6, "hello\n")
	logf := mkfile(t, dir, "build.log", 6<<20, "")
	pdf := mkfile(t, dir, "invoice.pdf", 14, "%PDF-1.7\n\x00\x01")
	dump := mkfile(t, dir, "dump.sql", 6<<20, "")
	c.refuse["dump.sql"] = tooLarge("dump.sql", 412<<20, 200<<20)
	c.hold("build.log", 2<<20, nil) // stops after two chunks
	c.hold("invoice.pdf", 0, nil)
	for _, f := range []string{note, logf, pdf, dump} {
		p.attach(f)
	}
	p.until("a bar and the refusal", func() bool {
		return m.attPlan[1].up.sent > 0 && m.attPlan[3].up.err != ""
	})
	v := ansi.Strip(m.render())
	for _, want := range []string{
		"note.txt    text · 6 B",
		"build.log   ━",
		"┄",
		" %  ",
		" of 6.0 MB",
		"invoice.pdf ┄┄┄┄┄┄┄┄┄┄┄┄  0 %  0 of 14 B",
		"● dump.sql over devbox's 200 MB limit · 412 MB",
		"enter send   waits for 2 uploads · ctrl+x removes a file · esc cancel",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("composer lacks %q:\n%s", want, v)
		}
	}
	if len(c.find(api.MSessionPrompt)) != 0 {
		t.Fatal("nothing is sent yet")
	}
}

// ↩ while uploads run locks the text and holds the message; esc takes it
// back; the message goes by itself when the last upload commits, with the
// path the daemon returned.
func TestUploadHoldsTheMessage(t *testing.T) {
	dir := t.TempDir()
	m, c, p := upSetup(t)
	note := mkfile(t, dir, "note.txt", 6, "hello\n")
	logf := mkfile(t, dir, "build.log", 6<<20, "")
	g := c.hold("build.log", 2<<20, nil)
	p.attach(note)
	p.attach(logf)
	p.until("the upload to start", func() bool { return m.attPlan[1].up.sent > 0 })

	p.key("enter")
	if m.sendHold == nil {
		t.Fatal("↩ must hold the message while an upload runs")
	}
	v := ansi.Strip(m.render())
	for _, want := range []string{"sending when uploads finish…", "sends when the last upload commits · esc takes the message back"} {
		if !strings.Contains(v, want) {
			t.Errorf("held composer lacks %q:\n%s", want, v)
		}
	}
	typeText(m, "zzz") // the text is locked
	p.key("x")
	if got := m.ta.Value(); got != "compare" {
		t.Fatalf("the locked text changed: %q", got)
	}

	p.key("esc") // takes the message back; the upload goes on
	if m.sendHold != nil || m.mode != inputPrompt {
		t.Fatalf("esc must give the text back (hold %v, mode %v)", m.sendHold, m.mode)
	}
	if v := ansi.Strip(m.render()); strings.Contains(v, "sending when uploads finish") {
		t.Fatalf("the hold's line stayed:\n%s", v)
	}

	p.key("enter")
	if m.sendHold == nil {
		t.Fatal("held again")
	}
	close(g.open)
	deadline := time.Now().Add(5 * time.Second)
	for len(c.find(api.MSessionPrompt)) == 0 {
		select {
		case msg := <-p.msgs:
			_, cmd := m.Update(msg)
			p.run(cmd)
		case <-time.After(time.Until(deadline)):
			t.Fatalf("the message never went:\n%s", ansi.Strip(m.render()))
		}
	}
	prompt := lastCall(c.fakeConn, api.MSessionPrompt)
	for _, want := range []string{`"text":"compare"`, `"path":"` + upBase + "u1-build.log" + `"`, `"name":"note.txt"`} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %s:\n%.500s", want, prompt)
		}
	}
	if m.mode != inputNone {
		t.Fatal("the composer closes when the message goes")
	}
}

// With every upload through, ↩ sends at once.
func TestUploadedSendsAtOnce(t *testing.T) {
	m, c, p := upSetup(t)
	pdf := mkfile(t, t.TempDir(), "invoice.pdf", 14, "%PDF-1.7\n\x00\x01")
	p.attach(pdf)
	p.until("the upload to commit", func() bool { return m.attPlan[0].up.res != nil })
	if v := ansi.Strip(m.render()); !strings.Contains(v, "invoice.pdf 14 B · uploaded") {
		t.Fatalf("committed line:\n%s", v)
	}
	if v := ansi.Strip(m.render()); strings.Contains(v, "waits for") {
		t.Fatalf("nothing is left to wait for:\n%s", v)
	}
	key(t, m, "enter")
	if prompt := lastCall(c.fakeConn, api.MSessionPrompt); !strings.Contains(prompt, `"path":"`+upBase+`u1-invoice.pdf"`) {
		t.Fatalf("prompt: %s", prompt)
	}
}

// An upload that fails while the message waits gives the text back with
// the reason: a message must not leave without a file waited for.
func TestUploadFailsWhileHeld(t *testing.T) {
	m, c, p := upSetup(t)
	logf := mkfile(t, t.TempDir(), "build.log", 6<<20, "")
	g := c.hold("build.log", 2<<20, errors.New("daemon connection closed"))
	p.attach(logf)
	p.until("the upload to start", func() bool { return m.attPlan[0].up.sent > 0 })
	p.key("enter")
	close(g.open)
	p.until("the hold to end", func() bool { return m.sendHold == nil && m.flash != "" })
	v := ansi.Strip(m.render())
	for _, want := range []string{"● build.log daemon connection closed", "build.log did not go to devbox – daemon connection closed"} {
		if !strings.Contains(v, want) {
			t.Errorf("composer lacks %q:\n%s", want, v)
		}
	}
	if len(c.find(api.MSessionPrompt)) != 0 {
		t.Fatal("the message must not go without the file")
	}
	// Sent anyway, the failed file stays here.
	key(t, m, "enter")
	if prompt := lastCall(c.fakeConn, api.MSessionPrompt); prompt == "" || strings.Contains(prompt, "build.log") {
		t.Fatalf("prompt: %q", prompt)
	}
}

// ctrl+x takes the last file away and its upload stops (the daemon drops
// what it holds); esc stops all of them.
func TestUploadRemoved(t *testing.T) {
	dir := t.TempDir()
	m, c, p := upSetup(t)
	c.hold("a.log", 1<<20, nil)
	c.hold("b.log", 1<<20, nil)
	p.attach(mkfile(t, dir, "a.log", 6<<20, ""))
	p.attach(mkfile(t, dir, "b.log", 6<<20, ""))
	p.until("both to start", func() bool { return m.attPlan[0].up.sent > 0 && m.attPlan[1].up.sent > 0 })
	p.key("ctrl+x")
	if len(m.attachments) != 1 || len(m.attPlan) != 1 || m.attPlan[0].name != "a.log" {
		t.Fatalf("ctrl+x must remove the last file: %v", m.attachments)
	}
	p.until("b.log's upload to be dropped", func() bool { return len(c.abortedIDs()) == 1 })
	p.key("esc")
	p.until("a.log's upload to be dropped", func() bool { return len(c.abortedIDs()) == 2 })
	if m.mode != inputNone {
		t.Fatal("esc closes the composer")
	}
}

// A folder is packed into a tar, uploaded, and the prompt says how to
// unpack it, as the CLI's does.
func TestUploadFolder(t *testing.T) {
	dir := t.TempDir()
	shots := filepath.Join(dir, "shots")
	if err := os.Mkdir(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	mkfile(t, shots, "a.png", 100, "x")
	mkfile(t, shots, "b.png", 100, "y")
	m, c, p := upSetup(t)
	p.attach(shots)
	p.until("the folder to commit", func() bool { return m.attPlan[0].up != nil && m.attPlan[0].up.res != nil })
	key(t, m, "enter")
	prompt := lastCall(c.fakeConn, api.MSessionPrompt)
	for _, want := range []string{`"path":"` + upBase + `u1-shots.tar"`, "The folder shots is attached as the tar archive .sulky/uploads/u1-shots.tar"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %s:\n%.600s", want, prompt)
		}
	}
	for _, f := range c.files {
		if f.name != "shots.tar" {
			t.Errorf("uploaded %s", f.name)
		}
	}
}

// What uploaded stays uploaded when the prompt did not go out: the draft
// comes back with its files, and nothing goes to the daemon twice.
func TestUploadSurvivesAFailedSend(t *testing.T) {
	m, c, p := upSetup(t)
	pdf := mkfile(t, t.TempDir(), "invoice.pdf", 14, "%PDF-1.7\n\x00\x01")
	p.attach(pdf)
	p.until("the upload to commit", func() bool { return m.attPlan[0].up.res != nil })
	c.fail = func(method, _ string) error {
		if method == api.MSessionPrompt {
			return errors.New("agent is gone")
		}
		return nil
	}
	key(t, m, "enter")
	if m.mode != inputPrompt || len(m.attPlan) != 1 || m.attPlan[0].up == nil || m.attPlan[0].up.res == nil {
		t.Fatalf("the draft must come back with its upload (mode %v, plan %+v)", m.mode, m.attPlan)
	}
	c.fail = nil
	key(t, m, "enter")
	if n := len(c.find(api.MUploadBegin)); n != 1 {
		t.Fatalf("upload.begin ran %d times", n)
	}
	if prompt := lastCall(c.fakeConn, api.MSessionPrompt); !strings.Contains(prompt, `"path":"`+upBase+`u1-invoice.pdf"`) {
		t.Fatalf("prompt: %s", prompt)
	}
}

// calls lists the methods the daemon got, in order, of the given ones.
func calls(c *fakeConn, methods ...string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, k := range c.calls {
		if slices.Contains(methods, k.method) {
			out = append(out, k.method)
		}
	}
	return out
}

// The new-workspace form has no workspace to upload to: a file that must
// upload waits in the form, says so, and nothing goes before enter.
func TestUploadFormKeepsFilesPending(t *testing.T) {
	m, c, p := upModel(t, api.SystemCheckResult{})
	key(t, m, "N")
	p.attach(mkfile(t, t.TempDir(), "build.log", 6<<20, ""))
	if v := ansi.Strip(m.render()); !strings.Contains(v, "build.log uploads when the workspace is created") {
		t.Fatalf("form:\n%s", v)
	}
	if len(c.find(api.MUploadBegin)) != 0 {
		t.Fatal("nothing uploads before the workspace exists")
	}
}

// Enter in the form works in the CLI's order: the workspace is made without
// the prompt (the name asked for with the prompt in a dry run), the file
// uploads into it, and then the agent starts with the prompt and the
// uploaded path.
func TestUploadFormCreatesThenUploads(t *testing.T) {
	m, c, p := upModel(t, api.SystemCheckResult{})
	key(t, m, "N")
	p.attach(mkfile(t, t.TempDir(), "build.log", 6<<20, ""))
	typeText(m, "compare notes")
	p.key("enter")
	p.until("the agent to start", func() bool { return len(c.find(api.MSessionStart)) == 1 })

	// The form's own preview asks dry runs too: find the create that is
	// none, and check it came before the first upload.
	creates := c.find(api.MWorkspaceCreate)
	real := slices.IndexFunc(creates, func(q string) bool { return !strings.Contains(q, `"dry_run"`) })
	if real < 0 || strings.Contains(creates[real], `"prompt"`) || !strings.Contains(creates[real], `"name":"compare-notes"`) {
		t.Fatalf("the create must carry the name, not the prompt: %v", creates)
	}
	if !slices.ContainsFunc(creates[:real], func(q string) bool {
		return strings.Contains(q, `"dry_run":true`) && strings.Contains(q, `"prompt":"compare notes"`) && !strings.Contains(q, `"name"`)
	}) {
		t.Errorf("no dry run asked the prompt's name: %v", creates)
	}
	want := []string{api.MUploadBegin, api.MUploadCommit, api.MSessionStart}
	if got := calls(c.fakeConn, api.MUploadBegin, api.MUploadCommit, api.MSessionStart); !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if n := len(creates); n == 0 || len(c.find(api.MSessionPrompt)) != 0 {
		t.Fatal("the first prompt starts the agent; it is no prompt to a session")
	}
	if b := lastCall(c.fakeConn, api.MUploadBegin); !strings.Contains(b, `"workspace":"shop/compare-notes"`) {
		t.Errorf("uploads go to the new workspace: %s", b)
	}
	start := lastCall(c.fakeConn, api.MSessionStart)
	for _, want := range []string{`"workspace":"shop/compare-notes"`, `"prompt":"compare notes"`, `"path":"` + upBase + `u1-build.log"`} {
		if !strings.Contains(start, want) {
			t.Errorf("session.start lacks %s:\n%s", want, start)
		}
	}
	if m.mode != inputNone || m.form != nil {
		t.Fatalf("form and composer close once the agent starts (mode %v)", m.mode)
	}
}

// An upload that fails after the workspace exists archives nothing: the
// composer of the new workspace keeps the prompt and the file with the
// reason, and enter tries the file again.
func TestUploadFormFailureKeepsTheDraft(t *testing.T) {
	m, c, p := upModel(t, api.SystemCheckResult{})
	key(t, m, "N")
	p.attach(mkfile(t, t.TempDir(), "build.log", 6<<20, ""))
	typeText(m, "compare notes")
	c.umu.Lock()
	c.refuse["build.log"] = errors.New("disk is full")
	c.umu.Unlock()
	p.key("enter")
	p.until("the failure", func() bool {
		return m.mode == inputStart && m.sendHold == nil && len(m.attPlan) == 1 && m.attPlan[0].up != nil && m.attPlan[0].up.err != "" && m.flash != ""
	})
	v := ansi.Strip(m.render())
	for _, want := range []string{"compare notes", "● build.log disk is full", "enter tries again"} {
		if !strings.Contains(v, want) {
			t.Errorf("composer lacks %q:\n%s", want, v)
		}
	}
	if m.inputTarget.ref != "shop/compare-notes" {
		t.Fatalf("the composer is the new workspace's: %q", m.inputTarget.ref)
	}
	for _, k := range calls(c.fakeConn, api.MWorkspaceArchive, api.MSessionStart, api.MUploadDelete) {
		t.Fatalf("nothing is archived, started or deleted after a failed upload: %s", k)
	}

	c.umu.Lock()
	delete(c.refuse, "build.log")
	c.umu.Unlock()
	p.key("enter")
	p.until("the agent to start", func() bool { return len(c.find(api.MSessionStart)) == 1 })
	if s := lastCall(c.fakeConn, api.MSessionStart); !strings.Contains(s, `"path":"`+upBase+`u1-build.log"`) || !strings.Contains(s, `"prompt":"compare notes"`) {
		t.Fatalf("the retry sends the file and the prompt: %s", s)
	}
}

// A form for several projects has no workspace to upload to: files that
// must upload stay refused there.
func TestUploadManyFormRefuses(t *testing.T) {
	m, _, _ := upModel(t, api.SystemCheckResult{})
	key(t, m, "N")
	m.form.many = []string{"shop", "blog"}
	if m.canUploadLater() {
		t.Fatal("several projects have no workspace to name")
	}
	m.attachments = []string{mkfile(t, t.TempDir(), "build.log", 6<<20, "")}
	m.planAttachments()
	if r := m.attPlan[0]; r.up != nil || !strings.Contains(r.stays, "uploads need one workspace") {
		t.Fatalf("the file must stay here: %+v", r)
	}
}

// The daemon's limits from system.check decide at attach time; a file over
// them is refused with the red dot and never begins.
func TestUploadLimitsFromTheDaemon(t *testing.T) {
	dir := t.TempDir()
	m, c, p := upModel(t, api.SystemCheckResult{UploadMax: 10 << 20, UploadQuota: 100 << 20})
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	p.attach(mkfile(t, dir, "big.log", 12<<20, ""))
	p.attach(mkfile(t, dir, "ok.log", 6<<20, ""))
	p.until("the small one to commit", func() bool { return m.attPlan[1].up.res != nil })
	if v := ansi.Strip(m.render()); !strings.Contains(v, "● big.log over devbox's 10 MB limit · 12 MB") {
		t.Fatalf("composer:\n%s", v)
	}
	if n := len(c.find(api.MUploadBegin)); n != 1 {
		t.Fatalf("upload.begin ran %d times; only the file under the limit goes", n)
	}
}

// A daemon that says nothing of its limits (an older one) has the defaults.
func TestUploadLimitsDefault(t *testing.T) {
	m, _, p := upModel(t, api.SystemCheckResult{})
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	p.attach(mkfile(t, t.TempDir(), "huge.log", 201<<20, ""))
	if v := ansi.Strip(m.render()); !strings.Contains(v, "● huge.log over devbox's 200 MB limit · 201 MB") {
		t.Fatalf("composer:\n%s", v)
	}
}

// A file refused against the defaults is judged again when system.check's
// larger limit comes in later.
func TestUploadLimitsComeLate(t *testing.T) {
	m, c, p := upModel(t, api.SystemCheckResult{})
	selectRef(t, m, "shop/feat")
	key(t, m, "p")
	c.hold("huge.log", 0, nil)
	p.attach(mkfile(t, t.TempDir(), "huge.log", 201<<20, ""))
	if m.attPlan[0].up.err == "" {
		t.Fatal("refused against the default 200 MB")
	}
	_, cmd := m.Update(hostMsg{host: "devbox", upMax: 500 << 20, upQuota: 1 << 30})
	p.run(cmd)
	if u := m.attPlan[0].up; u.err != "" || !u.started {
		t.Fatalf("the daemon allows 500 MB: %+v", u)
	}
	p.key("esc")
}

// ctrl+x on a file that committed deletes it on the daemon's machine, by
// the stored name (the short id included); the chip is gone whatever the
// daemon says, and the failure shows in the status line.
func TestUploadCtrlXDeletes(t *testing.T) {
	m, c, p := upSetup(t)
	p.attach(mkfile(t, t.TempDir(), "invoice.pdf", 14, "%PDF-1.7\n\x00\x01"))
	p.until("the upload to commit", func() bool { return m.attPlan[0].up.res != nil })
	c.fail = func(method, _ string) error {
		if method == api.MUploadDelete {
			return errors.New("host went away")
		}
		return nil
	}
	p.key("ctrl+x")
	if len(m.attachments) != 0 || len(m.attPlan) != 0 {
		t.Fatal("the chip is gone whatever the daemon says")
	}
	p.until("the delete and its failure in the status line", func() bool {
		return len(c.find(api.MUploadDelete)) == 1 && strings.Contains(m.flash, "could not delete u1-invoice.pdf on devbox")
	})
	if d := lastCall(c.fakeConn, api.MUploadDelete); !strings.Contains(d, `"name":"u1-invoice.pdf"`) || !strings.Contains(d, `"workspace":"shop/feat"`) {
		t.Fatalf("delete: %s", d)
	}
}

// esc on a draft that holds committed files deletes them; a message that was
// sent never deletes what it carried.
func TestUploadDraftDiscardedDeletes(t *testing.T) {
	dir := t.TempDir()
	m, c, p := upSetup(t)
	p.attach(mkfile(t, dir, "invoice.pdf", 14, "%PDF-1.7\n\x00\x01"))
	p.until("the upload to commit", func() bool { return m.attPlan[0].up.res != nil })
	p.key("esc")
	p.until("the delete", func() bool { return len(c.find(api.MUploadDelete)) == 1 })
	if d := lastCall(c.fakeConn, api.MUploadDelete); !strings.Contains(d, `"name":"u1-invoice.pdf"`) {
		t.Fatalf("delete: %s", d)
	}

	key(t, m, "p")
	typeText(m, "again")
	p.attach(mkfile(t, dir, "receipt.pdf", 14, "%PDF-1.7\n\x00\x01"))
	p.until("the second upload to commit", func() bool { return m.attPlan[0].up.res != nil })
	p.key("enter") // sends
	p.until("the prompt", func() bool { return len(c.find(api.MSessionPrompt)) == 1 })
	key(t, m, "p") // the next composer forgets the sent files without deleting them
	p.key("esc")
	if n := len(c.find(api.MUploadDelete)); n != 1 {
		t.Fatalf("upload.delete ran %d times; a sent message keeps its files", n)
	}
}
func TestUploadWords(t *testing.T) {
	quota := &api.Error{Message: "room", Msg: msg.New(msg.UploadQuota, "workspace", "shop/feat", "free", fmt.Sprint(90<<20), "limit", fmt.Sprint(1<<30))}
	for _, c := range []struct {
		err  error
		size int64
		want string
	}{
		{tooLarge("dump.sql", 412<<20, 200<<20), 0, "over devbox's 200 MB limit · 412 MB"},
		{quota, 412 << 20, "devbox has room for only 90 MB more here · 412 MB"},
		{&api.Error{Message: "upload u3 is gone\nsend it again"}, 0, "upload u3 is gone"},
	} {
		if got := uploadWords(c.err, "devbox", c.size); got != c.want {
			t.Errorf("uploadWords = %q, want %q", got, c.want)
		}
	}
	if got := bar(3<<20, 12<<20); got != "━━━"+sDim.Render("┄┄┄┄┄┄┄┄┄") {
		t.Errorf("bar: %q", got)
	}
	if got := ofWords(2<<20+100<<10, 8<<20+410<<10); got != "2.1 of 8.4 MB" {
		t.Errorf("ofWords: %q", got)
	}
}

// The socket of the app that opened this TUI goes away with the app: the
// screen says why and how to get back, and the TUI follows by itself when
// the socket comes back at the same path.
func TestAppQuit(t *testing.T) {
	const sock = "/tmp/sulky-501/3f9c1a2e.sock"
	f := fixture()
	f.data[api.MVersion] = api.VersionResult{API: api.Version, MachineID: "there", Home: "/home/berk"}
	f.data[api.MSystemCheck] = api.SystemCheckResult{Host: "devbox", MachineID: "there"}
	var mu sync.Mutex
	up := false
	dial := func() (Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if !up {
			return nil, errors.New("dial unix " + sock + ": connect: no such file or directory")
		}
		return f, nil
	}
	m := New(dial, nil, OtherSocket(), SSHHost("devbox"), ViaApp(sock))
	m.after = testAfter
	m.now = func() time.Time { return galleryNow }
	m.machine.localID = func() string { return "here" }
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 11})
	drive(t, m, m.Init(), 0)
	v := ansi.Strip(m.render())
	lines := strings.Split(v, "\n")
	if strings.TrimRight(lines[0], " ") != "sulky_ on devbox" {
		t.Errorf("header %q", lines[0])
	}
	for _, want := range []string{
		"● devbox is not reachable from here",
		"This window used the connection of the sulky app, through the socket " + sock + ".",
		"The app quit, and the socket went with it. Your agents keep running on devbox.",
		"Open the sulky app – it connects again, the socket comes back at the same path, and this window follows within 2 s",
		"sulky ui --socket <path> – for a connection you made yourself, e.g. ssh -L ~/dev.sock:~/.sulky/run/sulky.sock",
		"ssh -t devbox sulky ui – the TUI on devbox itself; no app needed",
		"retrying every 2s · q quit",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("offline text lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "daemon is not running") {
		t.Errorf("today's text stays out:\n%s", v)
	}

	// The app is back: the socket comes back and the TUI follows.
	mu.Lock()
	up = true
	mu.Unlock()
	_, cmd := m.Update(reconnectMsg{})
	drive(t, m, cmd, 0)
	if !m.connected || m.appQuit() {
		t.Fatalf("not reconnected:\n%s", ansi.Strip(m.render()))
	}
	if h := headerLine(m); !strings.HasPrefix(h, "sulky_ on devbox · needs you") {
		t.Fatalf("header after the reconnect: %q", h)
	}

	// The connection drops again: the host is known from system.check.
	m.Update(disconnectedMsg{errors.New("daemon connection closed")})
	if v := ansi.Strip(m.render()); !strings.Contains(v, "● devbox is not reachable from here") {
		t.Fatalf("after a drop:\n%s", v)
	}
}

// Without the app's socket (a --socket by hand, ssh -L) or without a host,
// the offline text stays what it was.
func TestOfflineWithoutTheApp(t *testing.T) {
	for name, opts := range map[string][]Option{
		"default socket":       nil,
		"socket by hand":       {OtherSocket(), SSHHost("")},
		"socket and host only": {OtherSocket(), SSHHost("devbox")},
	} {
		t.Run(name, func(t *testing.T) {
			m := New(func() (Conn, error) { return nil, errors.New("no socket") }, nil, opts...)
			m.after = testAfter
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 20})
			drive(t, m, m.Init(), 0)
			v := ansi.Strip(m.render())
			if !strings.Contains(v, "The sulky daemon is not running, or this terminal cannot reach it.") || strings.Contains(v, "not reachable from here") {
				t.Fatalf("offline:\n%s", v)
			}
		})
	}
}
