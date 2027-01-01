package daemon_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/upload"
)

// uploadEnv starts a daemon with a project "web" whose repo is a git
// repository, the fake agent as its harness and the given [daemon] keys.
func uploadEnv(t *testing.T, daemonCfg string, extraEnv ...string) (*env, string) {
	t.Helper()
	e := newEnv(t)
	e.extraEnv = append(e.extraEnv, extraEnv...)
	repo := filepath.Join(t.TempDir(), "site")
	gitRepo(t, repo)
	e.writeConfig(fmt.Sprintf(`
[daemon]
%[3]s

[harness.fake]
command = [%[1]q]
auth    = "provider"

[project.web]
harness = "fake"
[[project.web.repo]]
name = "site"
path = %[2]q
`, fakeBin, repo, daemonCfg))
	e.startDaemon()
	return e, repo
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(rand.IntN(256))
	}
	return b
}

// rawUpload runs begin, the chunks and commit by hand, in chunks of the
// given size.
func (e *env) rawUpload(ws, name string, data []byte, chunk int) api.UploadCommitResult {
	e.t.Helper()
	var b api.UploadBeginResult
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: ws, Name: name, Size: int64(len(data)), SHA256: sum(data)}, &b)
	for off := 0; off < len(data); off += chunk {
		e.must(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: int64(off), Data: data[off:min(off+chunk, len(data))]}, nil)
	}
	var res api.UploadCommitResult
	e.must(api.MUploadCommit, api.UploadCommitParams{ID: b.ID}, &res)
	return res
}

func errorMsg(t *testing.T, err error) *msg.Message {
	t.Helper()
	var ae *api.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an API error: %v", err)
	}
	return ae.Msg
}

