package tui

import "strings"

// ViaApp tells the model that the sulky app opened this TUI over its own
// connection to a remote daemon: socket is the one the app made and
// ($SULKY_SOCKET with $SULKY_SSH_HOST) passed on. When the app quits the
// socket goes, and the offline text says so instead of a bare "daemon not
// reachable". The model dials the same path every 2 s, so it follows
// when a reopened app brings the socket back (board 932).
func ViaApp(socket string) Option { return func(m *Model) { m.viaApp = socket } }

// appQuit: the connection that came from the app is gone.
func (m *Model) appQuit() bool { return m.viaApp != "" && !m.connected && m.connErr != "" }

// offlineHost names the daemon's machine when it cannot be asked: the host
// system.check gave, else the SSH host the app passed.
func (m *Model) offlineHost() string {
	if h := m.machine.host; h != "" {
		return h
	}
	return m.sshHost
}

// appQuitView is the screen while the app that carried the connection is
// gone: why, and the three ways back.
func (m *Model) appQuitView() string {
	host := m.offlineHost()
	lines := []string{
		"",
		sErr.Render("●") + " " + sBold.Render(host+" is not reachable from here"),
		sDim.Render("  This window used the connection of the sulky app, through the socket " + m.viaApp + "."),
		sDim.Render("  The app quit, and the socket went with it. Your agents keep running on " + host + "."),
		"",
		sBold.Render("Open the sulky app") + sDim.Render(" – it connects again, the socket comes back at the same path, and this window follows within 2 s"),
		sBold.Render("sulky ui --socket <path>") + sDim.Render(" – for a connection you made yourself, e.g. ssh -L ~/dev.sock:~/.sulky/run/sulky.sock"),
		sBold.Render("ssh -t "+host+" sulky ui") + sDim.Render(" – the TUI on "+host+" itself; no app needed"),
	}
	for i, l := range lines {
		lines[i] = truncate(l, m.width)
	}
	return strings.Join(lines, "\n")
}
