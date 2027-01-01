package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/editor"
)

// sshHostEnv names the SSH host (an alias of the person's ssh config) the
// daemon of this session's socket forward is reached through. The Mac app
// sets it in the terminals and TUIs it opens for a daemon on another
// machine; with it `ws open` and the TUI's o can start an editor here that
// opens the files there.
const sshHostEnv = "SULKY_SSH_HOST"

// localEditors says where editors are looked up on this machine: the PATH
// string and the folders that hold apps. A variable so tests do not find
// the editors of the machine they run on.
var localEditors = func() (path string, appDirs []string) { return editor.LocalPath(), editor.AppDirs() }

// editorCmd and editorArgvCmd are a helper of the Mac app: the editor
// table lives in Go, so the app asks its bundled sulky which command opens
// a path in an editor installed on the Mac.
func editorCmd() *cobra.Command {
	c := &cobra.Command{
		Use:    "editor",
		Short:  "Work out how an editor opens files",
		Hidden: true,
	}
	c.AddCommand(editorArgvCmd())
	return c
}

// editorArgvResult is what `editor argv` prints: the command to run on
// this machine and which editor it starts.
type editorArgvResult struct {
	ID     string   `json:"id"`     // vscode, zed, …
	Editor string   `json:"editor"` // VS Code, Zed, …
	Argv   []string `json:"argv"`
	Remote bool     `json:"remote"` // the command opens the files over SSH
}

func editorArgvCmd() *cobra.Command {
	var host, ed, pref, workspaceFile string
	var folders []string
	c := &cobra.Command{
		Use:   "argv <folder> [<file>[:<line>]]",
		Short: "Print the command that opens a folder in an editor here",
		Long: long("Looks the editors up on this machine (not the daemon's) and prints, as one line of JSON " +
			`{"id", "editor", "argv", "remote"}, the command that opens the folder, and the file at :<line>, in one of them. ` +
			"Without --remote the folder is on this machine; with it, on the machine behind that SSH host, and only an " +
			"editor that can open files over SSH is used (VS Code, Grok Build, Windsurf, Zed). A reason, and exit status 1, " +
			"when none fits. The paths are those of the machine they are on: with several repos, --folder names each " +
			"repo's worktree and --code-workspace the generated .code-workspace file, as workspace.open answers them."),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, appDirs := localEditors()
			if host != "" && pref == "" && ed == "" {
				pref = remotePref()
			}
			res, err := editorArgv(host, ed, pref, args, folders, workspaceFile, path, appDirs)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), res)
		},
	}
	c.Flags().StringVar(&host, "remote", "", "the SSH `host` the files are on (an alias of your ssh config); empty: the files are on this machine")
	c.Flags().StringVar(&ed, "editor", "", "the `editor` to use (an id like zed or vscode), instead of auto or --remote-pref")
	c.Flags().StringVar(&pref, "remote-pref", "", "[editor] remote: auto, off or an editor `id`; empty: asked of the daemon")
	c.Flags().StringArrayVar(&folders, "folder", nil, "a repo's worktree of a workspace with several repos (repeatable)")
	c.Flags().StringVar(&workspaceFile, "code-workspace", "", "the generated .code-workspace `file` of a workspace with several repos")
	return c
}

// editorArgv is `editor argv`: args are the folder and the optional
// file[:line]. host "" is a local open, else over SSH on host with the
// editor pref and ed pick (see editor.ResolveRemote).
func editorArgv(host, ed, pref string, args, folders []string, workspaceFile, path string, appDirs []string) (editorArgvResult, error) {
	t := editor.Target{Dir: args[0], Folders: folders, CodeWorkspace: workspaceFile}
	var file string
	var line int
	if len(args) == 2 {
		file, line = splitLine(args[1])
	}
	if host != "" {
		f, argv, err := editor.OpenRemote(pref, ed, host, t, file, line, path, appDirs)
		if err != nil {
			return editorArgvResult{}, err
		}
		return editorArgvResult{ID: f.ID, Editor: f.Name, Argv: argv, Remote: true}, nil
	}
	if ed != "" && !editor.Valid(ed) {
		return editorArgvResult{}, fmt.Errorf("editor %q is not one of %s", ed, joinIDs())
	}
	f, ok := editor.Resolve(ed, "", path, editor.Detect(path, appDirs))
	if !ok {
		if ed != "" {
			return editorArgvResult{}, fmt.Errorf("editor %s not found on this machine", ed)
		}
		return editorArgvResult{}, errors.New("no editor found on this machine")
	}
	return editorArgvResult{ID: f.ID, Editor: f.Name, Argv: f.Argv(t, file, line)}, nil
}

func joinIDs() string { return fmt.Sprint(editor.IDs()) }

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", b)
	return err
}

// remotePref is [editor] remote as the daemon has it; auto when it cannot
// be asked or is an older daemon without the key.
func remotePref() string {
	var ec api.EditorConfig
	if err := call(api.MConfigEditor, nil, &ec); err != nil {
		return editor.RemoteAuto
	}
	return cmp.Or(ec.Remote, editor.RemoteAuto)
}

// openRemoteEditor is `ws open` for a daemon on another machine: when the
// app told this terminal which SSH host reaches it, the editor of this
// machine that can open files over SSH starts; else, or when none can, the
// paths are printed for the person to open there.
func openRemoteEditor(res api.WorkspaceOpenResult, printOnly bool, ed string) error {
	fmt.Println(res.Target)
	if res.File != "" {
		fmt.Println(gotoArg(res))
	}
	host := os.Getenv(sshHostEnv)
	if host == "" {
		fmt.Fprintln(os.Stderr, "the daemon runs on another machine: open it there (to open it from here, reach the daemon through the app's tunnel: it knows the SSH host)")
		return nil
	}
	path, appDirs := localEditors()
	pref := ""
	if ed == "" {
		pref = remotePref()
	}
	t := editor.Target{Dir: res.Target, Folders: res.Folders, CodeWorkspace: res.CodeWorkspace}
	f, argv, err := editor.OpenRemote(pref, ed, host, t, res.File, res.Line, path, appDirs)
	switch {
	case err != nil && ed != "":
		return err // asked for by name: say why not
	case err != nil:
		fmt.Fprintln(os.Stderr, err.Error()+" – open it there")
		return nil
	case printOnly:
		fmt.Println(shellLine(argv))
		return nil
	}
	return runEditor(api.WorkspaceOpenResult{Argv: argv, Editor: f.Name + " on " + host, Target: res.Target})
}

// handoffFromHere says how to run a handed-off session's resume command,
// which runs on the daemon's machine, from this one: over ssh -t, in a
// login shell since the command's program (claude, codex) is often only on
// the PATH a login shell sets up. Without the host it only says where the
// command runs.
func handoffFromHere(host, hint string) string {
	if host == "" {
		return "the daemon runs on another machine: run that command there"
	}
	return "from here, on " + host + ":\n  " + shellLine([]string{"ssh", "-t", host, shellLine([]string{"bash", "-lc", hint})})
}
