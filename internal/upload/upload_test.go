package upload

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// A name is one safe path element: the last element of what was given, no
// control characters, no hidden file, valid UTF-8, at most MaxName bytes
// with the extension kept; "file" when nothing is left.
func TestSanitizeName(t *testing.T) {
	long := strings.Repeat("ä", 100) + ".pdf" // 200 bytes of stem
	for _, c := range []struct{ in, want string }{
		{"report.pdf", "report.pdf"},
		{"a/b/c.txt", "c.txt"},
		{`..\..\win.ini`, "win.ini"},
		{"../../etc/passwd", "passwd"},
		{".bashrc", "bashrc"},
		{"...", "file"},
		{"", "file"},
		{"/", "file"},
		{"na\x00me\x1b[0m.txt", "name[0m.txt"},
		{"  spaced name .txt", "spaced name .txt"},
		{"bad\xffutf8.txt", "badutf8.txt"},
		{"line\nbreak .txt", "linebreak.txt"},
		{"Bildschirmfoto 2026-12-31 um 10.00.png", "Bildschirmfoto 2026-12-31 um 10.00.png"},
	} {
		if got := SanitizeName(c.in); got != c.want {
			t.Errorf("SanitizeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	got := SanitizeName(long)
	if len(got) > MaxName || !utf8.ValidString(got) || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("a long name came out as %q (%d bytes)", got, len(got))
	}
	if got := SanitizeName(strings.Repeat("x", 300)); len(got) != MaxName {
		t.Errorf("a long name without extension is %d bytes", len(got))
	}
	if got := FinalName("abcdefghijkl", "../x.pdf"); got != "abcdef-x.pdf" {
		t.Errorf("FinalName = %q", got)
	}
}

// Open makes .sulky/uploads with mode 0700, and refuses to go through a
// symlink or a file in the place of either folder.
func TestOpenSafety(t *testing.T) {
	ws := t.TempDir()
	if _, err := Open(ws, false); !errors.Is(err, ErrNone) {
		t.Fatalf("no folder yet: %v", err)
	}
	f, err := Open(ws, true)
	if err != nil {
		t.Fatal(err)
	}
	file, err := f.Create("a.part")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if _, err := f.Create("a.part"); err == nil {
		t.Error("Create replaced an existing file")
	}
	f.Close()
	for _, p := range []string{Parent, Dir} {
		if fi, err := os.Stat(filepath.Join(ws, p)); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", p, fi, err)
		}
	}
	if fi, _ := os.Stat(filepath.Join(ws, Dir, "a.part")); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode())
	}

	outside := t.TempDir()
	for name, setup := range map[string]func(ws string){
		"symlinked .sulky": func(ws string) { os.Symlink(outside, filepath.Join(ws, Parent)) },
		"symlinked uploads": func(ws string) {
			os.Mkdir(filepath.Join(ws, Parent), 0o700)
			os.Symlink(outside, filepath.Join(ws, Dir))
		},
		".sulky is a file": func(ws string) { os.WriteFile(filepath.Join(ws, Parent), nil, 0o600) },
		"uploads is a file": func(ws string) {
			os.Mkdir(filepath.Join(ws, Parent), 0o700)
			os.WriteFile(filepath.Join(ws, Dir), nil, 0o600)
		},
		"relative symlink":  func(ws string) { os.Symlink("../", filepath.Join(ws, Parent)) },
		"dangling symlink":  func(ws string) { os.Symlink(filepath.Join(outside, "nope"), filepath.Join(ws, Parent)) },
		"symlink to itself": func(ws string) { os.Symlink(Parent, filepath.Join(ws, Parent)) },
		"uploads dangling": func(ws string) {
			os.Mkdir(filepath.Join(ws, Parent), 0o700)
			os.Symlink("/nonexistent", filepath.Join(ws, Dir))
		},
		"uploads to .sulky": func(ws string) { os.Mkdir(filepath.Join(ws, Parent), 0o700); os.Symlink("..", filepath.Join(ws, Dir)) },
	} {
		t.Run(name, func(t *testing.T) {
			ws := t.TempDir()
			setup(ws)
			for _, create := range []bool{false, true} {
				if _, err := Open(ws, create); !errors.Is(err, ErrUnsafe) {
					t.Errorf("create=%v: %v, want ErrUnsafe", create, err)
				}
			}
			if es, _ := os.ReadDir(outside); len(es) != 0 {
				t.Errorf("something was written outside: %v", es)
			}
		})
	}
}