// TestUploads: a file goes into the workspace's .sulky/uploads in chunks,
// checked by size and hash and kept out of git; the name is made safe; a
// wrong offset, too many bytes, a bad hash, a file over upload_max and a
// full quota are refused with a reason a client can show; and a prompt that
// names the file reaches the agent as a link, whatever the file is, with
// nothing of its content in the session's log. Archiving the worktree
// takes the uploads with it, without --force.
func TestUploads(t *testing.T) {
	e, repo := uploadEnv(t, `upload_max = "3MB"
upload_quota = "5MB"`)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	if !strings.HasSuffix(w.Path, "site") {
		t.Fatalf("workspace path %q", w.Path)
	}

	// The chunks, the size and the hash, the place and the modes.
	pdf := append([]byte("%PDF-1.7\n\x00UNIQUE-PDF-BODY"), randomBytes(100_000)...)
	res := e.rawUpload("web/feat", "../../.paper\x00 final.pdf", pdf, 30_000)
	wantName := res.Relative[len(upload.Dir)+1:]
	if res.Name != "paper final.pdf" || !strings.HasSuffix(wantName, "-paper final.pdf") || len(wantName) != upload.ShortID+1+len("paper final.pdf") {
		t.Fatalf("name %q, relative %q", res.Name, res.Relative)
	}
	if res.Path != filepath.Join(w.Path, upload.Dir, wantName) || res.Size != int64(len(pdf)) {
		t.Fatalf("result %+v", res)
	}
	got, err := os.ReadFile(res.Path)
	if err != nil || !bytes.Equal(got, pdf) {
		t.Fatalf("file content differs: %v", err)
	}
	for p, mode := range map[string]os.FileMode{res.Path: 0o600, filepath.Join(w.Path, upload.Dir): 0o700, filepath.Join(w.Path, upload.Parent): 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v %v, want %v", p, fi, err, mode)
		}
	}
	if es, _ := os.ReadDir(filepath.Join(w.Path, upload.Dir)); len(es) != 1 {
		t.Errorf("the folder holds more than the file: %v", es)
	}

	// Git never sees it, and the line is written once however many uploads.
	small := e.rawUpload("web/feat", "", []byte("tiny"), 10)
	if !strings.HasSuffix(small.Name, "file") {
		t.Errorf("an empty name became %q", small.Name)
	}
	if out, _ := exec.Command("git", "-C", w.Path, "status", "--porcelain", "--untracked-files=all").Output(); len(out) != 0 {
		t.Errorf("git sees the uploads: %s", out)
	}
	exclude, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if strings.Count(string(exclude), ".sulky/") != 1 {
		t.Errorf("info/exclude: %q", exclude)
	}

	// The prompt: a PDF is a link; nothing of it is in the log.
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/feat", Prompt: "ATTACH", Attachments: []api.Attachment{{Path: res.Path}}}, nil)
	e.waitSummary("web/feat", "got link:"+wantName)
	s := e.session("web/feat")
	if log, err := os.ReadFile(e.layout.Events(s.ID)); err != nil || bytes.Contains(log, []byte("UNIQUE-PDF-BODY")) || !bytes.Contains(log, []byte(wantName)) {
		t.Errorf("the log holds the PDF's content or lacks its name (%v)", err)
	}

	// An upload's own mistakes.
	var b api.UploadBeginResult
	data := randomBytes(1000)
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "a.bin", Size: 1000, SHA256: sum(data)}, &b)
	if b.Chunk != api.UploadChunk || b.Max != 3<<20 || b.Free <= 0 {
		t.Errorf("begin: %+v", b)
	}
	e.must(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 0, Data: data[:400]}, nil)
	var put api.UploadPutResult
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 500, Data: data[500:600]}, &put); err == nil || !strings.Contains(err.Error(), "offset 500") || put.Received != 400 {
		t.Errorf("a wrong offset: %v, received %d", err, put.Received)
	}
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 400, Data: append(data[400:], 'x')}, &put); err == nil || !strings.Contains(err.Error(), "past the 1000 bytes") || put.Received != 400 {
		t.Errorf("too many bytes: %v, received %d", err, put.Received)
	}
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 400}, nil); err == nil {
		t.Error("an empty chunk was taken")
	}
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 400, Data: make([]byte, api.UploadChunk+1)}, nil); err == nil {
		t.Error("a chunk over the limit was taken")
	}
	if err := e.call(api.MUploadCommit, api.UploadCommitParams{ID: b.ID}, &put); err == nil || !strings.Contains(err.Error(), "400 of 1000") {
		t.Errorf("an incomplete commit: %v", err)
	}
	// The same upload still takes the rest, then a hash that is not the announced one.
	e.must(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 400, Data: data[400:]}, nil)
	e.must(api.MUploadCommit, api.UploadCommitParams{ID: b.ID}, nil)
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "b.bin", Size: 1000, SHA256: sum(data)}, &b)
	bad := append([]byte{}, data...)
	bad[10] ^= 1
	e.must(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 0, Data: bad}, nil)
	err = e.call(api.MUploadCommit, api.UploadCommitParams{ID: b.ID}, nil)
	if err == nil || errorMsg(t, err) == nil || errorMsg(t, err).ID != msg.UploadMismatch {
		t.Errorf("a hash mismatch: %v", err)
	}
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 1000, Data: []byte("x")}, nil); err == nil || errorMsg(t, err).ID != msg.UploadGone {
		t.Errorf("a dropped upload: %v", err)
	}
	if es, _ := filepath.Glob(filepath.Join(w.Path, upload.Dir, ".up-*")); len(es) != 0 {
		t.Errorf("part files left: %v", es)
	}
	e.must(api.MUploadAbort, api.UploadAbortParams{ID: "nothing"}, nil) // gone already: no error

	// upload_max and the quota (5 MB: the PDF and the others above count).
	err = e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "big.bin", Size: 3<<20 + 1, SHA256: sum(nil)}, nil)
	if err == nil || errorMsg(t, err).ID != msg.UploadTooLarge || !strings.Contains(err.Error(), "upload_max") {
		t.Errorf("over upload_max: %v", err)
	}
	var first api.UploadBeginResult
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "one.bin", Size: 3 << 20, SHA256: sum(nil)}, &first) // in flight: reserved
	err = e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "two.bin", Size: 3 << 20, SHA256: sum(nil)}, nil)
	if err == nil || errorMsg(t, err).ID != msg.UploadQuota || !strings.Contains(err.Error(), "upload_quota") {
		t.Errorf("over the quota with one in flight: %v", err)
	}
	e.must(api.MUploadAbort, api.UploadAbortParams{ID: first.ID}, nil)
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "two.bin", Size: 3 << 20, SHA256: sum(nil)}, &first) // the quota is free again
	e.must(api.MUploadAbort, api.UploadAbortParams{ID: first.ID}, nil)
	if err := e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "x", Size: 1, SHA256: "nothex"}, nil); err == nil {
		t.Error("a bad hash was taken")
	}
	if err := e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/nothing", Name: "x", Size: 1, SHA256: sum(nil)}, nil); err == nil {
		t.Error("an unknown workspace was taken")
	}

	// The client loop, with progress.
	var steps [][2]int64
	c, err := api.Dial(e.layout.APISocket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, err := c.Upload(context.Background(), "web/feat", "loop.bin", bytes.NewReader(pdf), int64(len(pdf)), 40_000, func(sent, total int64) { steps = append(steps, [2]int64{sent, total}) })
	if err != nil || len(steps) != 3 || steps[2] != [2]int64{int64(len(pdf)), int64(len(pdf))} {
		t.Errorf("Upload: %+v %v, steps %v", r, err, steps)
	}
	if got, _ := os.ReadFile(r.Path); !bytes.Equal(got, pdf) {
		t.Error("the loop's file differs")
	}
	// An upload in flight when the workspace is archived is dropped with it.
	var open api.UploadBeginResult
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "open.bin", Size: 10, SHA256: sum(nil)}, &open)

	// Archive: uploads are ignored by git, so no --force; they go with the worktree.
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat", Stop: true}, nil)
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: open.ID, Offset: 0, Data: []byte("x")}, nil); err == nil || errorMsg(t, err).ID != msg.UploadGone {
		t.Errorf("an upload to an archived workspace: %v", err)
	}
	if err := e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "x", Size: 1, SHA256: sum(nil)}, nil); err == nil {
		t.Error("an archived workspace takes uploads")
	}
}

