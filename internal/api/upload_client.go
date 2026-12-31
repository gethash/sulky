package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"time"
)

// Upload sends size bytes of r to a workspace on the daemon's machine and
// returns where the file landed (UploadCommitResult.Path goes into an
// Attachment). It hashes the content first, then sends it in chunks of
// UploadChunk (chunk, if above zero, makes them smaller); progress, if set,
// is called with the bytes sent and the total after each chunk. A failure
// after the upload began aborts it, so the daemon holds no partial file.
// It is for any client: the CLI uses it, and the TUI (through Upload, on
// its Conn).
func (c *Client) Upload(ctx context.Context, workspace, name string, r io.ReaderAt, size int64, chunk int, progress func(sent, total int64)) (UploadCommitResult, error) {
	return Upload(ctx, c, workspace, name, r, size, chunk, progress)
}

// Caller is a connection to the daemon that calls methods: a *Client, or a
// UI's own Conn.
type Caller interface {
	Call(ctx context.Context, method string, params, result any) error
}

// Upload is Client.Upload over any Caller.
func Upload(ctx context.Context, c Caller, workspace, name string, r io.ReaderAt, size int64, chunk int, progress func(sent, total int64)) (UploadCommitResult, error) {
	var res UploadCommitResult
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(r, 0, size)); err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	var begin UploadBeginResult
	if err := c.Call(ctx, MUploadBegin, UploadBeginParams{Workspace: workspace, Name: name, Size: size, SHA256: hex.EncodeToString(h.Sum(nil))}, &begin); err != nil {
		return res, err
	}
	abort := func() {
		// Whatever ended the upload (a cancelled context too), the daemon is told.
		actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = c.Call(actx, MUploadAbort, UploadAbortParams{ID: begin.ID}, nil)
	}
	if chunk <= 0 || chunk > begin.Chunk {
		chunk = begin.Chunk
	}
	buf := make([]byte, chunk)
	for sent := int64(0); sent < size; {
		n, err := r.ReadAt(buf[:min(int64(chunk), size-sent)], sent)
		if n == 0 && err != nil {
			abort()
			return res, fmt.Errorf("%s: %w", name, err)
		}
		if err := c.Call(ctx, MUploadPut, UploadPutParams{ID: begin.ID, Offset: sent, Data: buf[:n]}, nil); err != nil {
			abort()
			return res, err
		}
		if sent += int64(n); progress != nil {
			progress(sent, size)
		}
	}
	if err := c.Call(ctx, MUploadCommit, UploadCommitParams{ID: begin.ID}, &res); err != nil {
		abort()
		return res, err
	}
	return res, nil
}
