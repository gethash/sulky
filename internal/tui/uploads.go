package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/upload"
)

// The composer's files for a daemon on another machine (board 932): what
// fits goes as content within the prompt, the rest uploads to the
// workspace as soon as it is attached (upload.*, one line each with its
// bar), and the prompt names the uploaded paths. ↩ while uploads run holds
// the message until the last one commits.

// remoteAtt is one of the composer's files as a daemon on another machine
// gets it: its content, an upload, or why it stays here.
type remoteAtt struct {
	path  string // as typed
	name  string
	size  int64
	att   api.Attachment // content that goes within the prompt
	stays string         // why it stays here; "" when it goes
	up    *upState       // non-nil: it goes by upload
}

// upState is one upload's progress. The update loop alone changes it,
// from the messages the transfer goroutine posts.
type upState struct {
	folder bool
	name   string // what the daemon gets (a folder: <name>.tar)
	sent   int64
	total  int64 // 0 while a folder is packed
	// started: the transfer runs or ran (it waits for the machine id, the
	// connection and a workspace to send to).
	started bool
	res     *api.UploadCommitResult
	err     string // why it did not go through (the line says so with a red dot)

	ctx    context.Context
	cancel context.CancelFunc
	ch     chan tea.Msg // the newest message of the goroutine
}

// running: the upload has not ended, committed or refused.
func (u *upState) running() bool { return u.res == nil && u.err == "" }

// upProgressMsg: the bytes sent so far (a folder's total is known once packed).
type upProgressMsg struct {
	u           *upState
	sent, total int64
}

// upDoneMsg: the upload ended, committed (res) or not (err).
type upDoneMsg struct {
	u   *upState
	res api.UploadCommitResult
	err error
}

// post hands the update loop the newest message; an older one that was
// not read yet is replaced, so a slow screen never holds the transfer back.
func (u *upState) post(m tea.Msg) {
	for {
		select {
		case u.ch <- m:
			return
		default:
		}
		select {
		case <-u.ch:
		default:
		}
	}
}

// next waits for the transfer's next message.
func (u *upState) next() tea.Cmd { return func() tea.Msg { return <-u.ch } }

// upJob is what the transfer goroutine needs, read once on the update loop.
type upJob struct {
	conn  api.Caller // nil: not connected
	ref   string
	path  string // the file or folder
	limit int64  // the most a folder may hold, before it is packed
}

// transfer packs a folder, hashes and sends the file in chunks, and posts
// progress. It runs on its own goroutine and ends with one upDoneMsg.
func (u *upState) transfer(j upJob) {
	var res api.UploadCommitResult
	var err error
	defer func() { u.post(upDoneMsg{u, res, err}) }()
	if j.conn == nil {
		err = errors.New("not connected")
		return
	}
	src, name := j.path, u.name
	var size int64
	if u.folder {
		var tb upload.Tarball
		if tb, err = upload.PackDir(j.path, os.TempDir(), j.limit); err != nil {
			return
		}
		defer os.Remove(tb.Path)
		src, name, size = tb.Path, tb.Name, tb.Size
		u.post(upProgressMsg{u, 0, size})
	} else if fi, e := os.Stat(j.path); e != nil {
		err = e
		return
	} else {
		size = fi.Size()
	}
	f, e := os.Open(src)
	if e != nil {
		err = e
		return
	}
	defer f.Close()
	var last time.Time
	res, err = api.Upload(u.ctx, j.conn, j.ref, name, f, size, 0, func(sent, total int64) {
		if sent < total && time.Since(last) < 100*time.Millisecond {
			return
		}
		last = time.Now()
		u.post(upProgressMsg{u, sent, total})
	})
}

// uploadRef is the workspace the composer's files upload to: the one a
// prompt is written to. The new-workspace form has none yet.
func (m *Model) uploadRef() string {
	if m.attachable() {
		return m.inputTarget.ref
	}
	return ""
}

// folderUploadLimit is as much as a folder may hold before it is refused
// here, not after it was packed: the default of [daemon] upload_quota; the
// daemon holds the real limit.
const folderUploadLimit = config.DefaultUploadQuota

