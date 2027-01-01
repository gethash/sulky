package testhook

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestHooksNeedAThrowawayHome: a hook set in a process whose SULKY_HOME is
// the person's own (or absent) is ignored, so a stray variable in a release
// environment never replaces gh, a poster or a wait.
func TestHooksNeedAThrowawayHome(t *testing.T) {
	slashTmp, err := os.MkdirTemp("/tmp", "sk-hook")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(slashTmp) })
	tmp := t.TempDir() // under os.TempDir(), the other temp root
	t.Setenv("SULKY_TEST_HOOK", "5s")
	for _, c := range []struct {
		name, home string
		ok         bool
	}{
		{"a home under /tmp", slashTmp, true},
		{"a home under os.TempDir", tmp, true},
		{"no SULKY_HOME", "", false},
		{"the person's home", "/etc", false},
		{"a home that is not there", "/tmp/sk-hook-missing-home", false},
		{"the temp dir itself", "/tmp", false},
		{"a home outside the temp dirs", t.TempDir() + "/../..", false},
	} {
		t.Setenv("SULKY_HOME", c.home)
		v, ok := Lookup("SULKY_TEST_HOOK")
		if ok != c.ok || (ok && v != "5s") {
			t.Errorf("%s: Lookup = %q, %v; want ok %v", c.name, v, ok, c.ok)
		}
		if got := Get("SULKY_TEST_HOOK"); (got != "") != c.ok {
			t.Errorf("%s: Get = %q", c.name, got)
		}
		if got := Duration("SULKY_TEST_HOOK"); (got == 5*time.Second) != c.ok {
			t.Errorf("%s: Duration = %v", c.name, got)
		}
	}
}

// TestLookupKeepsEmptyValues: an empty value is a value (SYSTEM_ENDS= means
// "none"), an unset variable is not.
func TestLookupKeepsEmptyValues(t *testing.T) {
	t.Setenv("SULKY_HOME", t.TempDir())
	t.Setenv("SULKY_TEST_HOOK_EMPTY", "")
	if v, ok := Lookup("SULKY_TEST_HOOK_EMPTY"); !ok || v != "" {
		t.Errorf("empty hook: %q, %v", v, ok)
	}
	if _, ok := Lookup("SULKY_TEST_HOOK_UNSET_X"); ok {
		t.Error("an unset hook counts as set")
	}
}

func TestDuration(t *testing.T) {
	t.Setenv("SULKY_HOME", t.TempDir())
	for in, want := range map[string]time.Duration{"300ms": 300 * time.Millisecond, "": 0, "soon": 0, "0s": 0, "-1s": 0} {
		t.Setenv("SULKY_TEST_HOOK", in)
		if got := Duration("SULKY_TEST_HOOK"); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestWithin(t *testing.T) {
	for _, c := range []struct {
		dir, p string
		ok     bool
	}{
		{"/a", "/a/b", true}, {"/a", "/a", false}, {"/a", "/ab", false}, {"/a/b", "/a", false}, {"/a", "/a/../b", false},
	} {
		if got := Within(c.dir, c.p); got != c.ok {
			t.Errorf("Within(%q, %q) = %v", c.dir, c.p, got)
		}
	}
}

var (
	hookName   = regexp.MustCompile(`SULKY_TEST_[A-Z0-9_]+`)
	directRead = regexp.MustCompile(`os\.(Getenv|LookupEnv)\(\s*"SULKY_TEST_`)
)

// TestEveryHookIsDocumentedAndRead: production code reads a SULKY_TEST_*
// variable only through this package (so the gate holds everywhere), and
// every hook it names is listed in docs/testing.md.
func TestEveryHookIsDocumentedAndRead(t *testing.T) {
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "testing.md"))
	if err != nil {
		t.Fatal(err)
	}
	var missing, direct []string
	seen := map[string]bool{}
	for _, dir := range []string{"internal", "cmd", "spike"} {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			src, rerr := os.ReadFile(p)
			if rerr != nil {
				return nil
			}
			if directRead.Match(src) {
				direct = append(direct, p)
			}
			for _, n := range hookName.FindAllString(string(src), -1) {
				if !seen[n] && !strings.Contains(string(doc), "`"+n) {
					missing = append(missing, n)
				}
				seen[n] = true
			}
			return nil
		})
	}
	if len(seen) == 0 {
		t.Fatal("found no SULKY_TEST_ names: the scan is broken")
	}
	if len(direct) > 0 {
		t.Errorf("read a SULKY_TEST_ variable without testhook: %v", direct)
	}
	if len(missing) > 0 {
		t.Errorf("not listed in docs/testing.md: %v", missing)
	}
}
