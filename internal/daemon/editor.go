package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/editor"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/paths"
)

// editorCacheTTL is how long the installed editors are remembered: long
// enough that a client asking on every focus costs a few stats a minute,
// short enough that an editor the person just installed shows up unasked.
const editorCacheTTL = 30 * time.Second

// editorCache holds the editors found on this machine. Detection (stats
// along PATH and in the app folders, no process, no repo code) runs outside
// the lock; a reload drops the cache, and a result computed from the config
// before it is not stored.
type editorCache struct {
	mu    sync.Mutex
	gen   int
	valid bool
	at    time.Time
	found []editor.Found
	path  string
}

// editorAppDirs are the folders that hold macOS apps. SULKY_TEST_EDITOR_APPS
// is for tests only: a list of folders instead ("-": none), so a test never
// finds the editors of the machine it runs on.
func editorAppDirs() []string {
	if v, ok := os.LookupEnv("SULKY_TEST_EDITOR_APPS"); ok {
		if v == "-" || v == "" {
			return nil
		}
		return filepath.SplitList(v)
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	return []string{"/Applications", paths.ExpandHome("~/Applications")}
}

// editorPath is the PATH the editors are looked up along: [daemon] path,
// else the PATH the daemon was started with.
func (d *Daemon) editorPath() string {
	if p := d.config().Daemon.SearchPath(); p != "" {
		return p
	}
	return d.basePath
}

// installedEditors returns the editors found, and the PATH they were
// looked up along.
func (d *Daemon) installedEditors() ([]editor.Found, string) {
	c := &d.editors
	c.mu.Lock()
	if c.valid && time.Since(c.at) < editorCacheTTL {
		found, path := c.found, c.path
		c.mu.Unlock()
		return found, path
	}
	gen := c.gen
	c.mu.Unlock()

	path := d.editorPath()
	found := editor.Detect(path, editorAppDirs())

	c.mu.Lock()
	if c.gen == gen {
		c.found, c.path, c.valid, c.at = found, path, true, time.Now()
	}
	c.mu.Unlock()
	return found, path
}

// forgetEditors drops what was found, after the config changed (the PATH or
// the editor may differ), and looks again in the background so the next
// question is answered at once.
func (d *Daemon) forgetEditors() {
	d.editors.mu.Lock()
	d.editors.gen++
	d.editors.valid = false
	d.editors.mu.Unlock()
	go d.installedEditors()
}

// resolveEditor picks the editor to open files in: the one named by
// override (an editor id), else the configured one.
func (d *Daemon) resolveEditor(override string) (editor.Found, bool) {
	cfg := d.config()
	found, path := d.installedEditors()
	if override != "" {
		return editor.Resolve(override, "", path, found)
	}
	return editor.Resolve(cfg.Editor.Name, cfg.Editor.Command, path, found)
}

func editorInfo(f editor.Found) api.EditorInfo {
	return api.EditorInfo{ID: f.ID, Name: f.Name, Path: f.Path}
}

func (d *Daemon) editorConfig() api.EditorConfig {
	cfg := d.config()
	found, _ := d.installedEditors()
	out := api.EditorConfig{Name: cfg.Editor.Name, Command: cfg.Editor.Command, Found: []api.EditorInfo{}, Known: []api.EditorInfo{}}
	for _, f := range found {
		out.Found = append(out.Found, editorInfo(f))
	}
	for _, e := range editor.Editors {
		out.Known = append(out.Known, api.EditorInfo{ID: e.ID, Name: e.Name})
	}
	if e, ok := editor.ByID(cfg.Editor.Name); ok {
		out.NameLabel = e.Name
	}
	if f, ok := d.resolveEditor(""); ok {
		info := editorInfo(f)
		out.Resolved, out.Available = &info, true
	}
	return out
}

func (d *Daemon) setEditor(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.EditorPatch
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if q.Name != nil && !editor.Valid(*q.Name) {
		return nil, invalid("name %q is not an editor (%s)", *q.Name, strings.Join(editor.IDs(), ", "))
	}
	// A name with a command, or none, is checked with the file as it will
	// be (editKeys parses it): command needs a name.
	err := d.editKeys(func(e *keyEdit) {
		if q.Name != nil {
			e.setOrDelete("editor", "name", *q.Name, *q.Name == "")
		}
		if q.Command != nil {
			e.setOrDelete("editor", "command", *q.Command, *q.Command == "")
		}
	})
	if err != nil {
		return nil, err
	}
	reloadErr := d.reload()
	return d.editorConfig(), reloadErr
}

// noEditor is the error of a workspace.open that asked for a given editor
// that is not installed.
func noEditor(id string) error {
	return &api.Error{Code: api.CodeApp, Message: "editor " + id + " not found", Msg: msg.New(msg.NoEditor, "editor", id)}
}
