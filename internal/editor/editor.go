// Package editor knows which code editors sulky can open a workspace in
// and how each one is told to: which command it ships, where its app
// bundle keeps that command, how it takes several folders and a file at a
// line, and (remote.go) whether it opens a folder on another machine over
// SSH. The daemon detects what is installed (it runs on the machine whose
// files are opened), picks the editor the person configured or the first
// found, and hands clients a ready argv; clients only execute it.
//
// Detection runs no repo code and starts no process: it looks along a
// PATH string and stats a handful of fixed bundle paths, so it is cheap
// and safe to repeat. The package is pure: of sulky it imports only
// internal/paths, for the home directory in a command.
package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/gethash/sulky/internal/paths"
	"github.com/gethash/sulky/internal/testhook"
)

// Auto is the editor name that picks the first editor found.
const Auto = "auto"

// Roots is how an editor takes the folders of a workspace.
type Roots int

const (
	// Dir: one folder, the workspace's (a single repo's worktree, or the
	// folder that holds the worktrees of several repos).
	Dir Roots = iota
	// Folders: each repo's folder as an argument; one window for all.
	Folders
	// CodeWorkspace: several repos open through a generated
	// .code-workspace file, which only the VS Code family reads.
	CodeWorkspace
)

// Goto is how an editor is told to open a file at a line.
type Goto int

const (
	GotoFlag     Goto = iota // --goto file:line
	GotoColon                // file:line
	GotoLineFlag             // --line N file, after the folder
	GotoXed                  // -l N file
	GotoPlus                 // +N file
	GotoNovaFlag             // open file -l N
)

// Bundle is an editor's macOS app.
type Bundle struct {
	// ID is the bundle identifier (CFBundleIdentifier), for clients and
	// tools that address the app by it.
	ID string
	// App is the bundle's folder name inside /Applications or
	// ~/Applications.
	App string
	// CLI is the editor's command inside the bundle, relative to it; an
	// absolute path is a command outside the bundle (Xcode's xed). An
	// app without its command opens through `open -a`, without a line.
	CLI string
}

// Editor is one supported editor.
type Editor struct {
	ID   string // what config.toml's [editor] name says
	Name string // what a person is shown
	// Bins are the command names looked up along PATH, in order.
	Bins    []string
	Bundles []Bundle
	Roots   Roots
	Goto    Goto
	// FileWithDir: with a file, the folder is passed too, so the file
	// opens inside the project (JetBrains). Without it the file alone is
	// passed (Xcode, BBEdit, Nova open a file, not a folder, in its window).
	FileWithDir bool
	// Remote is how the editor opens a folder on another machine over
	// SSH (remote.go); RemoteNone: it cannot.
	Remote RemoteForm
}

// vscodeFamily is the bundle layout shared by VS Code and its forks: the
// command lives in Contents/Resources/app/bin.
func vscodeFamily(id, app, cli string) []Bundle {
	return []Bundle{{ID: id, App: app, CLI: "Contents/Resources/app/bin/" + cli}}
}

// jetbrains is one JetBrains IDE; its command is the launcher in
// Contents/MacOS, named like the IDE. Apps lists the bundles of its
// editions.
func jetbrains(id, name, launcher string, apps ...Bundle) Editor {
	for i := range apps {
		apps[i].CLI = "Contents/MacOS/" + launcher
	}
	return Editor{ID: id, Name: name, Bins: []string{launcher}, Bundles: apps, Roots: Dir, Goto: GotoLineFlag, FileWithDir: true}
}

