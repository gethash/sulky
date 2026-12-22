package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The selected row is drawn in reverse video; styled parts inside it must
// not end the highlight early.
func TestSelectionCoversTheWholeRow(t *testing.T) {
	for _, line := range strings.Split(sceneView(t, "overview-running"), "\n") {
		i := strings.Index(line, "\x1b[7m")
		if i < 0 {
			continue
		}
		rest := line[i+len("\x1b[7m"):]
		if j := strings.Index(rest, "\x1b[0m"); j >= 0 {
			rest = rest[:j]
		}
		if lit := ansi.Strip(rest); !strings.Contains(lit, "40s") || !strings.Contains(lit, "Edit src/cart") {
			t.Fatalf("highlight ends early, only %q is selected", lit)
		}
		return
	}
	t.Fatal("no selected row")
}

// boardRows returns the workspace rows under Projects (left of the pane),
// without the project lines and their facts.
func boardRows(view string) []string {
	var out []string
	board := false
	lines := strings.Split(view, "\n")
	for _, l := range lines[:len(lines)-1] { // the last line is the footer
		left, _, _ := strings.Cut(l, "│")
		switch {
		case strings.HasPrefix(left, "Projects"):
			board = true
		case board && (strings.HasPrefix(left, "▼") || strings.HasPrefix(left, "►")), strings.TrimSpace(left) == "":
		case board && (strings.HasPrefix(left, "  on ") || strings.HasPrefix(left, "  no git") || strings.HasPrefix(left, "  PR ") || strings.HasPrefix(left, "  run :") || strings.HasPrefix(left, "    ")): // facts, direct notes
		case board:
			out = append(out, left)
		}
	}
	return out
}

// sameColumn fails unless every row that contains one of the markers has
// it at the same terminal column.
func sameColumn(t *testing.T, what string, rows []string, view string, markers ...string) {
	t.Helper()
	var cols []int
	for _, r := range rows {
		for _, mk := range markers {
			if i := strings.Index(r, mk); i >= 0 {
				cols = append(cols, ansi.StringWidth(r[:i]))
				break
			}
		}
	}
	if len(cols) < 3 {
		t.Fatalf("%s: too few rows found (%v):\n%s", what, cols, view)
	}
	for _, c := range cols[1:] {
		if c != cols[0] {
			t.Fatalf("%s column moves between board rows: %v\n%s", what, cols, view)
		}
	}
}

// Columns line up by what the terminal shows, not by bytes: color codes
// and wide symbols must not shift them, beside the pane or alone.
func TestColumnsLineUpInColor(t *testing.T) {
	view := ansi.Strip(sceneView(t, "overview"))
	rows := boardRows(view)
	sameColumn(t, "state", rows, view, "running", "approval", "waiting", "stalled")
	sameColumn(t, "summary", rows, view, "⏸ Run", "Should", "Upgra", "⚙ Edit")
	for _, r := range rows {
		if strings.Contains(r, ":200") || strings.Contains(r, "claude") {
			t.Fatalf("compact board repeats port or harness: %q", r)
		}
	}

	narrow := ansi.Strip(sceneView(t, "overview-80"))
	rows = boardRows(narrow)
	sameColumn(t, "state", rows, narrow, "running", "approval", "waiting", "stalled")
	sameColumn(t, "summary", rows, narrow, "⏸ Run", "Should", "⚙ Edit")

	// Descriptions line up across sections and bands, in each of help's
	// columns.
	for _, c := range []struct{ scene, a, b string }{
		{"help", "jump between", "allow the pending"},
		{"help-160", "new workspace: project", "archive after a dry run"},
		{"help-diff", "next / previous file", "jump between"},
	} {
		help := ansi.Strip(sceneView(t, c.scene))
		at := func(word string) int {
			for _, l := range strings.Split(help, "\n") {
				if i := strings.Index(l, word); i >= 0 {
					return ansi.StringWidth(l[:i])
				}
			}
			return -1
		}
		if a, b := at(c.a), at(c.b); a != b || a < 0 {
			t.Fatalf("%s: descriptions %q and %q start at %d and %d:\n%s", c.scene, c.a, c.b, a, b, help)
		}
	}
}

// Every screen fills its terminal exactly: no line too many (the composer
// grows, the panes have separators) and none wider than the terminal.
func TestEveryScreenFitsItsSize(t *testing.T) {
	for _, sc := range scenes {
		lines := strings.Split(ansi.Strip(sceneView(t, sc.id)), "\n")
		if len(lines) != sc.rows {
			t.Errorf("%s: %d lines on a %d-line terminal", sc.id, len(lines), sc.rows)
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > sc.cols {
				t.Errorf("%s: line %d is %d wide (terminal %d): %q", sc.id, i, w, sc.cols, l)
			}
		}
	}
}

func TestDetailShowsHiddenWorkspaces(t *testing.T) {
	if v := ansi.Strip(sceneView(t, "detail-shop")); !strings.Contains(v, "+1 more workspace") {
		t.Fatalf("the fifth workspace is hidden without a note:\n%s", v)
	}
}

func TestResumeHintIsComplete(t *testing.T) {
	if v := ansi.Strip(sceneView(t, "overview-external")); !strings.Contains(v, "2b8f6a1d4e90") {
		t.Fatalf("resume command cut off:\n%s", v)
	}
}

// The pane separators reach down to every rule under a row of panes: no
// blank line between the rows, none above the workspace strip.
func TestDetailPanesFillTheirHeight(t *testing.T) {
	for _, id := range []string{"detail-shop", "detail-blog", "detail-80"} {
		lines := strings.Split(ansi.Strip(sceneView(t, id)), "\n")
		for i, l := range lines {
			if i > 1 && (strings.HasPrefix(l, "━") || strings.HasPrefix(l, "────")) && !strings.Contains(lines[i-1], "│") {
				t.Fatalf("%s: gap above line %d: %q\n%s", id, i, lines[i-1], strings.Join(lines, "\n"))
			}
		}
	}
}

