package api

// ---- repos and folders on the daemon's machine ----
//
// A client that adds a project does not see the daemon's disk (the daemon
// may run on another machine), so it asks the daemon: which folders match
// what was typed (fs.dirs), what a folder is (project.inspect_path), and it
// can have the daemon clone a repository (project.clone).

const (
	MFSDirs             = "fs.dirs"              // params FSDirsParams; result FSDirsResult
	MProjectInspect     = "project.inspect_path" // params ProjectInspectParams; result ProjectInspectResult
	MProjectClone       = "project.clone"        // params ProjectCloneParams; result ProjectCloneResult; progress and end as events (bus.ProjectCloneProgress, bus.ProjectCloneDone)
	MProjectCloneCancel = "project.clone_cancel" // params ProjectCloneRef; result {}; the clone ends with a project.clone_done event
	FSDirsMax           = 200                    // most folders fs.dirs returns
	InspectBranchesMax  = 500                    // most branches project.inspect_path lists
)

// FSDirsParams: Path is what the person typed on the daemon's machine, an
// absolute path or one starting with ~ (the daemon user's home). Its last
// component is a name prefix, matched without regard to case, among the
// folders of what comes before: "~/src/sul" lists the folders of ~/src whose
// names start with "sul", "~/src/" all of them. A relative path is refused.
// Hidden folders (a name starting with a dot) are listed only with Hidden.
type FSDirsParams struct {
	Path   string `json:"path"`
	Hidden bool   `json:"hidden,omitempty"`
}

// FSDirsResult lists folders only, never files, sorted by name without
// regard to case, at most FSDirsMax (Truncated: there were more). Dir is the
// folder that was listed, absolute ("~" resolved), Prefix the name prefix
// that was matched. A Dir that does not exist or cannot be read gives an
// empty list, not an error: the person is still typing.
type FSDirsResult struct {
	Dir       string  `json:"dir"`
	Prefix    string  `json:"prefix"`
	Dirs      []FSDir `json:"dirs"`
	Truncated bool    `json:"truncated,omitempty"`
}

// FSDir is one folder. Git: it holds a .git folder or file. Branch is the
// branch HEAD names, read from the file; Detached: HEAD is a commit.
type FSDir struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Git      bool   `json:"git,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached,omitempty"`
}

// ProjectInspectParams: Path as in FSDirsParams (absolute or ~; a relative
// one is refused).
type ProjectInspectParams struct {
	Path string `json:"path"`
}

// ProjectInspectResult says what a folder that is not a project yet is.
// The git facts are read with the daemon's own safe git runner (no hooks,
// no filters, no fsmonitor, with timeouts) and only for a folder that is a
// repo's top level; they stay empty otherwise, and also when git refuses
// the folder (Error says why).
type ProjectInspectResult struct {
	// Path is the absolute path asked for ("~" resolved).
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	IsDir  bool   `json:"is_dir"`
	// IsGit: Path is the top level of a git repo (a .git folder or file).
	IsGit bool `json:"is_git"`
	// HasCommits: the repo has a commit (an empty one is refused when a
	// workspace is made from it).
	HasCommits bool `json:"has_commits"`
	// DefaultBranch is origin/HEAD's branch where the repo has it locally,
	// else the branch checked out (the base a project would use).
	DefaultBranch string `json:"default_branch,omitempty"`
	// CurrentBranch is the branch HEAD names ("" when detached).
	CurrentBranch string `json:"current_branch,omitempty"`
	// Branches are the local branches, at most InspectBranchesMax.
	Branches []string `json:"branches"`
	// Remotes are the repo's remotes with their URLs, a password in a URL
	// replaced by ***.
	Remotes []InspectRemote `json:"remotes"`
	// Project is the id of the project that already has this folder as a
	// repo ("" when it is none yet).
	Project string `json:"project,omitempty"`
	Error   string `json:"error,omitempty"`
}

// InspectRemote is one remote of a repo.
type InspectRemote struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ProjectCloneParams starts a clone on the daemon's machine and adds the
// project when it is done, as project.add does (one repo, named after the
// repository), with these agent settings, checked before git starts: a
// setting project.add would refuse is refused here and nothing is cloned.
//
// URL is https://, ssh://, git:// or file://, an scp-like user@host:path or
// an absolute path (or ~/…) to a local repository. Nothing else: no http://,
// no ext:: and other transport helpers, nothing starting with a dash.
// Dir is the folder to clone into (absolute or ~); empty: [daemon]
// clone_dir (default ~/src) plus the repository's name from the URL. It must
// not exist or be an empty folder. ID is the project id (empty: made from
// the repository's name, with -2, -3… if taken), Name its display name
// (empty: the id).
//
// The clone authenticates the way git does on the daemon's machine (its ssh
// agent, its credential helpers; no password prompt). It runs no code of the
// repository: no hooks, no filters, no submodules.
type ProjectCloneParams struct {
	URL  string `json:"url"`
	Dir  string `json:"dir,omitempty"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	ProjectAgent
}

// ProjectCloneResult comes at once, when the clone has begun. Dir is the
// absolute target and ID the project id the clone will add. Progress and the
// end arrive as events (topic all) with this CloneID: the events can reach a
// client before this answer, so match them once the answer is read.
type ProjectCloneResult struct {
	CloneID string `json:"clone_id"`
	Dir     string `json:"dir"`
	ID      string `json:"id"`
}

// ProjectCloneRef names a clone in progress.
type ProjectCloneRef struct {
	CloneID string `json:"clone_id"`
}

// Clone phases, in the order git reports them (CloneProgress.Phase).
const (
	ClonePhaseStarting    = "starting"    // git began; no percentage yet
	ClonePhaseCounting    = "counting"    // the remote counts objects
	ClonePhaseCompressing = "compressing" // the remote compresses them
	ClonePhaseReceiving   = "receiving"   // objects arrive
	ClonePhaseResolving   = "resolving"   // deltas are resolved
	ClonePhaseCheckout    = "checkout"    // files are written
)

// CloneProgress is the data of a bus.ProjectCloneProgress event: where the
// clone is. Percent is 0–100 within the phase (-1: none known). Detail is
// git's own line ("Receiving objects:  42% (21/50), 1.2 MiB | 3.0 MiB/s"),
// in English, for a client that wants to show more than the percentage.
type CloneProgress struct {
	CloneID string `json:"clone_id"`
	Phase   string `json:"phase"`
	Percent int    `json:"percent"`
	Detail  string `json:"detail,omitempty"`
}

// CloneDone is the data of a bus.ProjectCloneDone event, the end of a
// clone: it worked (Project is the new project's id, Dir the clone), failed
// (Error says why in git's words; the partial folder is gone), or was
// cancelled (Cancelled; the folder is gone). When the clone worked and
// adding the project failed, Error says so and Dir stays.
type CloneDone struct {
	CloneID   string `json:"clone_id"`
	Dir       string `json:"dir"`
	Project   string `json:"project,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Error     string `json:"error,omitempty"`
}
