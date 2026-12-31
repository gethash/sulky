package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// blobServer answers like workspace.blob, chunk bytes at a time.
func blobServer(data []byte, chunk int) func(off int64) (api.WorkspaceBlobResult, error) {
	s := sha256.Sum256(data)
	sum := hex.EncodeToString(s[:])
	return func(off int64) (api.WorkspaceBlobResult, error) {
		end := min(off+int64(chunk), int64(len(data)))
		b := data[off:end]
		return api.WorkspaceBlobResult{Path: "f", Offset: off, Length: len(b), Data: b, Size: int64(len(data)), SHA256: sum}, nil
	}
}

// TestDownloadBlob: chunks are joined and checked, the target appears whole
// or not at all, and an existing one stays unless --force.
func TestDownloadBlob(t *testing.T) {
	data := make([]byte, 10_000)
	for i := range data {
		data[i] = byte(i * 7)
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "out.bin")
	size, sum, err := downloadBlob(blobServer(data, 3000), dst, false, nil)
	if got, _ := os.ReadFile(dst); err != nil || size != int64(len(data)) || !bytes.Equal(got, data) || len(sum) != 64 {
		t.Fatalf("download: %d %v", size, err)
	}
	if fi, _ := os.Stat(dst); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode())
	}
	if _, _, err := downloadBlob(blobServer(data[:5], 2), dst, false, nil); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("replaced without --force: %v", err)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, data) {
		t.Fatal("the target changed")
	}
	if _, _, err := downloadBlob(blobServer(data[:5], 2), dst, true, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, data[:5]) {
		t.Fatal("--force did not replace")
	}
	var buf bytes.Buffer
	if _, _, err := downloadBlob(blobServer(data, 4096), "-", false, &buf); err != nil || !bytes.Equal(buf.Bytes(), data) {
		t.Fatalf("stdout: %v", err)
	}
	// An empty file is one empty chunk.
	empty := filepath.Join(dir, "empty")
	if _, _, err := downloadBlob(blobServer(nil, 10), empty, false, nil); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(empty); err != nil || fi.Size() != 0 {
		t.Fatalf("empty: %v", err)
	}

	// Failures leave nothing behind: a wrong hash, a file that changed
	// between chunks, an answer that stops short, an error from the daemon.
	next := blobServer(data, 3000)
	for name, src := range map[string]func(int64) (api.WorkspaceBlobResult, error){
		"hash": func(off int64) (api.WorkspaceBlobResult, error) {
			r, _ := next(off)
			r.Data = bytes.Clone(r.Data)
			r.Data[0] ^= 1
			return r, nil
		},
		"changed": func(off int64) (api.WorkspaceBlobResult, error) {
			r, _ := next(off)
			if off > 0 {
				r.SHA256 = strings.Repeat("0", 64)
			}
			return r, nil
		},
		"short": func(off int64) (api.WorkspaceBlobResult, error) {
			r, _ := next(off)
			if off > 0 {
				r.Data, r.Length = nil, 0
			}
			return r, nil
		},
		"error": func(off int64) (api.WorkspaceBlobResult, error) { return api.WorkspaceBlobResult{}, errors.New("gone") },
	} {
		failed := filepath.Join(dir, "failed-"+name)
		if _, _, err := downloadBlob(src, failed, false, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Lstat(failed); err == nil {
			t.Errorf("%s: a target was left", name)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*.part-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