// Without colors there is no reverse video either: a > marks the row.
func TestNoColorMarksTheSelection(t *testing.T) {
	v := sceneView(t, "overview-nocolor")
	if strings.Contains(v, "\x1b[") {
		t.Fatalf("styles despite NO_COLOR:\n%q", v)
	}
	if !strings.Contains(v, "> ⚠ checkout-v2") {
		t.Fatalf("selection not marked:\n%s", v)
	}
}

func TestOfflineSaysWhatToDo(t *testing.T) {
	v := ansi.Strip(sceneView(t, "offline"))
	for _, want := range []string{"sulky daemon", "sulky install", "connects by itself", "connect: no such file or directory"} {
		if !strings.Contains(v, want) {
			t.Fatalf("offline screen misses %q:\n%s", want, v)
		}
	}
}

// After an answer the session leaves the inbox: the selection stays with
// its workspace instead of jumping to whatever is on top.
func TestSelectionStaysWithTheWorkspace(t *testing.T) {
	for _, sc := range scenes {
		if sc.id != "overview-answered" {
			continue
		}
		m, v := renderScene(t, sc)
		it, ok := m.selected()
		if !ok || it.section != "board" || it.ref != "shop/fix-tax" {
			t.Fatalf("selection moved to %+v", it)
		}
		if !strings.Contains(ansi.Strip(v), "fix-tax  running") {
			t.Fatalf("the pane does not show the answered session:\n%s", ansi.Strip(v))
		}
	}
}

// The diff says where it is; from 100 columns a file list marks the file.
func TestDiffShowsWhereYouAre(t *testing.T) {
	v := ansi.Strip(sceneView(t, "diff-scrolled"))
	if !strings.Contains(v, "file 2 of 4: src/cart/AddressStep.tsx") || !strings.Contains(v, "› src/cart/AddressStep.tsx") {
		t.Fatalf("position or file list missing:\n%s", v)
	}
	if !strings.Contains(v, "shop/api") || !strings.Contains(v, "routes/shipping.go") {
		t.Fatalf("the file list misses the second repo:\n%s", v)
	}
	narrow := ansi.Strip(sceneView(t, "diff-80"))
	if strings.Contains(narrow, "›") || !strings.Contains(narrow, "file 4 of 4: routes/shipping.go") {
		t.Fatalf("80 columns: no file list, but the position:\n%s", narrow)
	}
}

// Long names: an entry keeps most of the workspace's title, the project
// gives way first, the age stays.
func TestInboxRefKeepsTheWorkspace(t *testing.T) {
	v := ansi.Strip(sceneView(t, "overview-crowded"))
	if !strings.Contains(v, "refactor-authentication-midd") || !strings.Contains(v, " · customer-") {
		t.Fatalf("inbox entry:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if strings.HasPrefix(l, "WAITING      refactor-") && !strings.HasSuffix(strings.TrimSpace(strings.Split(l, "│")[0]), "h") {
			t.Fatalf("the age is cut off: %q", l)
		}
	}
}

func TestShortRef(t *testing.T) {
	for _, c := range []struct {
		ref  string
		w    int
		want string
	}{
		{"shop/main", 20, "shop/main"},
		{"customer-portal-frontend/checkout", 24, "customer-porta…/checkout"},
		{"customer-portal-frontend/refactor-authentication-middleware", 30, "customer-…/refactor-authentic…"},
	} {
		if got := shortRef(c.ref, c.w); got != c.want || ansi.StringWidth(got) > c.w {
			t.Errorf("shortRef(%q, %d) = %q, want %q", c.ref, c.w, got, c.want)
		}
	}
}

// A column of width zero or less prints nothing, not the full word.
func TestTruncateZeroWidth(t *testing.T) {
	for _, w := range []int{0, -1} {
		if got := truncate("State", w); got != "" {
			t.Errorf("truncate(%q, %d) = %q, want %q", "State", w, got, "")
		}
	}
}

// A failed setup is an inbox entry; its pane ends with the setup output.
func TestSetupFailureScreen(t *testing.T) {
	v := ansi.Strip(sceneView(t, "overview-ws-error"))
	colored := sceneView(t, "overview") // there the entry is not selected (reverse video is plain)
	red := lipgloss.NewStyle().Foreground(cRed).Bold(true).Render("SETUP FAILED")
	if !strings.Contains(colored, red) {
		t.Fatalf("the SETUP label is not in the error color:\n%q", colored)
	}
	for _, want := range []string{"SETUP FAILED vpn-certs · infra", "setup failed: ./scripts/setup.sh exited with 2", "permission denied (token expired?)", "u rerun setup", "1 setup failed"} {
		if !strings.Contains(v, want) {
			t.Fatalf("misses %q:\n%s", want, v)
		}
	}
}

// The composer grows with its text and keeps the screen size.
func TestComposerGrows(t *testing.T) {
	v := ansi.Strip(sceneView(t, "input-80"))
	lines := strings.Split(v, "\n")
	if len(lines) != 24 {
		t.Fatalf("%d lines", len(lines))
	}
	var text []string
	for _, l := range lines {
		if strings.HasPrefix(l, "┃ ") {
			text = append(text, l)
		}
	}
	if len(text) != 4 || !strings.HasPrefix(text[3], "┃ Then run the search tests.") {
		t.Fatalf("composer lines %q:\n%s", text, v)
	}
	if !strings.Contains(v, "answer → search-ui") || !strings.Contains(v, "alt+enter new line") {
		t.Fatalf("composer label:\n%s", v)
	}
}
