package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultFromEnv(t *testing.T) {
	t.Setenv("SULKY_HOME", "rel/home")
	l, err := Default()
	if err != nil || !filepath.IsAbs(l.Home) || !strings.HasSuffix(l.Home, "rel/home") {
		t.Fatalf("%+v %v", l, err)
	}
	t.Setenv("SULKY_HOME", "")
	if l, _ := Default(); filepath.Base(l.Home) != ".sulky" {
		t.Fatalf("default home %s", l.Home)
	}
}

// Ensure creates private directories, and makes existing ones private.
func TestEnsurePrivate(t *testing.T) {
	l := Layout{Home: filepath.Join(t.TempDir(), "h")}
	os.MkdirAll(l.RunDir(), 0o755)
	if err := l.Ensure(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{l.Home, l.RunDir(), l.ShimSocketDir(), l.SessionsDir(), l.Worktrees(), l.LogDir()} {
		if st, err := os.Stat(d); err != nil || st.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", d, st.Mode().Perm(), err)
		}
	}
}

func TestCheckSocket(t *testing.T) {
	if err := CheckSocket("/tmp/" + strings.Repeat("x", MaxSocketPath-5)); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if err := CheckSocket("/tmp/" + strings.Repeat("x", MaxSocketPath)); err == nil || !strings.Contains(err.Error(), "SULKY_HOME") {
		t.Fatalf("over the limit: %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{"~": home, "~/x": filepath.Join(home, "x"), "/abs": "/abs", "~user/x": "~user/x"} {
		if got := ExpandHome(in); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
	}
}
