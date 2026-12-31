package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/upload"
)

// attachPlan is what --attach names, decided but not yet sent. A daemon on
// this machine resolves each path itself (a relative one means the CLI's
// directory). One on another machine cannot read this machine's files, so
// there a picture or text that fits goes as content within the prompt, and
// anything else is uploaded to the workspace first (upload.*): a file as
// it is, a folder as one tar. The decision is made, and a file refused,
// before anything is sent, so a prompt never goes out half-attached.
type attachPlan struct {
	items []attachItem
	tars  []string // temp files to remove
}

// attachItem is one --attach: an attachment ready to send, or an upload to
// make first.
type attachItem struct {
	att    api.Attachment
	upload *uploadJob
}

// uploadJob is a file or a folder (packed into tar) to upload.
type uploadJob struct {
	path, name string
	size       int64
	folder     bool
	tar        upload.Tarball
}

// folderLimit is as much as a folder may hold before it is refused here, not
// after it was packed: the default of [daemon] upload_quota. The daemon
// holds the real limit and says so at the first begin.
const folderLimit = config.DefaultUploadQuota

// planAttachmentsFor plans --attach paths, asking whether the daemon runs on
// another machine only when there is something to attach.
func planAttachmentsFor(paths []string) (*attachPlan, error) {
	if len(paths) == 0 {
		return &attachPlan{}, nil
	}
	remote, err := daemonRemote()
	if err != nil {
		return nil, err
	}
	return planAttachments(paths, remote)
}

func planAttachments(paths []string, remote bool) (*attachPlan, error) {
	p := &attachPlan{}
	total := 0
	for _, path := range paths {
		if !remote {
			abs, err := filepath.Abs(path)
			if err != nil {
				p.close()
				return nil, err
			}
			p.items = append(p.items, attachItem{att: api.Attachment{Path: abs}})
			continue
		}
		it, err := p.planRemote(path)
		if err != nil {
			p.close()
			return nil, err
		}
		if it.upload == nil {
			if total += attention.ContentCost(it.att); total > attention.RemoteMaxTotal-attention.RemoteTotalMargin {
				p.close()
				return nil, fmt.Errorf("attachments are over %d MB together as content; upload the larger ones one prompt at a time", attention.RemoteMaxTotal>>20)
			}
		}
		p.items = append(p.items, it)
	}
	return p, nil
}

// planRemote decides how one path goes to a daemon on another machine.
func (p *attachPlan) planRemote(path string) (attachItem, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return attachItem{}, err
	}
	name := filepath.Base(path)
	switch {
	case fi.IsDir():
		tb, err := upload.PackDir(path, os.TempDir(), folderLimit)
		var big *upload.ErrTooBig
		if errors.As(err, &big) {
			return attachItem{}, fmt.Errorf("%s: %w (upload_quota); send less of it", name, err)
		}
		if err != nil {
			return attachItem{}, fmt.Errorf("%s: %w", name, err)
		}
		p.tars = append(p.tars, tb.Path)
		return attachItem{upload: &uploadJob{path: path, name: tb.Name, size: tb.Size, folder: true, tar: tb}}, nil
	case !fi.Mode().IsRegular():
		return attachItem{}, fmt.Errorf("%s is neither a file nor a folder", name)
	}
	plan, err := attention.PlanRemote(name, fi.Size(), func() ([]byte, error) { return os.ReadFile(path) })
	if err != nil {
		return attachItem{}, err
	}
	if plan.Upload {
		return attachItem{upload: &uploadJob{path: path, name: name, size: fi.Size()}}, nil
	}
	return attachItem{att: plan.Attachment}, nil
}

// hasUploads reports whether sending needs a workspace to upload to.
func (p *attachPlan) hasUploads() bool {
	for _, it := range p.items {
		if it.upload != nil {
			return true
		}
	}
	return false
}

func (p *attachPlan) count() int { return len(p.items) }

// direct is the attachments that need no upload, in order: all of them
// when hasUploads is false.
func (p *attachPlan) direct() []api.Attachment {
	var out []api.Attachment
	for _, it := range p.items {
		if it.upload == nil {
			out = append(out, it.att)
		}
	}
	return out
}

// close removes the tarballs made for folders.
func (p *attachPlan) close() {
	if p == nil {
		return
	}
	for _, t := range p.tars {
		_ = os.Remove(t)
	}
	p.tars = nil
}

// send makes the uploads to the workspace ref and returns the attachments
// for the prompt, and the prompt's text with a note for each folder (it
// arrives as a tar the agent unpacks). Progress goes to stderr when that
// is a terminal.
func (p *attachPlan) send(ws, text string) ([]api.Attachment, string, error) {
	if !p.hasUploads() {
		return p.direct(), text, nil
	}
	c, err := client()
	if err != nil {
		return nil, text, err
	}
	defer c.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var out []api.Attachment
	var notes []string
	for _, it := range p.items {
		if it.upload == nil {
			out = append(out, it.att)
			continue
		}
		res, err := p.uploadOne(ctx, c, ws, it.upload)
		if err != nil {
			return nil, text, fmt.Errorf("uploading %s: %w", it.upload.name, err)
		}
		out = append(out, api.Attachment{Path: res.Path})
		if it.upload.folder {
			notes = append(notes, folderNote(it.upload, res))
		}
	}
	if len(notes) > 0 {
		text = strings.TrimSpace(strings.Join(append([]string{text}, notes...), "\n\n"))
	}
	return out, text, nil
}

func (p *attachPlan) uploadOne(ctx context.Context, c *api.Client, ws string, j *uploadJob) (api.UploadCommitResult, error) {
	path := j.path
	if j.folder {
		path = j.tar.Path
	}
	f, err := os.Open(path)
	if err != nil {
		return api.UploadCommitResult{}, err
	}
	defer f.Close()
	pr := newProgress(os.Stderr, j.name)
	defer pr.done()
	return c.Upload(ctx, ws, j.name, f, j.size, 0, pr.update)
}

// folderNote tells the agent that a folder came as a tar.
func folderNote(j *uploadJob, res api.UploadCommitResult) string {
	return fmt.Sprintf("The folder %s is attached as the tar archive %s, in this workspace. Unpack it first with `tar -xf %s -C %s`; the files are then in %s/.",
		strings.TrimSuffix(j.name, ".tar"), res.Relative, res.Relative, upload.Dir, filepath.ToSlash(filepath.Join(upload.Dir, strings.TrimSuffix(j.name, ".tar"))))
}

// progress writes an upload's progress as one line that updates in place,
// only when its output is a terminal; piped or logged output gets nothing.
type progress struct {
	w     io.Writer
	name  string
	on    bool
	last  time.Time
	shown bool
}

func newProgress(f *os.File, name string) *progress {
	return &progress{w: f, name: name, on: term.IsTerminal(int(f.Fd()))}
}

func (p *progress) update(sent, total int64) {
	if !p.on || (sent < total && time.Since(p.last) < 100*time.Millisecond) {
		return
	}
	p.last, p.shown = time.Now(), true
	pct := 100
	if total > 0 {
		pct = int(sent * 100 / total)
	}
	fmt.Fprintf(p.w, "\r\x1b[2Kuploading %s  %3d%%  %s of %s", p.name, pct, upload.SizeText(sent), upload.SizeText(total))
}

func (p *progress) done() {
	if p.shown {
		fmt.Fprint(p.w, "\r\x1b[2K")
	}
}
