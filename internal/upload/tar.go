package upload

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Tarball is a folder packed into one file, ready to upload.
type Tarball struct {
	Path    string // the temp file; the caller removes it
	Name    string // <folder>.tar
	Size    int64
	SHA256  string // hex
	Files   int    // regular files packed
	Skipped int    // symlinks and special files left out
}

// ErrTooBig: a folder holds more than the daemon would take.
type ErrTooBig struct {
	Folder string
	Limit  int64
}

func (e *ErrTooBig) Error() string {
	return fmt.Sprintf("%s holds more than %s, the most a daemon takes", e.Folder, SizeText(e.Limit))
}

// PackDir packs a folder into a tar file in tmpDir: regular files and
// folders only (a symlink would pull in what it points at, a device or
// socket has no content), with names under the folder's own name. It stops
// before writing anything when the files add up to more than limit bytes.
// The tar's own headers add a little over what the files hold, so limit
// is checked again on the finished file.
func PackDir(dir, tmpDir string, limit int64) (Tarball, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Tarball{}, err
	}
	base := filepath.Base(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil { // the folder itself may be a link; what is inside never is followed
		abs = real
	}
	var total int64
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if total += fi.Size(); total > limit {
				return &ErrTooBig{Folder: base, Limit: limit}
			}
		}
		return nil
	})
	if err != nil {
		return Tarball{}, err
	}
	f, err := os.CreateTemp(tmpDir, "sulky-upload-*.tar")
	if err != nil {
		return Tarball{}, err
	}
	tb := Tarball{Path: f.Name(), Name: base + ".tar"}
	fail := func(err error) (Tarball, error) {
		f.Close()
		os.Remove(tb.Path)
		return Tarball{}, err
	}
	h := sha256.New()
	tw := tar.NewWriter(io.MultiWriter(f, h))
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			tb.Skipped++
			return nil
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		rel = filepath.Join(base, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(fi, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if d.IsDir() {
			hdr.Name += "/"
			return tw.WriteHeader(hdr)
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		hdr.Size = fi.Size() // the header says what is read: a file that grew is cut, one that shrank fails
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := io.Copy(tw, io.LimitReader(src, hdr.Size)); err != nil {
			return err
		}
		tb.Files++
		return nil
	})
	if err == nil {
		err = tw.Close()
	}
	if err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tb.Path)
		return Tarball{}, err
	}
	fi, err := os.Stat(tb.Path)
	if err != nil {
		os.Remove(tb.Path)
		return Tarball{}, err
	}
	if tb.Size = fi.Size(); tb.Size > limit {
		os.Remove(tb.Path)
		return Tarball{}, &ErrTooBig{Folder: base, Limit: limit}
	}
	tb.SHA256 = hex.EncodeToString(h.Sum(nil))
	return tb, nil
}

// SizeText writes a size as people read it: 4.2 MB.
func SizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// FolderNote tells the agent that a folder came as a tar: tarName is the
// archive's name (<folder>.tar), relative where the daemon kept it under
// the workspace (UploadCommitResult.Relative).
func FolderNote(tarName, relative string) string {
	folder := strings.TrimSuffix(tarName, ".tar")
	return fmt.Sprintf("The folder %s is attached as the tar archive %s, in this workspace. Unpack it first with `tar -xf %s -C %s`; the files are then in %s/.",
		folder, relative, relative, Dir, filepath.ToSlash(filepath.Join(Dir, folder)))
}