// planFiles decides how each of the composer's files goes to a daemon on
// another machine, as the CLI does (attention.PlanRemote): content within
// the prompt, or an upload; a file that would cross the content total
// uploads too. A file planned before keeps its entry (and its upload).
// canUpload is false without a workspace to upload to: the file then stays
// here. The files are read here, so a prompt never goes out half-attached.
func planFiles(paths []string, canUpload bool, old []remoteAtt) []remoteAtt {
	known := map[string][]remoteAtt{}
	for _, r := range old {
		known[r.path] = append(known[r.path], r)
	}
	out := make([]remoteAtt, 0, len(paths))
	total := 0
	for _, p := range paths {
		var r remoteAtt
		if q := known[p]; len(q) > 0 {
			r, known[p] = q[0], q[1:]
			if r.stays == "" && r.up == nil {
				total += attention.ContentCost(r.att)
			}
			out = append(out, r)
			continue
		}
		r = planFile(p, canUpload, total)
		if r.stays == "" && r.up == nil {
			total += attention.ContentCost(r.att)
		}
		out = append(out, r)
	}
	return out
}

// planFile plans one file; total is what the content before it costs.
func planFile(path string, canUpload bool, total int) remoteAtt {
	p := localPath(path)
	r := remoteAtt{path: path, name: filepath.Base(p)}
	fi, err := os.Stat(p)
	switch {
	case err != nil:
		r.stays = "not found here"
	case fi.IsDir():
		r.up = &upState{folder: true, name: r.name + ".tar"}
	case !fi.Mode().IsRegular():
		r.stays = "neither a file nor a folder"
	default:
		r.size = fi.Size()
		plan, err := attention.PlanRemote(r.name, fi.Size(), func() ([]byte, error) { return os.ReadFile(p) })
		switch {
		case err != nil:
			r.stays = "not readable here"
		case plan.Upload || total+attention.ContentCost(plan.Attachment) > attention.RemoteMaxTotal-attention.RemoteTotalMargin:
			r.up = &upState{name: r.name, total: fi.Size()}
		default:
			r.att = plan.Attachment
		}
	}
	if r.up != nil && !canUpload {
		r.up, r.stays = nil, "uploads need the workspace first – attach it with p once it exists"
	}
	return r
}

// planAttachments reads the composer's files again for a remote daemon, so
// the composer can say before sending what goes, what uploads and what
// stays here, and starts the uploads that can start. A daemon on this
// machine reads the paths itself.
func (m *Model) planAttachments() tea.Cmd {
	if !m.remote() || len(m.attachments) == 0 {
		m.dropUploads()
		m.attPlan = nil
		return nil
	}
	old := m.attPlan
	m.attPlan = planFiles(m.attachments, m.uploadRef() != "", old)
	for _, r := range old { // a file that is no longer named
		if r.up != nil && !slicesContainsUp(m.attPlan, r.up) {
			r.up.stop()
		}
	}
	return m.startUploads()
}

func slicesContainsUp(plan []remoteAtt, u *upState) bool {
	for _, r := range plan {
		if r.up == u {
			return true
		}
	}
	return false
}

// stop ends an upload that runs; the daemon is told to drop what it holds.
func (u *upState) stop() {
	if u.cancel != nil {
		u.cancel()
	}
}

// startUploads starts the uploads that wait: once the daemon is known to
// be on another machine (nothing goes before that, a local daemon takes
// paths), the connection is up and a workspace is named.
func (m *Model) startUploads() tea.Cmd {
	ref := m.uploadRef()
	if ref == "" || !m.connected || !m.machine.known || !m.machine.remote {
		return nil
	}
	var cmds []tea.Cmd
	for _, r := range m.attPlan {
		u := r.up
		if u == nil || u.started {
			continue
		}
		u.started = true
		u.ctx, u.cancel = context.WithCancel(context.Background())
		u.ch = make(chan tea.Msg, 1)
		j := upJob{ref: ref, path: localPath(r.path), limit: folderUploadLimit}
		m.connMu.Lock()
		if m.conn != nil {
			j.conn = m.conn
		}
		m.connMu.Unlock()
		cmds = append(cmds, func() tea.Msg {
			go u.transfer(j)
			return <-u.ch
		})
	}
	return tea.Batch(cmds...)
}

// dropUploads stops every upload of the composer's files.
func (m *Model) dropUploads() {
	for _, r := range m.attPlan {
		if r.up != nil {
			r.up.stop()
		}
	}
	m.sendHold = nil
}

// clearAttachments empties the composer's files and stops their uploads.
func (m *Model) clearAttachments() {
	m.dropUploads()
	m.attachments, m.attPlan = nil, nil
}