// A workspace whose .sulky or uploads is a symlink (or a file) takes no
// upload, and nothing is written through the link.
func TestUploadsRefuseSymlinks(t *testing.T) {
	e, _ := uploadEnv(t, "")
	outside := t.TempDir()
	for _, c := range []struct {
		name  string
		setup func(ws string)
	}{
		{"a", func(ws string) { os.Symlink(outside, filepath.Join(ws, ".sulky")) }},
		{"b", func(ws string) {
			os.Mkdir(filepath.Join(ws, ".sulky"), 0o700)
			os.Symlink(outside, filepath.Join(ws, ".sulky", "uploads"))
		}},
		{"c", func(ws string) { os.WriteFile(filepath.Join(ws, ".sulky"), []byte("x"), 0o600) }},
	} {
		var w store.Workspace
		e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: c.name}, &w)
		c.setup(w.Path)
		err := e.call(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/" + c.name, Name: "x.txt", Size: 1, SHA256: sum([]byte("x"))}, nil)
		if err == nil || !strings.Contains(err.Error(), "unsafe uploads folder") {
			t.Errorf("%s: %v", c.name, err)
		}
		if es, _ := os.ReadDir(outside); len(es) != 0 {
			t.Fatalf("%s: something was written outside the workspace: %v", c.name, es)
		}
	}
}

