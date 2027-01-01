package daemon

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/testhook"
	"github.com/gethash/sulky/internal/upload"
)

// Uploads: files a client sends to a workspace in chunks (upload.*), for a
// daemon on another machine, which cannot read the client's paths. A file
// lands in <workspace>/.sulky/uploads, kept out of git by info/exclude; the
// prompt then names it by path and the agent reads it itself.
//
// What is in flight lives in memory only, and nothing of it needs to
// survive: a restart loses the upload, and its part file is swept once
// nothing has written to it for uploadStale. Committed files are just
// files, so the quota is counted from the folder.

const (
	// uploadStale: an upload nobody put to for this long is dropped.
	uploadStale = 10 * time.Minute
	// uploadSweepEvery caps the time between two sweeps.
	uploadSweepEvery = time.Minute
	// uploadsInFlight caps the uploads one folder has open at once: each
	// holds a file open and a quota reservation.
	uploadsInFlight = 32
)

// uploads is the state of the uploads in flight.
type uploads struct {
	stale time.Duration // tests shorten it (SULKY_TEST_UPLOAD_STALE)
	now   func() time.Time

	mu   sync.Mutex
	byID map[string]*pendingUpload

	// folders serialises what touches one uploads folder's listing: a
	// begin (quota check, new part file), a commit's rename and the sweeps,
	// by the workspace path (direct workspaces share their project's
	// folder). Only file IO that is not on any hot path runs under it, and
	// no pendingUpload.mu is taken while holding it the other way round
	// (see commit).
	folders sync.Map // path → *sync.Mutex
	// excludeMu: workspaces of one repository share one info/exclude.
	excludeMu sync.Mutex
}

func newUploads() *uploads {
	u := &uploads{stale: uploadStale, now: time.Now, byID: map[string]*pendingUpload{}}
	if v := testhook.Duration("SULKY_TEST_UPLOAD_STALE"); v > 0 {
		u.stale = v
	}
	return u
}

// pendingUpload is one upload in flight.
type pendingUpload struct {
	id, wsID, wsPath, name string
	size                   int64
	want                   []byte // the hash begin announced
	touched                atomic.Int64

	mu       sync.Mutex // one put, commit or drop at a time; guards the rest
	f        *os.File
	h        hash.Hash
	received int64
	closed   bool
}

func (p *pendingUpload) touch(now time.Time) { p.touched.Store(now.UnixNano()) }

func (u *uploads) lockFolder(path string) func() {
	m, _ := u.folders.LoadOrStore(path, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// reserved is what the uploads in flight of one folder will take, and how
// many there are.
func (u *uploads) reserved(path string) (bytes int64, n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, p := range u.byID {
		if p.wsPath == path {
			bytes += p.size
			n++
		}
	}
	return bytes, n
}

func (u *uploads) live(path string) map[string]bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := map[string]bool{}
	for _, p := range u.byID {
		if p.wsPath == path {
			out[upload.PartName(p.id)] = true
		}
	}
	return out
}

func (d *Daemon) registerUploads() {
	h := d.api.Handle
	h(api.MUploadBegin, d.uploadBegin)
	h(api.MUploadPut, d.uploadPut)
	h(api.MUploadCommit, d.uploadCommit)
	h(api.MUploadDelete, d.uploadDelete)
	h(api.MUploadAbort, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.UploadAbortParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		if u := d.uploads.take(q.ID); u != nil {
			u.mu.Lock()
			d.dropUpload(u)
			u.mu.Unlock()
		}
		return struct{}{}, nil
	})
}

// take returns the upload with this id (nil: none) without removing it.
func (u *uploads) take(id string) *pendingUpload {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.byID[id]
}

func uploadErr(text string, m *msg.Message) error {
	return &api.Error{Code: api.CodeApp, Message: text, Msg: m}
}

func uploadGone(id string) error {
	return uploadErr(fmt.Sprintf("upload %s is gone: it was never begun, or nothing was sent for %s and it was dropped – send the file again", id, uploadStale), msg.New(msg.UploadGone))
}