// Editors lists every supported editor, in the order "auto" tries them.
//
// Not verified against an installed copy here (marked in the table's
// comments): Nova's bundle identifier and command path; the rest was read
// from each editor's documentation or install.
var Editors = []Editor{
	{ID: "vscode", Name: "VS Code", Bins: []string{"code"}, Roots: CodeWorkspace, Goto: GotoFlag, Remote: RemoteVSCode,
		Bundles: vscodeFamily("com.microsoft.VSCode", "Visual Studio Code.app", "code")},
	// Grok Build is Cursor renamed (30 Nov 2026). The bundle kept Cursor's
	// identifier, the random one its Electron toolchain made, and still
	// ships a cursor command beside grok-build (read from 3.34.14).
	// Installs from before the rename are a Cursor.app with only cursor.
	{ID: "grokbuild", Name: "Grok Build", Bins: []string{"grok-build", "cursor"}, Roots: CodeWorkspace, Goto: GotoFlag, Remote: RemoteVSCode,
		Bundles: append(vscodeFamily("com.todesktop.230313mzl4w4u92", "Grok Build.app", "grok-build"),
			vscodeFamily("com.todesktop.230313mzl4w4u92", "Cursor.app", "cursor")...)},
	{ID: "windsurf", Name: "Windsurf", Bins: []string{"windsurf"}, Roots: CodeWorkspace, Goto: GotoFlag, Remote: RemoteVSCode,
		Bundles: vscodeFamily("com.exafunction.windsurf", "Windsurf.app", "windsurf")},
	// Zed's command opens several folders in one window and takes file:line.
	{ID: "zed", Name: "Zed", Bins: []string{"zed"}, Roots: Folders, Goto: GotoColon, Remote: RemoteZed,
		Bundles: []Bundle{{ID: "dev.zed.Zed", App: "Zed.app", CLI: "Contents/MacOS/cli"}}},
	{ID: "vscodium", Name: "VSCodium", Bins: []string{"codium", "vscodium"}, Roots: CodeWorkspace, Goto: GotoFlag,
		Bundles: vscodeFamily("com.vscodium", "VSCodium.app", "codium")},
	{ID: "sublime", Name: "Sublime Text", Bins: []string{"subl"}, Roots: Folders, Goto: GotoColon,
		Bundles: []Bundle{{ID: "com.sublimetext.4", App: "Sublime Text.app", CLI: "Contents/SharedSupport/bin/subl"}}},
	jetbrains("idea", "IntelliJ IDEA", "idea",
		Bundle{ID: "com.jetbrains.intellij", App: "IntelliJ IDEA.app"},
		Bundle{ID: "com.jetbrains.intellij.ce", App: "IntelliJ IDEA CE.app"}),
	jetbrains("webstorm", "WebStorm", "webstorm", Bundle{ID: "com.jetbrains.WebStorm", App: "WebStorm.app"}),
	jetbrains("pycharm", "PyCharm", "pycharm",
		Bundle{ID: "com.jetbrains.pycharm", App: "PyCharm.app"},
		Bundle{ID: "com.jetbrains.pycharm.ce", App: "PyCharm CE.app"}),
	jetbrains("goland", "GoLand", "goland", Bundle{ID: "com.jetbrains.goland", App: "GoLand.app"}),
	jetbrains("rustrover", "RustRover", "rustrover", Bundle{ID: "com.jetbrains.rustrover", App: "RustRover.app"}),
	jetbrains("phpstorm", "PhpStorm", "phpstorm", Bundle{ID: "com.jetbrains.PhpStorm", App: "PhpStorm.app"}),
	jetbrains("clion", "CLion", "clion", Bundle{ID: "com.jetbrains.CLion", App: "CLion.app"}),
	jetbrains("rubymine", "RubyMine", "rubymine", Bundle{ID: "com.jetbrains.rubymine", App: "RubyMine.app"}),
	jetbrains("datagrip", "DataGrip", "datagrip", Bundle{ID: "com.jetbrains.datagrip", App: "DataGrip.app"}),
	// Nova's command ("Install Command-Line Tool" links it to /usr/local/bin)
	// is the SharedSupport/nova of the bundle; its --line flag is from
	// Nova's documentation, not tried here.
	{ID: "nova", Name: "Nova", Bins: []string{"nova"}, Roots: Dir, Goto: GotoNovaFlag,
		Bundles: []Bundle{{ID: "com.panic.Nova", App: "Nova.app", CLI: "Contents/SharedSupport/nova"}}},
	{ID: "bbedit", Name: "BBEdit", Bins: []string{"bbedit"}, Roots: Dir, Goto: GotoPlus,
		Bundles: []Bundle{{ID: "com.barebones.bbedit", App: "BBEdit.app", CLI: "Contents/Helpers/bbedit_tool"}}},
	// /usr/bin/xed exists on every Mac with the developer tools stub, so
	// Xcode counts as installed only with its app.
	{ID: "xcode", Name: "Xcode", Roots: Dir, Goto: GotoXed,
		Bundles: []Bundle{{ID: "com.apple.dt.Xcode", App: "Xcode.app", CLI: "/usr/bin/xed"}}},
}

// ByID returns the supported editor with that id.
func ByID(id string) (Editor, bool) {
	for _, e := range Editors {
		if e.ID == id {
			return e, true
		}
	}
	return Editor{}, false
}

// IDs lists the editor ids a config may name, after Auto.
func IDs() []string {
	out := []string{Auto}
	for _, e := range Editors {
		out = append(out, e.ID)
	}
	return out
}

// Valid reports whether name is Auto, empty (Auto) or an editor id.
func Valid(name string) bool {
	if name == "" || name == Auto {
		return true
	}
	_, ok := ByID(name)
	return ok
}

// CodeWorkspaceStyle reports whether the editor opens several repos
// through a .code-workspace file.
func (e Editor) CodeWorkspaceStyle() bool { return e.Roots == CodeWorkspace }

// Found is an editor that is installed.
type Found struct {
	Editor
	// Path is what runs: the command, or the app bundle when the editor
	// has no command here (CLI false).
	Path string
	CLI  bool
	// App is the bundle's folder, "" for an editor found along PATH
	// without one.
	App string
}

