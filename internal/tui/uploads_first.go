package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
)

// The new-workspace form on a daemon on another machine (board 932): files
// that must upload need the workspace, so they wait in the form ("uploads
// when the workspace is created"). ↩ then works in the CLI's order: create
// the workspace without the prompt, upload into it, start the agent after
// its setup with the prompt, the content, the uploaded paths and the
// folders' notes. The uploads run in the workspace's own composer, so
// their bars, a failure and a retry are the ones of any prompt.

// firstPrompt is the draft of a form that waits for its workspace to be on
// the board.
type firstPrompt struct {
	ref  string
	d    draft
	text string // what the status line says once the composer is open
}

// firstUploadsMsg: the workspace exists (created without the prompt); the
// draft goes on in its composer.
type firstUploadsMsg struct {
	ref  string
	d    draft
	text string
}

// createForUploads creates the workspace without the prompt, as the CLI
// does when files upload: the name the prompt gives is asked for with a
// dry run (the daemon names a prompt only when it carries one), and a name
// another create took in the meantime is asked for again, up to three times.
func (m *Model) createForUploads(q api.WorkspaceCreateParams, d draft) tea.Cmd {
	named := q.Name != ""
	return func() tea.Msg {
		var w store.Workspace
		for attempt := 0; ; attempt++ {
			if !named {
				pq := q
				pq.DryRun, pq.Prompt = true, d.text
				var pw store.Workspace
				if err := m.call(api.MWorkspaceCreate, pq, &pw); err != nil {
					_, free := nameTaken(err)
					return formFailedMsg{err.Error(), free}
				}
				q.Name = pw.Name
			}
			err := m.call(api.MWorkspaceCreate, q, &w)
			if err != nil && !named && attempt < 2 && strings.Contains(err.Error(), "already exists") {
				continue
			}
			if err != nil {
				_, free := nameTaken(err)
				return formFailedMsg{err.Error(), free}
			}
			break
		}
		text := "workspace " + w.Ref() + " created"
		if w.State == store.WSSettingUp {
			text += ", setup is running"
		}
		return firstUploadsMsg{ref: w.Ref(), d: d, text: text + " – the files upload, then the agent starts"}
	}
}

// openFirstPrompt opens the composer on the workspace the form made, with
// the form's text and files, and sends it when the uploads commit (↩ as
// pressed by the person). It waits until the workspace is on the board and
// no other input is open. A failed upload releases the text: the files and
// the reason stay, and ↩ tries the failed ones again. Nothing is archived
// or deleted on the way.
func (m *Model) openFirstPrompt() tea.Cmd {
	fp := m.firstPrompt
	if fp == nil || m.mode != inputNone {
		return nil
	}
	it, ok := m.itemByRef(fp.ref)
	if !ok {
		return nil
	}
	m.firstPrompt = nil
	mode := inputStart
	if it.session != nil && it.session.EndedAt == 0 {
		mode = inputPrompt
	}
	cmd := m.startInput(mode, it, "")
	m.ta.SetValue(fp.d.text)
	m.ta.CursorEnd()
	m.attachments, m.attPlan = fp.d.paths, fp.d.plan
	m.retryFailed = true
	up := m.planAttachments() // the workspace is named now: the uploads start
	m.composeNote = fp.text   // a note, not a flash: a failed upload's flash must stay
	m.resizeComposer()
	m.holdSend()
	return tea.Batch(cmd, up)
}

// retryFailedUploads gives each failed upload of a composer opened by
// openFirstPrompt a fresh start, so ↩ sends what the person wanted and not
// less.
func (m *Model) retryFailedUploads() tea.Cmd {
	if !m.retryFailed {
		return nil
	}
	again := false
	for i := range m.attPlan {
		r := &m.attPlan[i]
		if r.up == nil || r.up.err == "" || r.limited {
			continue
		}
		fresh := &upState{folder: r.up.folder, name: r.up.name}
		if !fresh.folder {
			fresh.total = r.size
		}
		r.up, again = fresh, true
	}
	if !again {
		return nil
	}
	return m.startUploads()
}