func (d *Daemon) uploadBegin(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.UploadBeginParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	want, err := hex.DecodeString(q.SHA256)
	if err != nil || len(want) != sha256.Size {
		return nil, invalid("sha256 must be the file's hash as 64 hex digits")
	}
	if q.Size < 0 {
		return nil, invalid("size %d is negative", q.Size)
	}
	name := upload.SanitizeName(q.Name)
	limit, quota := uploadLimits(d.config().Daemon)
	if q.Size > limit {
		return nil, uploadErr(fmt.Sprintf("%s is %s, over the %s a daemon takes for one file (upload_max in [daemon])", name, upload.SizeText(q.Size), upload.SizeText(limit)),
			msg.New(msg.UploadTooLarge, "name", name, "size", strconv.FormatInt(q.Size, 10), "limit", strconv.FormatInt(limit, 10)))
	}
	w, err := d.resolveWS(q.Workspace)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(w.Path); err != nil || !fi.IsDir() {
		return nil, uploadErr(fmt.Sprintf("workspace %s has no folder at %s", w.Ref(), w.Path), msg.New(msg.UploadNoFolder, "workspace", w.Ref(), "path", w.Path))
	}

	unlock := d.uploads.lockFolder(w.Path)
	defer unlock()
	folder, err := upload.Open(w.Path, true)
	if err != nil {
		return nil, uploadFolderErr(err)
	}
	defer folder.Close()
	// Before the first file lands: git must never see the folder.
	d.uploads.excludeMu.Lock()
	err = upload.Exclude(w.Path)
	d.uploads.excludeMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("could not keep %s out of git for %s: %w", upload.Parent, w.Ref(), err)
	}
	entries, err := folder.List()
	if err != nil {
		return nil, err
	}
	held, open := d.uploads.reserved(w.Path)
	free := quota - upload.Used(entries) - held
	if q.Size > free {
		return nil, uploadErr(fmt.Sprintf("%s is %s, but %s of %s has room for only %s more (upload_quota in [daemon]; uploads go with the workspace when it is archived)",
			name, upload.SizeText(q.Size), w.Ref(), upload.SizeText(quota), upload.SizeText(max(free, 0))),
			msg.New(msg.UploadQuota, "workspace", w.Ref(), "free", strconv.FormatInt(max(free, 0), 10), "limit", strconv.FormatInt(quota, 10)))
	}
	if open >= uploadsInFlight {
		return nil, uploadErr(fmt.Sprintf("%s has %d uploads open already; finish or abort one first", w.Ref(), open), msg.New(msg.UploadsBusy, "workspace", w.Ref(), "open", strconv.Itoa(open)))
	}
	id := ids.New()
	f, err := folder.Create(upload.PartName(id))
	if err != nil {
		return nil, err
	}
	pu := &pendingUpload{id: id, wsID: w.ID, wsPath: w.Path, name: name, size: q.Size, want: want, f: f, h: sha256.New()}
	pu.touch(d.uploads.now())
	d.uploads.mu.Lock()
	d.uploads.byID[id] = pu
	d.uploads.mu.Unlock()
	return api.UploadBeginResult{ID: id, Chunk: api.UploadChunk, Max: limit, Free: max(free-q.Size, 0)}, nil
}

// uploadLimits are what one file may be (the smaller of upload_max and the
// quota, as no file can outgrow its folder) and what one workspace folder
// may hold. begin enforces them and system.check tells clients.
func uploadLimits(cfg config.Daemon) (limit, quota int64) {
	quota = cfg.UploadQuotaBytes()
	return min(cfg.UploadMaxBytes(), quota), quota
}

func uploadFolderErr(err error) error {
	if errors.Is(err, upload.ErrUnsafe) {
		return fmt.Errorf("%w – sulky writes nothing through it; remove it to upload to this workspace", err)
	}
	return err
}