// AppDirs are the folders that hold macOS apps (nil on other systems).
// SULKY_TEST_EDITOR_APPS is for tests only: a list of folders instead
// ("-": none), so a test never finds the editors of the machine it runs on.
func AppDirs() []string {
	if v, ok := testhook.Lookup("SULKY_TEST_EDITOR_APPS"); ok {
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

// Detect finds the installed editors, in the order of Editors. path is a
// PATH string searched for each editor's commands; appDirs are the folders
// that hold macOS apps (nil on other systems). A command on PATH wins over
// a bundle, since a person's own link (code-insiders as code) says what
// they use.
func Detect(path string, appDirs []string) []Found {
	var out []Found
	for _, e := range Editors {
		if f, ok := detectOne(e, path, appDirs); ok {
			out = append(out, f)
		}
	}
	return out
}

func detectOne(e Editor, path string, appDirs []string) (Found, bool) {
	for _, b := range e.Bins {
		if p, ok := LookPath(b, path); ok {
			return Found{Editor: e, Path: p, CLI: true}, true
		}
	}
	for _, dir := range appDirs {
		for _, b := range e.Bundles {
			app := filepath.Join(dir, b.App)
			if fi, err := os.Stat(app); err != nil || !fi.IsDir() {
				continue
			}
			cli := b.CLI
			if cli != "" && !filepath.IsAbs(cli) {
				cli = filepath.Join(app, cli)
			}
			if cli != "" && executable(cli) {
				return Found{Editor: e, Path: cli, CLI: true, App: app}, true
			}
			return Found{Editor: e, Path: app, App: app}, true
		}
	}
	return Found{}, false
}

// LookPath finds an executable named name in the folders of path (a PATH
// string). A name with a separator is taken as it is.
func LookPath(name, path string) (string, bool) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, executable(name)
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		if p := filepath.Join(dir, name); executable(p) {
			return p, true
		}
	}
	return "", false
}

func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// Resolve picks the editor to use. name is Auto (or empty) for the first of
// found, else an editor id; command, only with an id, replaces that
// editor's command (code-insiders for vscode): a bare name is looked up
// along path. ok is false when nothing fits.
func Resolve(name, command, path string, found []Found) (Found, bool) {
	if name == "" || name == Auto {
		if len(found) == 0 {
			return Found{}, false
		}
		return found[0], true
	}
	e, ok := ByID(name)
	if !ok {
		return Found{}, false
	}
	if command != "" {
		p, ok := LookPath(paths.ExpandHome(command), path)
		return Found{Editor: e, Path: p, CLI: true}, ok
	}
	for _, f := range found {
		if f.ID == name {
			return f, true
		}
	}
	return Found{}, false
}

// Target is what to open, as the daemon knows the workspace.
type Target struct {
	// Dir is the workspace's folder.
	Dir string
	// Folders are the repos' worktrees (just Dir for a single repo).
	Folders []string
	// CodeWorkspace is the generated .code-workspace file of a
	// multi-repo workspace; empty for a single repo, or when none was
	// written.
	CodeWorkspace string
}

func (t Target) roots(r Roots) []string {
	switch {
	case r == CodeWorkspace && t.CodeWorkspace != "":
		return []string{t.CodeWorkspace}
	case r == Folders && len(t.Folders) > 0:
		return t.Folders
	}
	return []string{t.Dir}
}

// Argv is the command line that opens the target, and file at line when
// file is given (an absolute path; line 0 is no line). An editor found
// without its command opens through `open -a`, without a line.
func (f Found) Argv(t Target, file string, line int) []string {
	roots := t.roots(f.Roots)
	if !f.CLI {
		argv := append([]string{"open", "-a", f.Path}, roots...)
		if file != "" {
			argv = append(argv, file)
		}
		return argv
	}
	argv := []string{f.Path}
	if file == "" {
		if f.Goto == GotoNovaFlag {
			argv = append(argv, "open")
		}
		return append(argv, roots...)
	}
	l := strconv.Itoa(line)
	if f.Roots != Dir || f.FileWithDir {
		argv = append(argv, roots...)
	}
	switch f.Goto {
	case GotoFlag:
		argv = append(argv, "--goto", withLine(file, line))
	case GotoColon:
		argv = append(argv, withLine(file, line))
	case GotoLineFlag:
		if line > 0 {
			argv = append(argv, "--line", l)
		}
		argv = append(argv, file)
	case GotoXed:
		if line > 0 {
			argv = append(argv, "-l", l)
		}
		argv = append(argv, file)
	case GotoPlus:
		if line > 0 {
			argv = append(argv, "+"+l)
		}
		argv = append(argv, file)
	case GotoNovaFlag:
		argv = append(argv, "open", file)
		if line > 0 {
			argv = append(argv, "-l", l)
		}
	}
	return argv
}

func withLine(file string, line int) string {
	if line > 0 {
		return file + ":" + strconv.Itoa(line)
	}
	return file
}
