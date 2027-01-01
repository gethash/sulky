package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// A daemon on another machine (board 932): sulky ui over a forwarded
// socket, whose daemon's machine id is not this machine's.

// onDevbox makes the scene's daemon a remote one: the socket was
// overridden, and api.version and system.check answer for devbox.
func onDevbox(t *testing.T, m *Model) {
	t.Helper()
	m.machine.overridden = true
	m.machine.localID = func() string { return "this-mac-id" }
	drive(t, m, m.checkMachine(), 0)
}

// stagedUploads are the composer's files of board 932: a picture that
// goes as content, a PDF and a log that upload (the PDF at 25 %, the log
// at 88 %; or, with the PDF done, the log at 97 %), and a dump the daemon
// refuses. Their state is set directly: no transfer runs in a scene.
func stagedUploads(m *Model, held bool) {
	const mb = 1 << 20
	pdf := &upState{name: "invoice.pdf", started: true, total: 84 * mb / 10, sent: 21 * mb / 10}
	logf := &upState{name: "build.log", started: true, total: 72 * mb / 10, sent: 636 * mb / 100}
	if held {
		pdf.res = &api.UploadCommitResult{Size: pdf.total}
		pdf.sent = pdf.total
		logf.sent = 70 * mb / 10
	}
	plan := []remoteAtt{
		{path: "checkout-mobile.png", name: "checkout-mobile.png", size: 412 << 10, att: api.Attachment{MimeType: "image/png"}},
		{path: "invoice.pdf", name: "invoice.pdf", size: pdf.total, up: pdf},
		{path: "build.log", name: "build.log", size: logf.total, up: logf},
	}
	if !held {
		plan = append(plan, remoteAtt{path: "dump.sql", name: "dump.sql", up: &upState{name: "dump.sql", started: true, err: "over devbox's 200 MB limit · 412 MB"}})
	}
	for _, r := range plan {
		m.attachments = append(m.attachments, r.path)
	}
	m.attPlan = plan
}

// openUploadsComposer opens the prompt composer on search-ui with the
// board's text.
func openUploadsComposer(t *testing.T, m *Model) {
	t.Helper()
	onDevbox(t, m)
	pick(m, "inbox", "shop/search-ui")
	key(t, m, "p")
	typeText(m, "Compare the invoice with the cart")
}

func init() {
	scenes = append(scenes,
		scene{id: "932-remote-header", group: "Remote", title: "The header names the machine, “sulky_ on devbox”, only when the daemon’s machine id is not this machine’s (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) { onDevbox(t, m) }},
		scene{id: "932-remote-open-ssh", group: "Remote", title: "o with the ssh host the app passed: the editor on this machine opens the files on devbox (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				bin := t.TempDir()
				if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				m.sshHost = "devbox"
				m.editorEnv = func() (string, []string) { return bin, nil }
				m.exec = func(...string) *exec.Cmd { return exec.Command("true") }
				onDevbox(t, m)
				pick(m, "inbox", "shop/search-ui")
				key(t, m, "o")
			}},
		scene{id: "932-remote-open", group: "Remote", title: "o without the ssh host: the foot names the host path to open there (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				onDevbox(t, m)
				pick(m, "inbox", "shop/search-ui")
				key(t, m, "o")
			}},
		scene{id: "932-remote-uploads", group: "Remote", title: "A large attachment: its own line with the bar, the size and the share; content, refusals and the wait in the foot (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				openUploadsComposer(t, m)
				stagedUploads(m, false)
			}},
		scene{id: "932-remote-form-uploads", group: "Remote", title: "New workspace on devbox: a file that must upload waits in the form, the content goes with the prompt, a file over the daemon's limit is refused (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				onDevbox(t, m)
				m.machine.upMax, m.machine.upQuota = 200<<20, 1<<30
				key(t, m, "N")
				typeText(m, "Compare the invoice with the cart")
				// Attached as the form reads them: no transfer runs in a scene.
				plan := []remoteAtt{
					{path: "checkout-mobile.png", name: "checkout-mobile.png", size: 412 << 10, att: api.Attachment{MimeType: "image/png"}},
					{path: "invoice.pdf", name: "invoice.pdf", size: 84 << 20 / 10, up: &upState{name: "invoice.pdf", total: 84 << 20 / 10}},
					{path: "dump.sql", name: "dump.sql", up: &upState{name: "dump.sql", err: "over devbox's 200 MB limit · 412 MB"}, limited: true},
				}
				for _, r := range plan {
					m.attachments = append(m.attachments, r.path)
				}
				m.attPlan = plan
			}},
		scene{id: "932-remote-hold", group: "Remote", title: "enter while uploads run: the text locks, the foot says the message goes when the last upload commits (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				openUploadsComposer(t, m)
				stagedUploads(m, true)
				key(t, m, "enter")
			}},
		scene{id: "932-remote-offline", group: "Remote", title: "The app that carried the connection quit: why, and the three ways back (board 932)", cols: 120, rows: 11, offline: true,
			setup: func(t *testing.T, m *Model) {
				m.machine.overridden = true
				m.sshHost = "devbox"
				m.viaApp = "/tmp/sulky-501/3f9c1a2e.sock"
			}},
	)
}
