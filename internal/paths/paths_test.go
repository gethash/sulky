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

// TestResolveSocket holds the precedence of the client socket: --socket
// wins over $SULKY_SOCKET, which wins over the layout's; overrides become
// absolute and must fit a Unix socket path.
func TestResolveSocket(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	def, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		flag       string
		env        string
		want       string
		overridden bool
		wantErr    bool
	}{
		{"flag wins over env", "/run/flag.sock", "/run/env.sock", "/run/flag.sock", true, false},
		{"env wins over default", "", "/run/env.sock", "/run/env.sock", true, false},
		{"relative flag becomes absolute", "rel.sock", "", filepath.Join(wd, "rel.sock"), true, false},
		{"~ in env expands", "", "~/s.sock", filepath.Join(home, "s.sock"), true, false},
		{"default when both empty", "", "", def.APISocket(), false, false},
		{"too long errors", "/tmp/" + strings.Repeat("x", MaxSocketPath), "", "", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string {
				if k == "SULKY_SOCKET" {
					return tc.env
				}
				return ""
			}
			got, overridden, err := ResolveSocket(tc.flag, getenv)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want an error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v", err)
			}
			if got != tc.want {
				t.Errorf("ResolveSocket(%q, env %q) = %q, want %q", tc.flag, tc.env, got, tc.want)
			}
			if overridden != tc.overridden {
				t.Errorf("overridden = %v, want %v", overridden, tc.overridden)
			}
		})
	}
}
