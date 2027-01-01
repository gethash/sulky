package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseCloneURL(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]CloneURL{
		"https://github.com/gethash/sulky.git":      {"https://github.com/gethash/sulky.git", "sulky"},
		"https://github.com/gethash/sulky/":         {"https://github.com/gethash/sulky/", "sulky"},
		"ssh://git@host.example:2222/org/a.b.git":   {"ssh://git@host.example:2222/org/a.b.git", "a.b"},
		"git://host.example/x/y":                    {"git://host.example/x/y", "y"},
		"git@github.com:gethash/sulky.git":          {"git@github.com:gethash/sulky.git", "sulky"},
		"git@host.example:repo.git":                 {"git@host.example:repo.git", "repo"},
		"file:///srv/git/thing.git":                 {"file:///srv/git/thing.git", "thing"},
		"/srv/git/thing.git":                        {"/srv/git/thing.git", "thing"},
		"~/src/other/":                              {filepath.Join(home, "src/other"), "other"},
		"  https://example.org/a/b.git  ":           {"https://example.org/a/b.git", "b"},
		"HTTPS://example.org/a/Mixed_Case.git":      {"HTTPS://example.org/a/Mixed_Case.git", "Mixed_Case"},
		"https://user:pw@example.org/private/c.git": {"https://user:pw@example.org/private/c.git", "c"},
	} {
		got, err := ParseCloneURL(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "   ", "-oProxyCommand=x", "--upload-pack=x", "http://example.org/a.git", "ftp://example.org/a.git",
		"ext::sh -c x", "ext::sh", "fd::3", "foo::bar", "https://", "https://-host/a.git", "ssh://-oProxyCommand=x@host/a.git",
		"git@-host:a.git", "relative/path.git", "../a.git", "thing", "a b", "https://example.org/a\nb", "https://example.org/..",
		"file://remote.example/x.git", "https://example.org/", "/", "-",
	} {
		if got, err := ParseCloneURL(in); err == nil {
			t.Errorf("%q was accepted as %+v", in, got)
		}
	}
}

func TestRedactURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:s3cret@example.org/a/b.git": "https://user:***@example.org/a/b.git",
		"https://user:s3cret@example.org":         "https://user:***@example.org",
		"https://token@example.org/a.git":         "https://token@example.org/a.git",
		"https://example.org/a.git":               "https://example.org/a.git",
		"git@github.com:a/b.git":                  "git@github.com:a/b.git",
		"/srv/git/a.git":                          "/srv/git/a.git",
	} {
		if got := RedactURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestParseCloneProgress(t *testing.T) {
	for in, want := range map[string][2]any{
		"remote: Enumerating objects: 5, done.":                       {CloneCounting, -1},
		"remote: Counting objects: 100% (5/5), done.":                 {CloneCounting, 100},
		"remote: Compressing objects:  50% (1/2)":                     {CloneCompressing, 50},
		"Receiving objects:  42% (21/50), 1.20 MiB | 3.00 MiB/s":      {CloneReceiving, 42},
		"Resolving deltas: 100% (1/1), done.":                         {CloneResolving, 100},
		"Updating files:  10% (1/10)":                                 {CloneCheckout, 10},
		"Checking out files: 100% (3/3), done.":                       {CloneCheckout, 100},
		"Receiving objects: 100% (5/5), 1.00 KiB | 1.00 MiB/s, done.": {CloneReceiving, 100},
	} {
		phase, pct, ok := parseCloneProgress(in)
		if !ok || phase != want[0] || pct != want[1] {
			t.Errorf("%q: %q %d %v, want %v", in, phase, pct, ok, want)
		}
	}
	for _, in := range []string{"Cloning into 'x'...", "fatal: repository not found", "remote: Total 5 (delta 0)", ""} {
		if _, _, ok := parseCloneProgress(in); ok {
			t.Errorf("%q is no progress", in)
		}
	}
}

func TestReadHead(t *testing.T) {
	dir := t.TempDir()
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "on", ".git", "HEAD"), "ref: refs/heads/feature/x\n")
	write(filepath.Join(dir, "detached", ".git", "HEAD"), "0123456789012345678901234567890123456789\n")
	write(filepath.Join(dir, "unborn", ".git", "HEAD"), "ref: refs/heads/trunk\n")
	write(filepath.Join(dir, "wt", ".git"), "gitdir: ../elsewhere/wt.git\n")
	write(filepath.Join(dir, "elsewhere", "wt.git", "HEAD"), "ref: refs/heads/linked\n")
	write(filepath.Join(dir, "badlink", ".git"), "not a gitdir file\n")
	write(filepath.Join(dir, "plain", "file"), "x")
	if err := os.MkdirAll(filepath.Join(dir, "nohead", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Head{
		"on":       {Git: true, Branch: "feature/x"},
		"detached": {Git: true, Detached: true},
		"unborn":   {Git: true, Branch: "trunk"},
		"wt":       {Git: true, Branch: "linked"},
		"badlink":  {},
		"plain":    {},
		"nohead":   {Git: true},
		"missing":  {},
	} {
		if got := ReadHead(filepath.Join(dir, name)); got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}
