package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/testenv"
)

// TestAttachments: --attach paths go as absolute paths to a daemon on this
// machine; to one on another machine a picture or text that fits goes as
// the file's content, and anything else is uploaded first: a file as it
// is, a folder as one tar.
func TestAttachments(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(text, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	png := filepath.Join(dir, "pic.png")
	pngData := append([]byte("\x89PNG\r\n\x1a\n"), []byte("IHDR")...)
	if err := os.WriteFile(png, pngData, 0o644); err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(dir, "paper.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n\x00\x01"), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "shots")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a"), 0o644)
	os.Symlink(text, filepath.Join(folder, "link"))

	// Local: absolute paths, the daemon reads them.
	p, err := planAttachments([]string{text, png, folder}, false, defaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	if a := p.direct(); len(a) != 3 || a[0].Path != text || a[1].Path != png || a[2].Path != folder || p.hasUploads() {
		t.Errorf("local attachments = %+v, want absolute paths and no uploads", a)
	}

	// Remote: content for what fits, uploads for the rest.
	p, err = planAttachments([]string{text, png}, true, defaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	atts := p.direct()
	if p.hasUploads() || atts[0].Path != "" || string(atts[0].Data) != "hello\n" || atts[0].MimeType != "text/plain" || atts[0].Name != "note.txt" {
		t.Errorf("remote text attachment = %+v", atts[0])
	}
	if atts[1].Path != "" || string(atts[1].Data) != string(pngData) || atts[1].MimeType != "image/png" || atts[1].Name != "pic.png" {
		t.Errorf("remote image attachment = %+v", atts[1])
	}

	p, err = planAttachments([]string{text, pdf, folder}, true, defaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if !p.hasUploads() || p.count() != 3 || p.items[0].upload != nil || p.items[1].upload == nil || p.items[2].upload == nil {
		t.Fatalf("plan: %+v", p.items)
	}
	if j := p.items[1].upload; j.name != "paper.pdf" || j.folder || j.size != 11 {
		t.Errorf("the PDF's job: %+v", j)
	}
	j := p.items[2].upload
	if j.name != "shots.tar" || !j.folder || j.tar.Files != 1 || j.tar.Skipped != 1 || j.size == 0 {
		t.Errorf("the folder's job: %+v", j)
	}
	if _, err := os.Stat(j.tar.Path); err != nil {
		t.Errorf("the tar is not there: %v", err)
	}
	p.close()
	if _, err := os.Stat(j.tar.Path); !os.IsNotExist(err) {
		t.Errorf("close left the tar: %v", err)
	}
	if note := folderNote(j, api.UploadCommitResult{Relative: ".sulky/uploads/abcdef-shots.tar"}); !strings.Contains(note, "tar -xf .sulky/uploads/abcdef-shots.tar -C .sulky/uploads") || !strings.Contains(note, ".sulky/uploads/shots/") {
		t.Errorf("note: %s", note)
	}
	if _, err := planAttachments([]string{filepath.Join(dir, "nothing")}, true, defaultUploadLimits); err == nil {
		t.Error("a missing file was planned")
	}
}

// TestAttachPlanSend: the uploads of a plan go to the workspace in order
// with the files' bytes, the prompt gets a link for each and a note for a
// folder; a refused upload fails the send before any prompt.
func TestAttachPlanSend(t *testing.T) {
	sock := filepath.Join(testenv.Home(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(bus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	var mu sync.Mutex
	got := map[string][]byte{} // upload id → bytes
	names := map[string]string{}
	var begun []api.UploadBeginParams
	refuse := ""
	srv.Handle(api.MVersion, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return api.VersionResult{API: api.Version, APIMin: api.MinClientVersion}, nil
	})
	srv.Handle(api.MUploadBegin, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.UploadBeginParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if refuse != "" {
			return nil, &api.Error{Code: api.CodeApp, Message: refuse}
		}
		id := fmt.Sprint("id", len(begun))
		begun = append(begun, q)
		names[id] = q.Name
		return api.UploadBeginResult{ID: id, Chunk: 5}, nil
	})
	srv.Handle(api.MUploadPut, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.UploadPutParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if int64(len(got[q.ID])) != q.Offset || len(q.Data) > 5 {
			return nil, fmt.Errorf("offset %d, chunk %d", q.Offset, len(q.Data))
		}
		got[q.ID] = append(got[q.ID], q.Data...)
		return api.UploadPutResult{Received: int64(len(got[q.ID]))}, nil
	})
	srv.Handle(api.MUploadCommit, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.UploadCommitParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		rel := ".sulky/uploads/abcdef-" + names[q.ID]
		return api.UploadCommitResult{Path: "/ws/" + rel, Relative: rel, Name: names[q.ID], Size: int64(len(got[q.ID]))}, nil
	})
	srv.Handle(api.MUploadAbort, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) { return struct{}{}, nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Serve(ctx, ln)
	old := socketFlag
	socketFlag = sock
	defer func() { socketFlag = old }()

	dir := t.TempDir()
	pdf := filepath.Join(dir, "paper.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.7\n\x00\x01"), 0o644)
	note := filepath.Join(dir, "note.txt")
	os.WriteFile(note, []byte("hi\n"), 0o644)
	folder := filepath.Join(dir, "shots")
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte("a"), 0o644)

	p, err := planAttachments([]string{pdf, note, folder}, true, defaultUploadLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	atts, text, err := p.send("web/feat", "look at these")
	if err != nil {
		t.Fatal(err)
	}
	if len(atts) != 3 || atts[0].Path != "/ws/.sulky/uploads/abcdef-paper.pdf" || string(atts[1].Data) != "hi\n" || atts[2].Path != "/ws/.sulky/uploads/abcdef-shots.tar" {
		t.Errorf("attachments: %+v", atts)
	}
	if !strings.HasPrefix(text, "look at these\n\nThe folder shots is attached as the tar archive .sulky/uploads/abcdef-shots.tar") || strings.Count(text, "tar archive") != 1 {
		t.Errorf("text: %q", text)
	}
	mu.Lock()
	if len(begun) != 2 || begun[0].Workspace != "web/feat" || begun[0].Name != "paper.pdf" || begun[0].Size != 11 || begun[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("%PDF-1.7\n\x00\x01"))) || string(got["id0"]) != "%PDF-1.7\n\x00\x01" {
		t.Errorf("uploads: %+v %q", begun, got["id0"])
	}
	if len(got["id1"]) != int(begun[1].Size) || begun[1].Name != "shots.tar" {
		t.Errorf("the tar: %+v, %d bytes", begun[1], len(got["id1"]))
	}
	refuse = "paper.pdf is 300 MB, over the 200 MB a daemon takes for one file (upload_max in [daemon])"
	mu.Unlock()
	if _, text, err := p.send("web/feat", "again"); err == nil || !strings.Contains(err.Error(), "upload_max") || text != "again" {
		t.Errorf("a refused upload: %v, text %q", err, text)
	}
}

// TestAttachPlanDaemonLimits: a file over the daemon's upload_max is refused
// while planning, before anything is sent; a folder's tar too; one within
// the limits plans as before.
func TestAttachPlanDaemonLimits(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "paper.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.7\n\x00\x01"), 0o644) // 11 bytes
	folder := filepath.Join(dir, "shots")
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "a.txt"), []byte(strings.Repeat("a", 100)), 0o644)

	lim := uploadLimits{max: 10, quota: 1 << 20}
	if _, err := planAttachments([]string{pdf}, true, lim); err == nil || !strings.Contains(err.Error(), "paper.pdf is 11 bytes") || !strings.Contains(err.Error(), "upload_max") {
		t.Errorf("a file over upload_max: %v", err)
	}
	if _, err := planAttachments([]string{folder}, true, lim); err == nil || !strings.Contains(err.Error(), "shots.tar") || !strings.Contains(err.Error(), "upload_max") {
		t.Errorf("a tar over upload_max: %v", err)
	}
	// The quota bounds what is packed.
	if _, err := planAttachments([]string{folder}, true, uploadLimits{max: 1 << 20, quota: 50}); err == nil || !strings.Contains(err.Error(), "upload_quota") {
		t.Errorf("a folder over the quota: %v", err)
	}
	p, err := planAttachments([]string{pdf, folder}, true, uploadLimits{max: 1 << 20, quota: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	p.close()
	// A local daemon has no limits to check.
	if _, err := planAttachments([]string{pdf}, false, lim); err != nil {
		t.Errorf("local: %v", err)
	}
}

// TestClientChecksAPI: the CLI and the TUI (which dials through client)
// connect only to a daemon whose API range takes this sulky, and say which
// side to update otherwise.
func TestClientChecksAPI(t *testing.T) {
	sock := filepath.Join(testenv.Home(t), "v.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(bus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	var mu sync.Mutex
	var answer api.VersionResult
	srv.Handle(api.MVersion, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return answer, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Serve(ctx, ln)
	old := socketFlag
	socketFlag = sock
	defer func() { socketFlag = old }()

	for _, tc := range []struct {
		name string
		v    api.VersionResult
		want string // "" accepts
	}{
		{"same", api.VersionResult{API: api.Version, APIMin: api.MinClientVersion}, ""},
		{"before api_min", api.VersionResult{API: api.Version}, ""},
		{"newer, still takes us", api.VersionResult{API: api.Version + 1, APIMin: api.Version}, ""},
		{"newer, no longer takes us", api.VersionResult{API: api.Version + 1, APIMin: api.Version + 1}, "update this sulky"},
		{"newer, before api_min", api.VersionResult{API: api.Version + 1}, "update this sulky"},
		{"too old", api.VersionResult{API: api.MinDaemonVersion - 1}, "update the daemon"},
	} {
		mu.Lock()
		answer = tc.v
		mu.Unlock()
		c, err := client()
		if c != nil {
			c.Close()
		}
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: refused: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
}