// An upload nobody puts to is dropped after a while, its part file
// removed; a part file nobody holds (a daemon that restarted mid-upload) is
// swept the same way; in the project folder (main), uploads older than
// upload_keep go, the young ones and a worktree's old ones stay, and
// nothing outside .sulky/uploads is touched.
func TestUploadSweeps(t *testing.T) {
	e, repo := uploadEnv(t, `upload_keep = "24h"`, "SULKY_TEST_UPLOAD_STALE=600ms")
	var wt store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &wt)

	var b api.UploadBeginResult
	e.must(api.MUploadBegin, api.UploadBeginParams{Workspace: "web/feat", Name: "idle.bin", Size: 10, SHA256: sum(nil)}, &b)
	part := filepath.Join(wt.Path, upload.Dir, upload.PartName(b.ID))
	if _, err := os.Stat(part); err != nil {
		t.Fatal(err)
	}
	e.eventually(10*time.Second, "the idle upload to be dropped", func() bool { _, err := os.Stat(part); return os.IsNotExist(err) })
	if err := e.call(api.MUploadPut, api.UploadPutParams{ID: b.ID, Offset: 0, Data: []byte("x")}, nil); err == nil || errorMsg(t, err).ID != msg.UploadGone {
		t.Errorf("put after the drop: %v", err)
	}

	// An upload that is written to stays; a stray part file goes.
	main := e.rawUpload("web/main", "keep.txt", []byte("main"), 10)
	old := e.rawUpload("web/main", "old.txt", []byte("old"), 10)
	oldWT := e.rawUpload("web/feat", "old.txt", []byte("old"), 10)
	long := time.Now().Add(-48 * time.Hour)
	for _, p := range []string{old.Path, oldWT.Path} {
		os.Chtimes(p, long, long)
	}
	stray := filepath.Join(repo, upload.Dir, ".up-abandoned.part")
	os.WriteFile(stray, []byte("half"), 0o600)
	os.Chtimes(stray, long, long)
	outside := filepath.Join(repo, "old-notes.txt") // old, but not an upload
	os.WriteFile(outside, []byte("mine"), 0o644)
	os.Chtimes(outside, long, long)

	e.eventually(10*time.Second, "the old upload and the stray part to go", func() bool {
		_, e1 := os.Stat(old.Path)
		_, e2 := os.Stat(stray)
		return os.IsNotExist(e1) && os.IsNotExist(e2)
	})
	for _, p := range []string{main.Path, oldWT.Path, outside} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// Purging an archived workspace empties what its uploads folder still
// holds when no active workspace shares the folder.
func TestUploadsPurge(t *testing.T) {
	e, _ := uploadEnv(t, "")
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	e.rawUpload("web/feat", "a.txt", []byte("a"), 10)
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/feat"}, nil)
	// A folder an archive could not remove: the uploads there are leftovers.
	left := filepath.Join(w.Path, upload.Dir)
	os.MkdirAll(left, 0o700)
	os.WriteFile(filepath.Join(left, "abcdef-left.txt"), []byte("left"), 0o600)
	os.WriteFile(filepath.Join(w.Path, "other.txt"), []byte("not an upload"), 0o644)
	e.must(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: w.ID, Confirm: true}, nil)
	if es, _ := os.ReadDir(left); len(es) != 0 {
		t.Errorf("uploads left after the purge: %v", es)
	}
	if _, err := os.Stat(filepath.Join(w.Path, "other.txt")); err != nil {
		t.Errorf("the purge removed more than the uploads: %v", err)
	}
}

// Uploads to the project folder (main) are kept after the archive of a
// direct workspace and its purge: the folder is main's too.
func TestUploadsInTheProjectFolderStay(t *testing.T) {
	e, repo := uploadEnv(t, "")
	var d store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "d1", Place: api.PlaceDirect}, &d)
	res := e.rawUpload("web/d1", "n.txt", []byte("note"), 10)
	if !strings.HasPrefix(res.Path, repo) {
		t.Fatalf("direct upload went to %s", res.Path)
	}
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: "web/d1"}, nil)
	e.must(api.MWorkspacePurge, api.WorkspacePurgeParams{Workspace: d.ID, Confirm: true}, nil)
	if _, err := os.Stat(res.Path); err != nil {
		t.Errorf("main's folder lost an upload: %v", err)
	}
}

