package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/ids"
	"github.com/gethash/sulky/internal/workspace"
)

// cloneProgressEvery is how often a clone's progress goes out at most (a
// change of phase and the end of a phase always do): git redraws its line
// for every percent.
const cloneProgressEvery = 100 * time.Millisecond

// cloneRuns are the clones in progress. A clone belongs to the daemon, not
// to the connection that asked: its client may close, and reads the end as
// an event after it comes back.
type cloneRuns struct {
	mu   sync.Mutex
	runs map[string]*cloneRun // by clone id
	wg   sync.WaitGroup
}

type cloneRun struct {
	id, dir, project string
	ctx              context.Context
	cancel           context.CancelFunc
	cancelled        bool // guarded by cloneRuns.mu
}

// reserve registers a clone of dir that adds project id (id "": choose one
// from name, which also is not taken by another clone in progress). A
// second clone into the same folder, or for the same explicit id, is
// refused while the first runs.
func (c *cloneRuns) reserve(d *Daemon, dir, id, name string) (*cloneRun, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	taken := func(id string) bool {
		if _, ok := d.config().Project[id]; ok {
			return true
		}
		for _, r := range c.runs {
			if r.project == id {
				return true
			}
		}
		return false
	}
	for _, r := range c.runs {
		if r.dir == dir {
			return nil, invalid("%s is being cloned into already", dir)
		}
	}
	if id != "" {
		if !ids.ValidProjectID(id) {
			return nil, invalid("project id %q: lower-case letters, digits, - and _, starting with a letter or digit, no dots", id)
		}
		if taken(id) {
			return nil, invalid("project %s exists already (or is being cloned); choose another id", id)
		}
	} else {
		id = deriveProjectID(name)
		base := id
		for n := 2; taken(id); n++ {
			id = base + "-" + strconv.Itoa(n)
		}
	}
	if d.ctx.Err() != nil {
		return nil, &api.Error{Code: api.CodeApp, Message: "the daemon is stopping"}
	}
	ctx, cancel := context.WithCancel(d.ctx)
	r := &cloneRun{id: ids.New(), dir: dir, project: id, ctx: ctx, cancel: cancel}
	if c.runs == nil {
		c.runs = map[string]*cloneRun{}
	}
	c.runs[r.id] = r
	c.wg.Add(1)
	return r, nil
}

func (c *cloneRuns) finish(r *cloneRun) (cancelled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.runs, r.id)
	r.cancel()
	c.wg.Done()
	return r.cancelled
}

// deriveProjectID makes a project id from a repository's name: lower case,
// every other character a hyphen, starting with a letter or digit.
func deriveProjectID(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	id := strings.TrimLeft(b.String(), "-_")
	if len(id) > 50 {
		id = id[:50]
	}
	if id == "" {
		return "project"
	}
	return id
}

// projectClone is project.clone: it checks the URL and the target, answers
// at once and clones in the background; see api.ProjectCloneParams.
func (d *Daemon) projectClone(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectCloneParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	u, err := workspace.ParseCloneURL(q.URL)
	if err != nil {
		return nil, invalid("%v", err)
	}
	var dir string
	if q.Dir != "" {
		if dir, err = hostPath(q.Dir); err != nil {
			return nil, err
		}
	} else {
		base, err := d.config().Daemon.CloneDirOrDefault()
		if err != nil {
			return nil, invalid("%v", err)
		}
		dir = filepath.Join(base, u.Name)
	}
	if err := workspace.CheckCloneTarget(dir); err != nil {
		return nil, invalid("%v", err)
	}
	name := filepath.Base(dir)
	// Settings project.add would refuse are refused before git starts. The
	// id only names the project in the message; reserve settles the real one
	// (an explicit id is checked again there, against the taken ones).
	checkID := q.ID
	if checkID == "" {
		checkID = deriveProjectID(name)
	}
	if _, err := d.validateNewProject(checkID, q.Name, q.ProjectAgent); err != nil {
		return nil, err
	}
	run, err := d.clones.reserve(d, dir, q.ID, name)
	if err != nil {
		return nil, err
	}
	go d.runClone(run, u, q)
	return api.ProjectCloneResult{CloneID: run.id, Dir: dir, ID: run.project}, nil
}

// runClone clones and then adds the project, and tells every client how it
// went. A clone that fails or is cancelled leaves nothing of what it made.
func (d *Daemon) runClone(run *cloneRun, u workspace.CloneURL, q api.ProjectCloneParams) {
	progress := func(phase string, percent int, detail string) {
		d.bus.Publish(bus.Event{Type: bus.ProjectCloneProgress, Data: api.CloneProgress{CloneID: run.id, Phase: phase, Percent: percent, Detail: detail}})
	}
	progress(api.ClonePhaseStarting, -1, "")
	var lastPhase string
	var lastAt time.Time
	err := workspace.Clone(run.ctx, workspace.CloneOptions{
		Remote: u.Remote, Dir: run.dir, Timeout: d.cloneTimeout,
		Progress: func(phase string, percent int, line string) {
			if phase == lastPhase && percent < 100 && time.Since(lastAt) < cloneProgressEvery {
				return
			}
			lastPhase, lastAt = phase, time.Now()
			progress(phase, percent, line)
		},
	})
	done := api.CloneDone{CloneID: run.id, Dir: run.dir}
	var added string
	if err == nil {
		repo := strings.ToLower(filepath.Base(run.dir))
		if !ids.ValidSlug(repo) {
			repo = run.project
		}
		if pr, aerr := d.addProject(api.ProjectAddParams{ID: run.project, Name: q.Name, ProjectAgent: q.ProjectAgent, Repos: []api.ProjectRepo{{Name: repo, Path: run.dir}}}); aerr != nil {
			done.Error = fmt.Sprintf("cloned into %s, but adding the project failed: %v", run.dir, aerr)
		} else {
			added = pr.ID
		}
	}
	cancelled := d.clones.finish(run)
	switch {
	case err != nil && cancelled:
		done.Cancelled = true
	case err != nil:
		done.Error = err.Error()
	default:
		done.Project = added
	}
	d.log.Info("clone ended", "clone", run.id, "dir", run.dir, "project", done.Project, "cancelled", done.Cancelled, "err", done.Error)
	d.bus.Publish(bus.Event{Type: bus.ProjectCloneDone, ProjectID: done.Project, Data: done})
}

// projectCloneCancel is project.clone_cancel. The clone ends with its
// done event once git is gone and the partial folder removed.
func (d *Daemon) projectCloneCancel(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.ProjectCloneRef
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	d.clones.mu.Lock()
	r := d.clones.runs[q.CloneID]
	if r != nil {
		r.cancelled = true
		r.cancel()
	}
	d.clones.mu.Unlock()
	if r == nil {
		return nil, &api.Error{Code: api.CodeNotFound, Message: "no clone " + q.CloneID + " in progress"}
	}
	return struct{}{}, nil
}

// waitClones waits for the clones in progress to end, up to limit: a daemon
// that stops has cancelled them, and they take away what they wrote.
func (d *Daemon) waitClones(limit time.Duration) {
	done := make(chan struct{})
	go func() { d.clones.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
		d.log.Warn("clones still running at stop", "waited", limit)
	}
}