// Entries are listed with the size of what a folder holds; Used leaves
// the uploads in flight out; Doomed picks the stale parts nobody holds and,
// with a keep age, what is older than that.
func TestListUsedDoomed(t *testing.T) {
	ws := t.TempDir()
	f, err := Open(ws, true)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dir := filepath.Join(ws, Dir)
	write := func(rel, data string, age time.Duration) {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-age)
		os.Chtimes(p, old, old)
	}
	const day = 24 * time.Hour
	write("aaaaaa-new.pdf", "12345", time.Hour)
	write("bbbbbb-old.pdf", "123", 20*day)
	write(".up-live.part", "1234567", time.Hour)
	write(".up-dead.part", "12", time.Hour)
	write(".up-fresh.part", "1", time.Second)
	write("unpacked/inner/x.txt", "123456789", 20*day)
	os.Chtimes(filepath.Join(dir, "unpacked"), time.Now().Add(-20*day), time.Now().Add(-20*day))
	os.Symlink("/etc/passwd", filepath.Join(dir, "link"))
	es, err := f.List()
	if err != nil {
		t.Fatal(err)
	}
	if got := Used(es); got != 5+3+9 {
		t.Errorf("Used = %d", got)
	}
	live := map[string]bool{".up-live.part": true}
	now := time.Now()
	names := func(keep time.Duration) []string {
		d := Doomed(es, now, 10*time.Minute, keep, live)
		slices.Sort(d)
		return d
	}
	if got := names(0); !slices.Equal(got, []string{".up-dead.part"}) {
		t.Errorf("without keep: %v", got)
	}
	if got := names(14 * day); !slices.Equal(got, []string{".up-dead.part", "bbbbbb-old.pdf", "unpacked"}) {
		t.Errorf("with keep: %v", got)
	}
	for _, n := range names(14 * day) {
		if err := f.Remove(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Remove("nothing-here"); err != nil {
		t.Error(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 4 { // new, live part, fresh part, the symlink we never touch
		t.Errorf("left: %v", left)
	}
}

// ".sulky/" goes into the repository's info/exclude once: of a plain
// checkout in its .git, of a linked worktree in the common git directory;
// a folder without git gets nothing.
func TestExclude(t *testing.T) {
	main := t.TempDir()
	os.MkdirAll(filepath.Join(main, ".git", "info"), 0o755)
	os.WriteFile(filepath.Join(main, ".git", "info", "exclude"), []byte("# mine\n*.log"), 0o644) // no final newline
	for range 3 {
		if err := Exclude(main); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(filepath.Join(main, ".git", "info", "exclude"))
	if string(got) != "# mine\n*.log\n.sulky/\n" {
		t.Errorf("exclude = %q", got)
	}

	// A linked worktree: .git is a file naming <common>/worktrees/<name>, which names its common dir.
	wt := t.TempDir()
	gitdir := filepath.Join(main, ".git", "worktrees", "wt")
	os.MkdirAll(gitdir, 0o755)
	os.WriteFile(filepath.Join(gitdir, "commondir"), []byte("../..\n"), 0o644)
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o644)
	if want := filepath.Join(main, ".git", "info", "exclude"); filepath.Clean(ExcludeFile(wt)) != want {
		t.Errorf("worktree exclude = %q, want %q", ExcludeFile(wt), want)
	}
	if err := Exclude(wt); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(main, ".git", "info", "exclude")); strings.Count(string(got), ".sulky/") != 1 {
		t.Errorf("worktree wrote a second line: %q", got)
	}

	// No exclude file yet: made.
	fresh := t.TempDir()
	os.Mkdir(filepath.Join(fresh, ".git"), 0o755)
	if err := Exclude(fresh); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(fresh, ".git", "info", "exclude")); string(got) != ".sulky/\n" {
		t.Errorf("fresh exclude = %q", got)
	}
	plain := t.TempDir()
	if err := Exclude(plain); err != nil || ExcludeFile(plain) != "" {
		t.Errorf("a folder without git: %v %q", err, ExcludeFile(plain))
	}
}

// A folder becomes one tar of regular files and folders under its own name;
// symlinks stay out, and one that holds more than the limit is refused.
func TestPackDir(t *testing.T) {
	root := filepath.Join(t.TempDir(), "shots")
	os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644)
	os.WriteFile(filepath.Join(root, "sub", "b.bin"), []byte{0, 1, 2}, 0o755)
	os.Symlink("/etc/passwd", filepath.Join(root, "evil"))
	os.Symlink("sub", filepath.Join(root, "dirlink"))
	tmp := t.TempDir()
	tb, err := PackDir(root, tmp, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if tb.Name != "shots.tar" || tb.Files != 2 || tb.Skipped != 2 || len(tb.SHA256) != 64 {
		t.Errorf("%+v", tb)
	}
	f, err := os.Open(tb.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := map[string]string{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			t.Errorf("%s is type %c", h.Name, h.Typeflag)
		}
		b, _ := io.ReadAll(tr)
		got[h.Name] = string(b)
	}
	want := map[string]string{"shots/": "", "shots/a.txt": "hello", "shots/sub/": "", "shots/sub/b.bin": "\x00\x01\x02"}
	if len(got) != len(want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	var tooBig *ErrTooBig
	if _, err := PackDir(root, tmp, 7); !errors.As(err, &tooBig) {
		t.Errorf("over the limit: %v", err)
	}
	if es, _ := os.ReadDir(tmp); len(es) != 1 {
		t.Errorf("a refused folder left a temp file: %v", es)
	}
}
