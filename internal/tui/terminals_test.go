package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/terminal"
)

// t: the picker attaches, renames, opens and stops terminals.
func TestTerminalPicker(t *testing.T) {
	m, r := conceptModel(t, nil)
	pick(m, "board", "shop/round-tax")
	key(t, m, "t")
	if m.view != viewTerminals || len(m.terms.terms) != 5 {
		t.Fatalf("picker: %v %+v", m.view, m.terms)
	}
	v := plain(m)
	for _, want := range []string{"Terminals · Round tax per order · shop", "db shell    ● running   psql shop_dev", "tests       exit 1      go test ./...", "run         ● running   npm run dev · :10040"} {
		if !strings.Contains(v, want) {
			t.Fatalf("picker misses %q:\n%s", want, v)
		}
	}
	key(t, m, "j", "j", "j", "e") // db shell
	if m.mode != inputTermRename || m.input.Value() != "db shell" {
		t.Fatalf("rename: %v %q", m.mode, m.input.Value())
	}
	m.input.SetValue("")
	typeText(m, "postgres")
	key(t, m, "enter")
	if p := r.find(api.MTerminalRename); len(p) != 1 || !strings.Contains(p[0], `"id":"t-psql"`) || !strings.Contains(p[0], `"title":"postgres"`) {
		t.Fatalf("rename call: %v", p)
	}
	if !strings.Contains(plain(m), "postgres    ● running") {
		t.Fatalf("renamed row:\n%s", plain(m))
	}
	key(t, m, "n")
	typeText(m, "npm run storybook")
	key(t, m, "enter")
	if p := r.find(api.MTerminalOpen); len(p) != 1 || !strings.Contains(p[0], `"name":"npm"`) || !strings.Contains(p[0], `"command":"npm run storybook"`) {
		t.Fatalf("open call: %v", p)
	}
	key(t, m, "k", "x")
	if m.mode != inputConfirm || !strings.Contains(m.confirmText, "still running") {
		t.Fatalf("x asks first: %q", m.confirmText)
	}
	key(t, m, "y")
	if p := r.find(api.MTerminalKill); len(p) != 1 {
		t.Fatalf("kill call: %v", p)
	}
	key(t, m, "j", "j", "enter") // tests: ended, not a script
	if !m.flashErr || !strings.Contains(m.flash, "has ended (exit 1)") {
		t.Fatalf("enter on an ended terminal: %q", m.flash)
	}
	key(t, m, "esc")
	if m.view != viewOverview {
		t.Fatal("esc leaves the picker")
	}
}

func TestNewTermName(t *testing.T) {
	terms := []terminal.Info{{Name: "npm"}, {Name: "shell"}}
	for cmd, want := range map[string]string{"npm run dev": "npm-2", "": "shell-2", "./scripts/setup.sh": "setup.sh", "setup": "setup-2", "go test ./...": "go", "/usr/bin/psql shop": "psql",
		"…": "shell-2", "_tmp.sh x": "tmp.sh", "--watch": "watch", strings.Repeat("a", 60): strings.Repeat("a", 36), "ünï": "n", "$(date)": "date"} {
		got := newTermName(cmd, terms)
		if !termNameRule.MatchString(got) {
			t.Errorf("newTermName(%q) = %q breaks the daemon's rule", cmd, got)
		}
		if got != want {
			t.Errorf("newTermName(%q) = %q, want %q", cmd, got, want)
		}
	}
}

var termNameRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,39}$`)