// removeLastFile is ctrl+x for a daemon on another machine: the file
// attached last goes, and its upload stops.
func (m *Model) removeLastFile() {
	n := len(m.attachments)
	if n == 0 {
		return
	}
	if len(m.attPlan) == n {
		if u := m.attPlan[n-1].up; u != nil {
			u.stop()
		}
		m.attPlan = m.attPlan[:n-1]
	}
	m.attachments = m.attachments[:n-1]
}

// pendingUploads is how many of the composer's uploads have not ended.
func (m *Model) pendingUploads() int {
	n := 0
	for _, r := range m.attPlan {
		if r.up != nil && r.up.running() {
			n++
		}
	}
	return n
}

// sendHold is a message held until the last upload commits: ↩ was pressed
// while uploads ran (board 932). The text is locked; esc takes it back.
type sendHold struct {
	mode inputMode
	it   item
	text string
}

// holdSend is ↩ with uploads running: lock the text, send when the last
// upload commits.
func (m *Model) holdSend() {
	text := strings.TrimSpace(m.ta.Value())
	m.sendHold = &sendHold{mode: m.mode, it: m.inputTarget, text: text}
	m.ta.Blur()
}

// releaseHold gives the text back to the person.
func (m *Model) releaseHold() tea.Cmd {
	m.sendHold = nil
	return m.ta.Focus()
}

// updateUploads handles what the transfers report.
func (m *Model) updateUploads(message tea.Msg) (tea.Cmd, bool) {
	switch message := message.(type) {
	case upProgressMsg:
		if m.upload(message.u) == nil {
			return nil, true // removed meanwhile
		}
		message.u.sent, message.u.total = message.sent, message.total
		return message.u.next(), true
	case upDoneMsg:
		r := m.upload(message.u)
		if r == nil {
			return nil, true
		}
		u := message.u
		if message.err != nil {
			u.err = uploadWords(message.err, m.hostWords(), u.total)
		} else {
			res := message.res
			u.res, u.sent, u.total = &res, res.Size, res.Size
			r.size = res.Size
		}
		return m.uploadEnded(r), true
	}
	return nil, false
}

// upload is the entry of u in the composer's files, nil when it went.
func (m *Model) upload(u *upState) *remoteAtt {
	for i := range m.attPlan {
		if m.attPlan[i].up == u {
			return &m.attPlan[i]
		}
	}
	return nil
}

// uploadEnded sends a held message once its last upload committed. One
// that failed gives the text back instead: a message must not leave
// without a file the person waited for.
func (m *Model) uploadEnded(r *remoteAtt) tea.Cmd {
	h := m.sendHold
	if h == nil || m.mode != h.mode {
		return nil
	}
	if r.up.err != "" {
		cmd := m.releaseHold()
		return tea.Batch(cmd, flash(r.name+" did not go to "+m.hostWords()+" – "+r.up.err+" · enter sends without it, ctrl+x removes it", true))
	}
	if m.pendingUploads() > 0 {
		return nil
	}
	m.sendHold = nil
	d := draft{text: h.text, paths: m.attachments, plan: m.attPlan}
	m.closeInput()
	return m.submit(h.mode, h.it, d)
}

// uploadWords says why an upload did not go through, in a few words: the
// daemon's own refusals by their message id, so the line can name its
// limit.
func uploadWords(err error, host string, size int64) string {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Msg != nil {
		arg := func(k string) int64 {
			n, _ := strconv.ParseInt(ae.Msg.Args[k], 10, 64)
			return n
		}
		switch ae.Msg.ID {
		case msg.UploadTooLarge:
			return fmt.Sprintf("over %s's %s limit · %s", host, mbWords(arg("limit")), mbWords(cmpInt(arg("size"), size)))
		case msg.UploadQuota:
			return fmt.Sprintf("%s has room for only %s more here · %s", host, mbWords(arg("free")), mbWords(size))
		}
	}
	var big *upload.ErrTooBig
	if errors.As(err, &big) {
		return fmt.Sprintf("over %s's %s limit · folder", host, mbWords(big.Limit))
	}
	return strings.TrimSpace(strings.SplitN(err.Error(), "\n", 2)[0])
}

func cmpInt(a, b int64) int64 {
	if a != 0 {
		return a
	}
	return b
}

// mbWords is a limit as the daemon's config states it: 200 MB, 1.0 GB.
func mbWords(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%d GB", n>>30)
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MB", n>>20)
	}
	return sizeWords(n)
}