// uploadDelete removes one committed upload. It is idempotent: a client
// that lost the answer may send it again.
func (d *Daemon) uploadDelete(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.UploadDeleteParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	name, err := storedUploadName(q.Name)
	if err != nil {
		return nil, err
	}
	w, err := d.resolveWS(q.Workspace)
	if err != nil {
		return nil, err
	}
	unlock := d.uploads.lockFolder(w.Path)
	defer unlock()
	folder, err := upload.Open(w.Path, false)
	if errors.Is(err, upload.ErrNone) {
		return struct{}{}, nil
	}
	if err != nil {
		return nil, uploadFolderErr(err)
	}
	defer folder.Close()
	if err := folder.Remove(name); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

// storedUploadName reduces what a client names to one element of the
// uploads folder: the stored name ("a1b2c3-shot.png") or the Relative path
// of a commit (".sulky/uploads/a1b2c3-shot.png"). Only a committed file
// qualifies, so the answer is not a part file, not a hidden file, and not
// a path that leads anywhere else.
func storedUploadName(s string) (string, error) {
	bad := func() error {
		return invalid("name must be the stored name of a committed upload (the last element of UploadCommitResult.Relative, like a1b2c3-shot.png, short id included) or that Relative path, not %q", s)
	}
	name := strings.TrimPrefix(s, upload.Dir+"/")
	switch {
	case name == "", name == ".", name == "..", strings.ContainsAny(name, `/\`),
		strings.ContainsRune(name, 0), strings.HasPrefix(name, "."), upload.IsPart(name):
		return "", bad()
	}
	return name, nil
}

func (d *Daemon) uploadPut(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.UploadPutParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	u := d.uploads.take(q.ID)
	if u == nil {
		return nil, uploadGone(q.ID)
	}
	if n := len(q.Data); n == 0 || n > api.UploadChunk {
		return nil, invalid("a chunk is 1 to %d bytes, not %d", api.UploadChunk, n)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return nil, uploadGone(q.ID)
	}
	// A pointer: received 0 is news too (start there), and partial data
	// that is a zero value does not go out.
	res := &api.UploadPutResult{Received: u.received}
	switch {
	case q.Offset != u.received:
		return res, invalid("chunk at offset %d, but the upload holds %d bytes; continue there", q.Offset, u.received)
	case u.received+int64(len(q.Data)) > u.size:
		return res, invalid("%d bytes at offset %d go past the %d bytes the upload announced", len(q.Data), q.Offset, u.size)
	}
	if _, err := u.f.Write(q.Data); err != nil {
		d.dropUpload(u)
		return nil, fmt.Errorf("upload %s dropped: %w", u.name, err)
	}
	u.h.Write(q.Data)
	u.received += int64(len(q.Data))
	u.touch(d.uploads.now())
	return api.UploadPutResult{Received: u.received}, nil
}

func (d *Daemon) uploadCommit(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.UploadCommitParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	u := d.uploads.take(q.ID)
	if u == nil {
		return nil, uploadGone(q.ID)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return nil, uploadGone(q.ID)
	}
	if u.received != u.size {
		return &api.UploadPutResult{Received: u.received}, invalid("upload %s holds %d of %d bytes; put the rest first", u.name, u.received, u.size)
	}
	if subtle.ConstantTimeCompare(u.h.Sum(nil), u.want) != 1 {
		d.dropUpload(u)
		return nil, uploadErr(fmt.Sprintf("%s does not hash to what was announced; the upload is dropped – send the file again", u.name), msg.New(msg.UploadMismatch, "name", u.name))
	}
	final := upload.FinalName(u.id, u.name)
	if err := d.commitFile(u, final); err != nil {
		d.dropUpload(u)
		return nil, fmt.Errorf("upload %s dropped: %w", u.name, err)
	}
	u.closed = true
	d.uploads.mu.Lock()
	delete(d.uploads.byID, u.id)
	d.uploads.mu.Unlock()
	rel := filepath.Join(upload.Dir, final)
	return api.UploadCommitResult{Path: filepath.Join(u.wsPath, rel), Relative: rel, Name: final[upload.ShortID+1:], Size: u.size}, nil
}

// commitFile closes the part file and renames it to its final name.
func (d *Daemon) commitFile(u *pendingUpload, final string) error {
	if err := u.f.Close(); err != nil {
		return err
	}
	unlock := d.uploads.lockFolder(u.wsPath)
	defer unlock()
	folder, err := upload.Open(u.wsPath, false)
	if err != nil {
		return uploadFolderErr(err)
	}
	defer folder.Close()
	return folder.Rename(upload.PartName(u.id), final)
}

// dropUpload ends an upload that did not complete: the file closed, the
// part file removed, the upload forgotten. The caller holds u.mu.
func (d *Daemon) dropUpload(u *pendingUpload) {
	if u.closed {
		return
	}
	u.closed = true
	_ = u.f.Close()
	d.uploads.mu.Lock()
	delete(d.uploads.byID, u.id)
	d.uploads.mu.Unlock()
	unlock := d.uploads.lockFolder(u.wsPath)
	defer unlock()
	if folder, err := upload.Open(u.wsPath, false); err == nil {
		_ = folder.Remove(upload.PartName(u.id))
		folder.Close()
	}
}

// dropUploadsOf drops the uploads in flight of a workspace that is going
// (archived, purged).
func (d *Daemon) dropUploadsOf(wsID string) {
	d.uploads.mu.Lock()
	var mine []*pendingUpload
	for _, p := range d.uploads.byID {
		if p.wsID == wsID {
			mine = append(mine, p)
		}
	}
	d.uploads.mu.Unlock()
	for _, p := range mine {
		p.mu.Lock()
		d.dropUpload(p)
		p.mu.Unlock()
	}
}

// uploadLoop drops the uploads nobody sends to any more and sweeps the
// folders: part files nobody holds (a daemon that restarted mid-upload),
// and in direct and main workspaces, whose folder no archive removes, the
// uploads older than upload_keep. A worktree's uploads go with the
// worktree.
func (d *Daemon) uploadLoop(ctx context.Context) {
	tick := time.NewTicker(max(min(d.uploads.stale/2, uploadSweepEvery), 10*time.Millisecond))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			d.sweepUploads()
		}
	}
}

func (d *Daemon) sweepUploads() {
	now := d.uploads.now()
	d.uploads.mu.Lock()
	var all []*pendingUpload
	for _, p := range d.uploads.byID {
		all = append(all, p)
	}
	d.uploads.mu.Unlock()
	for _, p := range all {
		if now.Sub(time.Unix(0, p.touched.Load())) < d.uploads.stale {
			continue
		}
		p.mu.Lock() // waits for a put that is writing; it may have touched it since
		if now.Sub(time.Unix(0, p.touched.Load())) >= d.uploads.stale {
			d.log.Debug("upload dropped: no chunk for a while", "workspace", p.wsID, "name", p.name)
			d.dropUpload(p)
		}
		p.mu.Unlock()
	}
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	keep := d.config().Daemon.UploadKeepAge()
	done := map[string]bool{}
	for _, w := range wss {
		if done[w.Path] {
			continue
		}
		done[w.Path] = true
		// A worktree's uploads go when it is archived; only a folder that
		// stays needs the age.
		age := keep
		if w.Kind == store.KindWorktree {
			age = 0
		}
		d.sweepFolder(w.Path, now, age)
	}
}

// sweepFolder removes what is doomed in one workspace's uploads folder.
func (d *Daemon) sweepFolder(path string, now time.Time, keep time.Duration) {
	unlock := d.uploads.lockFolder(path)
	defer unlock()
	folder, err := upload.Open(path, false)
	if err != nil {
		return // none, or one sulky does not go through
	}
	defer folder.Close()
	es, err := folder.List()
	if err != nil {
		return
	}
	for _, name := range upload.Doomed(es, now, d.uploads.stale, keep, d.uploads.live(path)) {
		if err := folder.Remove(name); err != nil {
			d.log.Warn("upload sweep", "path", filepath.Join(path, upload.Dir, name), "err", err)
			continue
		}
		d.log.Debug("upload removed", "path", filepath.Join(path, upload.Dir), "name", name, "keep", keep)
	}
}

// removeUploads empties a purged workspace's uploads folder, unless the
// folder is another active workspace's as well (a main or direct workspace
// shares the project's folder with the one that follows it): that one's
// sweep takes them when they are old.
func (d *Daemon) removeUploads(w store.Workspace) {
	d.dropUploadsOf(w.ID)
	wss, err := d.store.Workspaces("")
	if err != nil {
		return
	}
	for _, o := range wss {
		if o.Path == w.Path {
			return
		}
	}
	unlock := d.uploads.lockFolder(w.Path)
	defer unlock()
	folder, err := upload.Open(w.Path, false)
	if err != nil {
		return
	}
	defer folder.Close()
	if err := folder.Clear(); err != nil {
		d.log.Warn("purge: uploads", "workspace", w.Ref(), "err", err)
	}
}
