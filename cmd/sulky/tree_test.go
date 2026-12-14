package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// parse finds the command for words in a fresh tree and parses its flags
// and arguments the way Execute would, without running it.
func parse(t *testing.T, words ...string) (*cobra.Command, error) {
	t.Helper()
	c, rest, err := newRoot().Find(words)
	if err != nil {
		return c, err
	}
	if err := c.ParseFlags(rest); err != nil {
		return c, err
	}
	return c, c.ValidateArgs(c.Flags().Args())
}

// The spellings scripts used before the names were made one keep working,
// hidden from help.
func TestOldSpellingsStillWork(t *testing.T) {
	for _, tc := range []struct {
		words      []string
		flag, want string
	}{
		{[]string{"search", "hello", "--ws", "web/feat"}, "workspace", "web/feat"},
		{[]string{"search", "hello", "--workspace", "web/feat"}, "workspace", "web/feat"},
		{[]string{"policy", "test", "web", "--ws", "web/feat"}, "workspace", "web/feat"},
		{[]string{"ws", "prune", "-p", "web"}, "project", "web"},
		{[]string{"ws", "prune", "--project", "web"}, "project", "web"},
		{[]string{"ws", "new", "web", "-p", "fix it"}, "prompt", "fix it"},
	} {
		c, err := parse(t, tc.words...)
		if err != nil {
			t.Errorf("%v: %v", tc.words, err)
			continue
		}
		if got, _ := c.Flags().GetString(tc.flag); got != tc.want {
			t.Errorf("%v: --%s = %q, want %q", tc.words, tc.flag, got, tc.want)
		}
	}
	for _, words := range [][]string{{"search", "--help"}, {"policy", "test", "--help"}, {"ws", "prune", "--help"}} {
		c, _, _ := newRoot().Find(words[:len(words)-1])
		usage := c.UsageString()
		if strings.Contains(usage, "--ws ") || strings.Contains(usage, "-p,") {
			t.Errorf("%s shows an old spelling:\n%s", c.CommandPath(), usage)
		}
	}
}

func TestYesEverywhereItConfirms(t *testing.T) {
	for _, words := range [][]string{
		{"project", "rm", "web", "-y"},
		{"project", "set", "web", "mode=default", "-y"},
		{"ws", "prune", "-y"},
		{"s", "fork", "web/feat", "--files", "-y"},
		{"s", "set", "web/feat", "--mode", "bypass", "-y"},
		{"approve", "k3v7q2m4x8ab:17", "-y"},
		{"deny", "k3v7q2m4x8ab:17", "-y"},
	} {
		c, err := parse(t, words...)
		if err != nil {
			t.Errorf("%v: %v", words, err)
			continue
		}
		if yes, _ := c.Flags().GetBool("yes"); !yes {
			t.Errorf("%v: -y did not set --yes", words)
		}
	}
	// -y never stands for --force: archive's override stays its own flag.
	if _, err := parse(t, "ws", "archive", "web/feat", "-y"); err == nil {
		t.Error("ws archive took -y")
	}
}

func TestExtraArgumentsFail(t *testing.T) {
	for words, want := range map[string]string{
		"status extra":         `unknown command "extra" for "sulky status"`,
		"project ls web":       `unknown command "web" for "sulky project ls"`,
		"inbox web":            `unknown command "web" for "sulky inbox"`,
		"ws archiv web/feat":   `unknown command "archiv" for "sulky ws"`,
		"harness key nope":     `unknown command "nope" for "sulky harness key"`,
		"bogus":                `unknown command "bogus" for "sulky"`,
		"ws archive a b":       "accepts 1 arg(s), received 2",
		"ws term web/feat a b": "accepts between 1 and 2 arg(s), received 3",
	} {
		_, err := parse(t, strings.Fields(words)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("sulky %s: %v, want %q", words, err, want)
		}
	}
	if _, err := parse(t, "ws", "archiv"); err == nil || !strings.Contains(err.Error(), "Did you mean this?\n\tarchive") {
		t.Errorf("no suggestion: %v", err)
	}
	// A group alone still shows its help.
	if c, err := parse(t, "ws"); err != nil || !isGroup(c) {
		t.Errorf("sulky ws: %v", err)
	}
}