// upload.delete removes a committed upload by its stored name (or the
// Relative path), is idempotent, refuses anything that is not one element
// of a committed file, and is no error where there is no uploads folder.
func TestUploadDelete(t *testing.T) {
	e, _ := uploadEnv(t, "")
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)

	// No uploads folder yet: nothing to delete is a success, and it does not
	// make the folder.
	if err := e.call(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: "abcdef-x.txt"}, nil); err != nil {
		t.Fatalf("delete without an uploads folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Path, upload.Parent)); !os.IsNotExist(err) {
		t.Errorf("a delete made %s: %v", upload.Parent, err)
	}

	a := e.rawUpload("web/feat", "a.txt", []byte("aaa"), 10)
	b := e.rawUpload("web/feat", "b.txt", []byte("bbb"), 10)
	keep := e.rawUpload("web/feat", "keep.txt", []byte("keep"), 10)
	stored := func(r api.UploadCommitResult) string { return filepath.Base(r.Relative) }
	if stored(a) == a.Name {
		t.Fatalf("the stored name %q should carry the short id, Name is %q", stored(a), a.Name)
	}

	e.must(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: stored(a)}, nil)
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	// Twice is fine, and so is the whole Relative path.
	e.must(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: stored(a)}, nil)
	e.must(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: b.Relative}, nil)
	if _, err := os.Stat(b.Path); !os.IsNotExist(err) {
		t.Errorf("the file deleted by its relative path is still there: %v", err)
	}

	// Refused: nothing but one stored element of the folder goes.
	sensitive := filepath.Join(w.Path, "secret.txt")
	os.WriteFile(sensitive, []byte("x"), 0o600)
	part := upload.PartName("abcdef0123")
	os.WriteFile(filepath.Join(w.Path, upload.Dir, part), []byte("in flight"), 0o600)
	for _, name := range []string{"", ".", "..", "../secret.txt", "../../secret.txt", "a/b", `a\b`, upload.Dir + "/../../secret.txt", "/etc/passwd", part, ".hidden", "bad\x00name"} {
		err := e.call(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: name}, nil)
		if err == nil || !strings.Contains(err.Error(), "stored name") {
			t.Errorf("name %q: %v, want a refusal that says what it wants", name, err)
		}
	}
	for _, p := range []string{sensitive, keep.Path, filepath.Join(w.Path, upload.Dir, part)} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a refused delete removed %s: %v", p, err)
		}
	}

	if err := e.call(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/nope", Name: "abcdef-x.txt"}, nil); err == nil {
		t.Error("an unknown workspace was accepted")
	}
}

// A symlinked .sulky is not followed by a delete either.
func TestUploadDeleteRefusesSymlinks(t *testing.T) {
	e, _ := uploadEnv(t, "")
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "abcdef-x.txt"), []byte("x"), 0o600)
	os.Symlink(outside, filepath.Join(w.Path, ".sulky"))
	err := e.call(api.MUploadDelete, api.UploadDeleteParams{Workspace: "web/feat", Name: "abcdef-x.txt"}, nil)
	if err == nil || !strings.Contains(err.Error(), "unsafe uploads folder") {
		t.Errorf("delete through a symlinked .sulky: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "abcdef-x.txt")); err != nil {
		t.Errorf("a file outside the workspace was removed: %v", err)
	}
}

// system.check tells clients the limits begin enforces: one file is at most
// upload_max, but never more than the quota.
func TestSystemCheckUploadLimits(t *testing.T) {
	e, _ := uploadEnv(t, `upload_max = "3MB"
upload_quota = "5MB"`)
	var r api.SystemCheckResult
	e.must(api.MSystemCheck, nil, &r)
	if r.UploadMax != 3<<20 || r.UploadQuota != 5<<20 {
		t.Errorf("upload_max %d, upload_quota %d; want %d and %d", r.UploadMax, r.UploadQuota, 3<<20, 5<<20)
	}

	e, _ = uploadEnv(t, `upload_max = "8MB"
upload_quota = "5MB"`)
	r = api.SystemCheckResult{}
	e.must(api.MSystemCheck, nil, &r)
	if r.UploadMax != 5<<20 || r.UploadQuota != 5<<20 {
		t.Errorf("max over the quota: upload_max %d, upload_quota %d; want both %d", r.UploadMax, r.UploadQuota, 5<<20)
	}

	e, _ = uploadEnv(t, "")
	r = api.SystemCheckResult{}
	e.must(api.MSystemCheck, nil, &r)
	if r.UploadMax != 200<<20 || r.UploadQuota != 1<<30 {
		t.Errorf("defaults: upload_max %d, upload_quota %d", r.UploadMax, r.UploadQuota)
	}
}
