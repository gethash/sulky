package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/workspace"
)

// commitID is what WorkspaceBlobParams.Commit may be: an abbreviated or
// full hex object name, never a ref or a revision expression.
var commitID = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// registerBlobs serves the downloads of files and images that a client on
// another machine cannot read itself: workspace.blob and session.image.
func (d *Daemon) registerBlobs() {
	h := d.api.Handle
	h(api.MWorkspaceBlob, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.WorkspaceBlobParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.blob(ctx, q)
	})
	h(api.MSessionImage, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.SessionImageParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		return d.sessionImage(q)
	})
}

// blob serves workspace.blob: the file's resolution is workspace.file's
// (workspace.OpenBlob, archivedFilePath), not a looser one.
func (d *Daemon) blob(ctx context.Context, q api.WorkspaceBlobParams) (api.WorkspaceBlobResult, error) {
	if q.Offset < 0 || q.Length < 0 {
		return api.WorkspaceBlobResult{}, &api.Error{Code: acp.CodeInvalidParams, Message: "offset and length cannot be negative"}
	}
	if q.Length == 0 || q.Length > api.MaxBlobChunk {
		q.Length = api.MaxBlobChunk
	}
	if q.Commit != "" && !commitID.MatchString(q.Commit) {
		return api.WorkspaceBlobResult{}, &api.Error{Code: acp.CodeInvalidParams, Message: "commit must be a commit id in hex"}
	}
	w, err := d.resolveWSHistory(q.Workspace)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	if w.ArchivedAt != 0 || q.Commit != "" {
		return d.snapshotBlob(ctx, w, q)
	}
	b, err := workspace.OpenBlob(w, q.Repo, q.Path)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	defer b.Close()
	data, sum, err := workspace.ReadBlob(b, q.Offset, q.Length, &d.blobHashes)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	return api.WorkspaceBlobResult{Repo: b.Repo, Path: b.Path, Offset: q.Offset, Length: len(data), Data: data, Size: b.Size, MTime: b.MTime, SHA256: sum}, nil
}

// snapshotBlob reads the file from a commit: the one asked for, or the
// snapshot of an archived workspace (archivedSnapshot, as workspace.file).
func (d *Daemon) snapshotBlob(ctx context.Context, w store.Workspace, q api.WorkspaceBlobParams) (api.WorkspaceBlobResult, error) {
	repo, rel, err := archivedFilePath(w, q.Repo, q.Path)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	commit := q.Commit
	if w.ArchivedAt != 0 {
		if w, err = d.historyRepos(w); err != nil {
			return api.WorkspaceBlobResult{}, err
		}
	}
	r, err := workspace.ResolveRepo(w, repo)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	if commit == "" {
		sn, _, err := d.archivedSnapshot(w, q.Session, q.Turn)
		if err != nil {
			return api.WorkspaceBlobResult{}, err
		}
		if commit, err = archivedCommit(sn, r); err != nil {
			return api.WorkspaceBlobResult{}, err
		}
	}
	data, size, sum, err := workspace.SnapshotBlob(ctx, r, commit, rel, q.Offset, q.Length, &d.blobHashes)
	if err != nil {
		return api.WorkspaceBlobResult{}, err
	}
	return api.WorkspaceBlobResult{Repo: strings.TrimPrefix(r.RepoID, w.ProjectID+"/"), Path: rel, Offset: q.Offset, Length: len(data), Data: data, Size: size, SHA256: sum}, nil
}

// sessionImage serves session.image; see api.SessionImageParams for the
// rules. The message's text is what the transcript holds (up to
// attention.MaxEntryText), so a source far into a very long message is not
// named.
func (d *Daemon) sessionImage(q api.SessionImageParams) (api.SessionImageResult, error) {
	s, err := d.resolveSession(q.Target)
	if err != nil {
		return api.SessionImageResult{}, err
	}
	if q.Src == "" {
		return api.SessionImageResult{}, &api.Error{Code: acp.CodeInvalidParams, Message: "src is required"}
	}
	text, err := d.transcripts.messageAt(s.ID, d.opts.Layout.Events(s.ID), q.Seq)
	if errors.Is(err, errNoMessage) {
		return api.SessionImageResult{}, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no message at seq %d in session %s", q.Seq, s.ID)}
	}
	if err != nil {
		return api.SessionImageResult{}, err
	}
	if !namesSource(text, q.Src) {
		return api.SessionImageResult{}, &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("the message at seq %d does not name %s", q.Seq, q.Src)}
	}
	w, err := d.store.Workspace(s.WorkspaceID)
	if err != nil {
		return api.SessionImageResult{}, err
	}
	path, err := imagePath(w.Path, q.Src)
	if err != nil {
		return api.SessionImageResult{}, err
	}
	data, mime, err := readImage(path)
	if err != nil {
		return api.SessionImageResult{}, fmt.Errorf("%s: %w", q.Src, err)
	}
	sum := sha256.Sum256(data)
	return api.SessionImageResult{Data: data, Mime: mime, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}, nil
}