// ofWords is the bytes sent of the total, in the unit of the total: 2.1 of
// 8.4 MB.
func ofWords(sent, total int64) string {
	switch {
	case total >= 1<<20:
		return fmt.Sprintf("%.1f of %.1f MB", float64(sent)/(1<<20), float64(total)/(1<<20))
	case total >= 1<<10:
		return fmt.Sprintf("%d of %d KB", sent>>10, total>>10)
	}
	return fmt.Sprintf("%d of %d B", sent, total)
}

const upBar = 12

// bar draws sent of total as ━ for what went and ┄ for the rest.
func bar(sent, total int64) string {
	n := 0
	if total > 0 {
		n = int(min(int64(upBar), (sent*upBar+total/2)/total))
	}
	return strings.Repeat("━", n) + sDim.Render(strings.Repeat("┄", upBar-n))
}

// remoteAttachmentNotes are the composer's lines for a remote daemon: one
// per file. A file that goes as content names its kind and size; an upload
// has its bar, percent and the bytes sent, then "uploaded"; one that stays
// here or was refused has the red dot and its reason in dim.
func (m *Model) remoteAttachmentNotes() []string {
	plan := m.attPlan
	if len(plan) != len(m.attachments) { // not planned yet
		plan = planFiles(m.attachments, false, nil)
	}
	width := 0
	for _, r := range plan {
		width = max(width, len([]rune(r.name)))
	}
	lines := make([]string, 0, len(plan))
	for _, r := range plan {
		pad := strings.Repeat(" ", width-len([]rune(r.name))+1)
		var rest string
		switch {
		case r.stays != "":
			lines = append(lines, "  "+sErr.Render("●")+" "+r.name+" "+sDim.Render("stays here – "+r.stays))
			continue
		case r.up != nil && r.up.err != "":
			lines = append(lines, "  "+sErr.Render("●")+" "+r.name+" "+sDim.Render(r.up.err))
			continue
		case r.up != nil && r.up.res != nil:
			rest = sDim.Render(sizeWords(r.up.res.Size) + " · uploaded")
		case r.up != nil && !r.up.started: // until the machine id, the connection and the workspace are known
			rest = sDim.Render("waits for " + m.hostWords())
		case r.up != nil && r.up.total == 0:
			rest = sDim.Render("packing…")
		case r.up != nil:
			pct := int(min(99, (r.up.sent*100+r.up.total/2)/max(1, r.up.total))) // 100 only when it committed
			rest = bar(r.up.sent, r.up.total) + sDim.Render(fmt.Sprintf(" %2d %%  %s", pct, ofWords(r.up.sent, r.up.total)))
		default:
			kind := "text"
			if strings.HasPrefix(r.att.MimeType, "image/") {
				kind = "image"
			}
			rest = sDim.Render(kind + " · " + sizeWords(r.size))
		}
		lines = append(lines, "  "+r.name+pad+rest)
	}
	return lines
}

// remoteComposerKeys is the composer's rule while files are attached for a
// remote daemon: enter waits for the uploads that run, ctrl+x takes the
// last file away.
func (m *Model) remoteComposerKeys() string {
	if n := m.pendingUploads(); n > 0 {
		wait := fmt.Sprintf("waits for %d uploads", n)
		if n == 1 {
			wait = "waits for 1 upload"
		}
		return "enter send   " + wait + " · ctrl+x removes a file · esc cancel"
	}
	return hints(scopeComposer, "enter", "alt+enter", "ctrl+o") + " · ctrl+x removes a file · " + hint(scopeComposer, "esc")
}

// sendAttachments is what a prompt carries of the composer's files: their
// paths for a daemon on this machine; for one on another machine the
// content of those that fit and the path of each upload that committed,
// and the text with a note for each folder (it arrives as a tar the agent
// unpacks). A file that stays here or whose upload failed is left out.
func (m *Model) sendAttachments(d draft) ([]api.Attachment, string) {
	if !m.remote() {
		return apiAttachments(d.paths), d.text
	}
	plan := d.plan
	if len(plan) != len(d.paths) {
		plan = planFiles(d.paths, false, nil)
	}
	var out []api.Attachment
	var notes []string
	for _, r := range plan {
		switch {
		case r.stays != "":
		case r.up != nil:
			if r.up.res != nil {
				out = append(out, api.Attachment{Path: r.up.res.Path})
				if r.up.folder {
					notes = append(notes, upload.FolderNote(r.up.name, r.up.res.Relative))
				}
			}
		default:
			out = append(out, r.att)
		}
	}
	text := d.text
	if len(notes) > 0 {
		text = strings.TrimSpace(strings.Join(append([]string{text}, notes...), "\n\n"))
	}
	return out, text
}
