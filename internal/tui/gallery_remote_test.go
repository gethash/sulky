package tui

import (
	"os"
	"path/filepath"
	"testing"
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

// remoteFiles are the composer's attachments of board 932: a picture that
// goes, a PDF and a log too large for devbox that stay here.
func remoteFiles(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	png := filepath.Join(dir, "checkout-mobile.png")
	pdf := filepath.Join(dir, "invoice.pdf")
	log := filepath.Join(dir, "build.log")
	if err := os.WriteFile(png, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 412<<10-8)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n\x00\x01\x02"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(log, 72<<20/10); err != nil { // 7.2 MB, never read
		t.Fatal(err)
	}
	return []string{png, pdf, log}
}

func init() {
	scenes = append(scenes,
		scene{id: "932-remote-header", group: "Remote", title: "The header names the machine, “sulky_ on devbox”, only when the daemon’s machine id is not this machine’s (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) { onDevbox(t, m) }},
		scene{id: "932-remote-open", group: "Remote", title: "o does not start an editor here for files on devbox: the foot names the host path to open there (board 932)", cols: 120, rows: 16,
			setup: func(t *testing.T, m *Model) {
				onDevbox(t, m)
				pick(m, "inbox", "shop/search-ui")
				key(t, m, "o")
			}},
		scene{id: "932-remote-attach", group: "Remote", title: "Attachments go along as content when they fit, the rest stays here: red dot, reason in dim (board 932)", cols: 120, rows: 24,
			setup: func(t *testing.T, m *Model) {
				onDevbox(t, m)
				pick(m, "inbox", "shop/search-ui")
				key(t, m, "p")
				typeText(m, "Compare the invoice with the cart")
				m.attachments = remoteFiles(t)
				m.planAttachments()
			}},
	)
}
