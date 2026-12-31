// Package upload is where a client's files land on the daemon's machine: a
// workspace's .sulky/uploads folder. It holds the rules the daemon and the
// clients share (the folder, the chunk size, how a name is made safe) and
// the one safe way to touch the folder: through an os.Root, so that nothing
// a workspace's own files do (a symlink in place of .sulky or uploads)
// can lead a write or a delete out of it.
package upload

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Where uploads live, relative to a workspace's path.
const (
	Parent = ".sulky"
	Dir    = ".sulky/uploads"
)

// ChunkSize is the most raw bytes one upload.put carries: as base64 it is
// 5.4 MB of JSON, far under api.MaxRequest and quick to write within the
// connection's deadline.
const ChunkSize = 4 << 20

// MaxName is the longest name an upload keeps, in bytes.
const MaxName = 120

// ShortID is how many characters of an upload's id go before its name.
const ShortID = 6

// A part file is an upload in flight: written to by put, renamed to its
// final name by commit.
const (
	partPrefix = ".up-"
	partSuffix = ".part"
)

// PartName is the name of the temp file of the upload with this id.
func PartName(id string) string { return partPrefix + id + partSuffix }

// IsPart reports whether a file name in the folder is an upload in flight.
func IsPart(name string) bool {
	return strings.HasPrefix(name, partPrefix) && strings.HasSuffix(name, partSuffix)
}

// FinalName is the name a committed upload gets: a short id before the
// sanitized name, so two uploads of one name never meet.
func FinalName(id, name string) string {
	return id[:min(ShortID, len(id))] + "-" + SanitizeName(name)
}

// SanitizeName makes a client's file name safe to use as one path element:
// only the last element of what was given, no control characters (NUL
// included), no leading dot or space (no hidden file, nothing that reads as
// an option), valid UTF-8, at most MaxName bytes (cut at a character, the
// extension kept), and "file" when nothing is left.
func SanitizeName(name string) string {
	name = strings.ToValidUTF8(name, "")
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimLeft(name, ". \t")
	name = strings.TrimRight(name, " ")
	if len(name) > MaxName {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		stem := cutUTF8(strings.TrimSuffix(name, ext), MaxName-len(ext))
		name = stem + ext
	}
	if name == "" {
		return "file"
	}
	return name
}

// cutUTF8 shortens s to at most n bytes without splitting a character.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ErrUnsafe: .sulky or uploads is a symlink or not a folder, so sulky
// writes nothing there.
var ErrUnsafe = errors.New("unsafe uploads folder")

// ErrNone: the workspace has no uploads folder.
var ErrNone = errors.New("no uploads folder")

// Folder is a workspace's uploads folder, opened so that nothing leaves it.
type Folder struct {
	root *os.Root
}

// Open opens the uploads folder under wsPath. With create it makes .sulky
// and uploads (mode 0700) as needed; without, a missing folder is ErrNone.
// A .sulky or uploads that is a symlink or no folder is ErrUnsafe: it may
// lead anywhere, and the workspace's agents can make one.
func Open(wsPath string, create bool) (*Folder, error) {
	ws, err := os.OpenRoot(wsPath)
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	for _, p := range []string{Parent, Dir} {
		fi, err := ws.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if !create {
				return nil, ErrNone
			}
			if err := ws.Mkdir(p, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, err
			}
			if fi, err = ws.Lstat(p); err != nil {
				return nil, err
			}
		case err != nil:
			return nil, err
		}
		if !fi.IsDir() {
			return nil, fmt.Errorf("%w: %s in %s is %s", ErrUnsafe, p, wsPath, what(fi))
		}
	}
	root, err := ws.OpenRoot(Dir)
	if err != nil {
		return nil, err
	}
	return &Folder{root: root}, nil
}

func what(fi fs.FileInfo) string {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return "a symlink"
	}
	return "not a folder"
}

// Close releases the folder.
func (f *Folder) Close() { _ = f.root.Close() }

// Create makes a new file (mode 0600) that must not exist yet, and never
// follows a symlink in its place.
func (f *Folder) Create(name string) (*os.File, error) {
	return f.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
}

// Rename moves a file within the folder.
func (f *Folder) Rename(from, to string) error { return f.root.Rename(from, to) }

// Remove deletes a file, or a folder with what is in it; a missing one is
// no error.
func (f *Folder) Remove(name string) error {
	if err := f.root.RemoveAll(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Clear removes everything in the folder (the folder stays).
func (f *Folder) Clear() error {
	es, err := f.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range es {
		errs = append(errs, f.Remove(e.Name))
	}
	return errors.Join(errs...)
}

// Entry is one thing in the folder.
type Entry struct {
	Name    string
	Size    int64 // a file's size; a folder's total of what is in it
	ModTime time.Time
	IsDir   bool
}

// List lists the folder's top level, with the sizes of what is in folders
// (an agent may have unpacked an upload there).
func (f *Folder) List() ([]Entry, error) {
	des, err := fs.ReadDir(f.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, de := range des {
		fi, err := de.Info()
		if err != nil {
			continue
		}
		e := Entry{Name: de.Name(), Size: fi.Size(), ModTime: fi.ModTime(), IsDir: fi.IsDir()}
		switch {
		case fi.IsDir():
			e.Size = f.treeSize(de.Name())
		case !fi.Mode().IsRegular():
			continue // a symlink or a device made by hand: no part of what we hold
		}
		out = append(out, e)
	}
	return out, nil
}

func (f *Folder) treeSize(dir string) int64 {
	var n int64
	_ = fs.WalkDir(f.root.FS(), dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// Used is how many bytes the committed uploads take: everything in the
// folder but uploads in flight, which the daemon counts by what they will
// be.
func Used(es []Entry) int64 {
	var n int64
	for _, e := range es {
		if !IsPart(e.Name) {
			n += e.Size
		}
	}
	return n
}

// Doomed names what a sweep removes: the uploads in flight nobody holds
// (not in live) that nothing wrote to for stale, and, when keep is above
// zero, whatever else is older than keep.
func Doomed(es []Entry, now time.Time, stale, keep time.Duration, live map[string]bool) []string {
	var out []string
	for _, e := range es {
		age := now.Sub(e.ModTime)
		switch {
		case IsPart(e.Name):
			if !live[e.Name] && age >= stale {
				out = append(out, e.Name)
			}
		case keep > 0 && age >= keep:
			out = append(out, e.Name)
		}
	}
	return out
}
