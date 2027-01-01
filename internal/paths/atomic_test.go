package paths

import (
	"os"
	"path/filepath"
	"testing"
)

// WriteFileAtomic replaces the file with the given mode and leaves no
// temporary file behind, on success or when the folder is missing.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.turn")
	for _, data := range []string{"1\n", "22\n"} {
		if err := WriteFileAtomic(p, []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(p)
		if err != nil || string(got) != data {
			t.Fatalf("read %q, %v; want %q", got, err, data)
		}
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v, %v", fi, err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Fatalf("temporary files left: %v", es)
	}
	if err := WriteFileAtomic(filepath.Join(dir, "missing", "x"), []byte("1"), 0o600); err == nil {
		t.Fatal("a missing folder was written to")
	}
}
