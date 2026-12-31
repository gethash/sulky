package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/gethash/sulky/internal/store"
)

// TestOpenBlobUploads: in a workspace of several repos the agent's directory
// lies outside them, and only its .sulky/uploads folder is open besides the
// repos, as long as nothing on the way links out.
func TestOpenBlobUploads(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "a")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600)
	os.WriteFile(filepath.Join(root, "top.txt"), []byte("top"), 0o644) // beside the repos, not in them
	w := store.Workspace{ProjectID: "p", Name: "w", Path: root, Repos: []store.WorkspaceRepo{{RepoID: "p/a", Path: repo}, {RepoID: "p/b", Path: filepath.Join(root, "b")}}}

	open := func(repo, path string) error {
		b, err := OpenBlob(w, repo, path)
		if err == nil {
			b.Close()
		}
		return err
	}
	up := filepath.Join(root, ".sulky", "uploads")
	// The folder is not there yet: nothing to read, and no panic.
	if err := open("", filepath.Join(up, "x.bin")); err == nil {
		t.Fatal("read a file of a missing uploads folder")
	}
	os.MkdirAll(filepath.Join(up, "sub"), 0o755)
	os.WriteFile(filepath.Join(up, "x.bin"), []byte{0, 1, 2}, 0o644)
	os.WriteFile(filepath.Join(up, "sub", "y.bin"), []byte{3}, 0o644)
	os.MkdirAll(filepath.Join(up, ".git"), 0o755)
	os.WriteFile(filepath.Join(up, ".git", "config"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(up, "esc"))
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(up, "link"))

	b, err := OpenBlob(w, "", filepath.Join(up, "x.bin"))
	if err != nil || b.Repo != "" || b.Path != ".sulky/uploads/x.bin" || b.Size != 3 {
		t.Fatalf("absolute: %+v %v", b, err)
	}
	b.Close()
	for _, p := range []string{".sulky/uploads/x.bin", ".sulky/uploads/sub/y.bin"} {
		if err := open("", p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, c := range []struct{ repo, path string }{
		{"", filepath.Join(root, "top.txt")},      // the agent's directory, not its uploads
		{"", "top.txt"},                           // likewise, relative
		{"", ".sulky/uploads"},                    // the folder itself
		{"", ".sulky/uploads/../top.txt"},         // a way out
		{"", filepath.Join(up, "..", "top.txt")},  // likewise, absolute
		{"", filepath.Join(up, ".git", "config")}, // git's directory by any name
		{"", filepath.Join(up, "esc", "secret")},  // a directory on the way links out
		{"", filepath.Join(up, "link")},           // a link
		{"a", ".sulky/uploads/x.bin"},             // relative to a repo, not to the workspace
		{"", filepath.Join(outside, "secret")},    // nowhere near
	} {
		if err := open(c.repo, c.path); err == nil {
			t.Errorf("%+v: opened", c)
		}
	}

	// An uploads folder that links out of the workspace opens nothing.
	os.RemoveAll(up)
	os.Symlink(outside, up)
	if err := open("", filepath.Join(up, "secret")); err == nil {
		t.Error("opened a file through an uploads folder that links out")
	}
}

// TestHashCacheBounded: the cache keeps a bounded number of hashes, the
// oldest going first, and a key's hash is replaced in place.
func TestHashCacheBounded(t *testing.T) {
	var c HashCache
	for i := range hashCacheCap + 10 {
		c.Put(fmt.Sprint(i), "h")
	}
	if len(c.m) != hashCacheCap || len(c.order) != hashCacheCap {
		t.Fatalf("%d hashes kept", len(c.m))
	}
	if _, ok := c.Get("0"); ok {
		t.Error("the oldest hash stayed")
	}
	if _, ok := c.Get(fmt.Sprint(hashCacheCap + 9)); !ok {
		t.Error("the newest hash went")
	}
	c.Put("20", "new")
	if h, _ := c.Get("20"); h != "new" || len(c.m) != hashCacheCap {
		t.Errorf("replacing: %q, %d kept", h, len(c.m))
	}
}