// namesSource reports whether src stands in text as a word of its own: a
// Markdown image's destination (in parentheses or angle brackets), a
// path or a file:// URL set off by spaces, quotes or backticks. Where src
// is part of a longer path or name ("/tmp/a.png" inside "/tmp/a.png.bak"
// or "data/tmp/a.png"), the message names something else.
func namesSource(text, src string) bool {
	if src == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(text[from:], src)
		if i < 0 {
			return false
		}
		i += from
		before, after := byte(' '), byte(' ')
		if i > 0 {
			before = text[i-1]
		}
		if end := i + len(src); end < len(text) {
			after = text[end]
			if after == '.' && (end+1 == len(text) || !srcByte(text[end+1])) {
				after = ' ' // the full stop that ends a sentence
			}
		}
		if !srcByte(before) && !srcByte(after) {
			return true
		}
		from = i + 1
	}
}

// srcByte is a byte that continues a path or name: next to src it means
// src is only a part of one.
func srcByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '-' || b == '.' || b == '/' || b == '~' || b == '%' || b >= 0x80
}

// imagePath turns a source into a local path: a file:// URL (no host, or
// localhost), ~/ the daemon user's home, a relative path the session's
// working directory cwd. Any other URL is no local file.
func imagePath(cwd, src string) (string, error) {
	switch {
	case strings.HasPrefix(src, "file:"):
		u, err := url.Parse(src)
		if err != nil || u.Path == "" || u.Host != "" && u.Host != "localhost" {
			return "", fmt.Errorf("%s: not a local file", src)
		}
		return filepath.Clean(u.Path), nil
	case strings.Contains(src, "://") || strings.HasPrefix(src, "data:"):
		return "", fmt.Errorf("%s: not a local file", src)
	case src == "~" || strings.HasPrefix(src, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, src[1:]), nil
	case filepath.IsAbs(src):
		return filepath.Clean(src), nil
	case cwd == "":
		return "", fmt.Errorf("%s: the session has no working directory", src)
	}
	return filepath.Join(cwd, src), nil
}

// imageExts are the extensions session.image sends.
var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// imageMime tells an image by its first bytes: PNG, JPEG, GIF or WebP.
func imageMime(b []byte) string {
	switch {
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// readImage reads an image file whole: an image by extension and by its
// first bytes, at most api.MaxSessionImage, a regular file that is not a
// link itself (opened without following one, without blocking on a FIFO).
// Directories on the way are resolved.
func readImage(path string) ([]byte, string, error) {
	if !imageExts[strings.ToLower(filepath.Ext(path))] {
		return nil, "", errors.New("not an image (PNG, JPEG, GIF or WebP)")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, "", errors.New("no such file")
	}
	f, err := os.OpenFile(filepath.Join(dir, filepath.Base(path)), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", errors.New("no such file")
		}
		return nil, "", errors.New("not a regular file (a link is not followed)")
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !fi.Mode().IsRegular() {
		return nil, "", errors.New("not a regular file")
	}
	if fi.Size() > api.MaxSessionImage {
		return nil, "", fmt.Errorf("image is over %d MB", api.MaxSessionImage>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, api.MaxSessionImage+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > api.MaxSessionImage {
		return nil, "", fmt.Errorf("image is over %d MB", api.MaxSessionImage>>20)
	}
	mime := imageMime(data)
	if mime == "" {
		return nil, "", errors.New("not an image (PNG, JPEG, GIF or WebP)")
	}
	return data, mime, nil
}
