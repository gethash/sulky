// Package store is the SQLite state and index (see docs/PROJECT.md §6).
// Full frame payloads live in the per-session events.jsonl; the event table
// is only an index.
package store

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/msg"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	// Table rebuilds need foreign keys off; they are verified before commit.
	if _, err := s.db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer s.db.Exec("PRAGMA foreign_keys = ON")
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if err := checkMigrationNames(names); err != nil {
		return err
	}
	for i, name := range names {
		n := i + 1
		if n <= version {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if rows, err := tx.Query("PRAGMA foreign_key_check"); err != nil {
			tx.Rollback()
			return err
		} else {
			bad := rows.Next()
			rows.Close()
			if bad {
				tx.Rollback()
				return fmt.Errorf("migration %s: foreign key violations", name)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", n)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// checkMigrationNames verifies that the sorted file names are numbered
// 001, 002, ... without gaps or repeats. The schema version is a file's
// position, so two branches that each add a 046_ would make a database that
// ran one of them skip or repeat the other.
func checkMigrationNames(names []string) error {
	for i, name := range names {
		if want := fmt.Sprintf("%03d_", i+1); !strings.HasPrefix(name, want) {
			return fmt.Errorf("migration %s: want the prefix %s (migrations are numbered without gaps or repeats)", name, want)
		}
	}
	return nil
}

// Version returns the schema version.
func (s *Store) Version() (int, error) {
	var v int
	err := s.db.QueryRow("PRAGMA user_version").Scan(&v)
	return v, err
}

func now() int64 { return time.Now().UnixMilli() }

// ---- projects & repos ----

type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Harness   string `json:"harness"`
	Model     string `json:"model,omitempty"`
	Mode      string `json:"mode,omitempty"`
	CreatedAt int64  `json:"created_at"`
	Archived  bool   `json:"archived"`
}

type Repo struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	IsGit         bool   `json:"is_git"`
	DefaultBranch string `json:"default_branch,omitempty"`
}

// UpsertProject inserts or updates a project and replaces its repo list:
// repos no longer listed are archived (kept for the workspaces that still
// use them). Projects missing from config are marked archived by
// ArchiveProjectsExcept.
func (s *Store) UpsertProject(p Project, repos []Repo) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO project(id,name,harness,model,mode,created_at,archived) VALUES(?,?,?,?,?,?,0)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, harness=excluded.harness, model=excluded.model, mode=excluded.mode, archived=0`,
		p.ID, p.Name, p.Harness, nullStr(p.Model), nullStr(p.Mode), now())
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE repo SET archived=1 WHERE project_id=?`, p.ID); err != nil {
		return err
	}
	for _, r := range repos {
		_, err = tx.Exec(`INSERT INTO repo(id,project_id,name,path,is_git,default_branch,archived) VALUES(?,?,?,?,?,?,0)
			ON CONFLICT(id) DO UPDATE SET path=excluded.path, is_git=excluded.is_git, default_branch=excluded.default_branch, archived=0`,
			r.ID, p.ID, r.Name, r.Path, boolInt(r.IsGit), nullStr(r.DefaultBranch))
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ArchiveProjectsExcept marks all projects not in keep as archived.
func (s *Store) ArchiveProjectsExcept(keep []string) error {
	if len(keep) == 0 {
		_, err := s.db.Exec(`UPDATE project SET archived=1`)
		return err
	}
	q := `UPDATE project SET archived=1 WHERE id NOT IN (` + placeholders(len(keep)) + `)`
	_, err := s.db.Exec(q, anys(keep)...)
	return err
}

func (s *Store) Projects() ([]Project, error) {
	rows, err := s.db.Query(`SELECT id,name,harness,COALESCE(model,''),COALESCE(mode,''),created_at,archived FROM project WHERE archived=0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		var arch int
		if err := rows.Scan(&p.ID, &p.Name, &p.Harness, &p.Model, &p.Mode, &p.CreatedAt, &arch); err != nil {
			return nil, err
		}
		p.Archived = arch != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Project(id string) (Project, error) {
	var p Project
	var arch int
	err := s.db.QueryRow(`SELECT id,name,harness,COALESCE(model,''),COALESCE(mode,''),created_at,archived FROM project WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Harness, &p.Model, &p.Mode, &p.CreatedAt, &arch)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("project %q: %w", id, ErrNotFound)
	}
	p.Archived = arch != 0
	return p, err
}

// Repos lists the project's current repos (those in config.toml).
func (s *Store) Repos(projectID string) ([]Repo, error) {
	return s.repos(`SELECT id,project_id,name,path,is_git,COALESCE(default_branch,'') FROM repo WHERE project_id=? AND archived=0 ORDER BY name`, projectID)
}

// AllRepos also lists archived repos, which older workspaces may still have
// a worktree of.
func (s *Store) AllRepos(projectID string) ([]Repo, error) {
	return s.repos(`SELECT id,project_id,name,path,is_git,COALESCE(default_branch,'') FROM repo WHERE project_id=? ORDER BY name`, projectID)
}

func (s *Store) repos(query, projectID string) ([]Repo, error) {
	rows, err := s.db.Query(query, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Repo
	for rows.Next() {
		var r Repo
		var g int
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Name, &r.Path, &g, &r.DefaultBranch); err != nil {
			return nil, err
		}
		r.IsGit = g != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- workspaces ----

type Workspace struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	PortBase    int    `json:"port_base,omitempty"`
	State       string `json:"state"` // ready | setting_up | error | archived
	StateDetail string `json:"state_detail,omitempty"`
	// StateMessage says StateDetail in a form clients translate
	// (msg.SetupFailed, msg.SetupTimedOut).
	StateMessage *msg.Message `json:"state_message,omitempty"`
	// StateSince is when the workspace entered its state (unix ms; 0 for
	// states set before it was recorded).
	StateSince int64 `json:"state_since,omitempty"`
	// NotifiedSince is the state entry a notification was sent for.
	NotifiedSince int64           `json:"-"`
	CreatedAt     int64           `json:"created_at"`
	ArchivedAt    int64           `json:"archived_at,omitempty"`
	Repos         []WorkspaceRepo `json:"repos,omitempty"`
	// StartPending: a session starts once the setup ends well
	// (session.start with after_setup).
	StartPending bool `json:"start_pending,omitempty"`
	// Title is what the workspace is shown as (Name stays its short name
	// in folders and branches): set by the person (TitleByPerson,
	// workspace.rename) or, while they set none, the title the agent of
	// its newest session reported ("": none yet; show Name).
	Title         string `json:"title,omitempty"`
	TitleByPerson bool   `json:"title_by_person,omitempty"`
	// Start is set only by workspace.create's dry run with a prompt (or
	// attachments): what the first session would start with.
	Start *WorkspaceStart `json:"start,omitempty"`
	// SpawnedBy is the session whose agent started the workspace (sulky's
	// MCP tool start_workspace); "": a person did. Such a workspace gets
	// no orchestration tools of its own.
	SpawnedBy string `json:"spawned_by,omitempty"`
	// SpawnedByWorkspace is the ref of that session's workspace ("": a
	// person started it), read along so lists need no other lookup.
	SpawnedByWorkspace string `json:"spawned_by_workspace,omitempty"`
	// RestoredFrom is the archived workspace this one was restored from
	// (workspace.restore; "": none): its sessions are the earlier runs
	// workspace.sessions pages into.
	RestoredFrom string `json:"restored_from,omitempty"`
	// ArchivedBy says who archived the workspace: "" the person,
	// ArchivedByAuto the daemon's sweep (project archive_landed).
	ArchivedBy string `json:"archived_by,omitempty"`
	// BranchAuto: the workspace was created with nothing typed, so its
	// name is a word from sulky's list (workspace.Words) and so is its new
	// branch sulky/<name>, which the first prompt renames once, before the
	// agent runs (session.start). False once an agent has started.
	BranchAuto bool `json:"branch_auto,omitempty"`
}

// ArchivedByAuto is Workspace.ArchivedBy of a workspace the daemon archived
// because its work had landed.
const ArchivedByAuto = "auto"

// WorkspaceStart echoes the start settings of workspace.create's dry run
// as given: "" takes the project's (model and effort only with the
// project's harness, as in session.start).
type WorkspaceStart struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Stop    string `json:"stop,omitempty"`
}

// Workspace kinds: main is the project folder as the person has it (one
// per project, made by sulky), worktree a git worktree per repo on its own
// branch, direct another workspace on the project folder itself (no
// worktree, no setup; several may share the folder).
const (
	KindMain     = "main"
	KindWorktree = "worktree"
	KindDirect   = "direct"
)

// HasGit reports whether a repo of the workspace is under git: commit,
// push, pull requests and sulky's agent tools work there.
func (w Workspace) HasGit() bool {
	for _, r := range w.Repos {
		if r.HasGit() {
			return true
		}
	}
	return false
}

// Workspace states.
const (
	WSReady     = "ready"
	WSSettingUp = "setting_up"
	WSError     = "error"
	WSArchived  = "archived"
)

type WorkspaceRepo struct {
	RepoID     string `json:"repo_id"`
	Path       string `json:"path"`
	Branch     string `json:"branch,omitempty"`
	Base       string `json:"base,omitempty"` // branch the worktree was created from
	IsWorktree bool   `json:"is_worktree"`
	// IsGit: the repo is a git repo (a worktree is one; in a main or
	// direct workspace the project's repo, whose Branch is then the one
	// checked out there, read live for status, workspace.list and the
	// forge methods).
	IsGit bool `json:"is_git,omitempty"`
	// CreatedBranch: sulky created Branch for this workspace (or for an
	// archived one of the same name it continues). Only such a branch is
	// ever deleted, and only once it landed.
	CreatedBranch bool `json:"created_branch,omitempty"`
	// Reused: the worktree continues an existing branch of that name (from
	// an archived workspace) instead of a new one from Base. Set by
	// workspace.create and its dry run, not stored.
	Reused bool `json:"reused,omitempty"`
	// Restored: how workspace.restore (and its dry run) takes up the repo
	// of the archived workspace: continued (its branch is still there),
	// from_remote (only a remote still has it), new (gone: a new branch
	// from its base), branched (a branch the person chose, made new at the
	// archived commit). Not stored.
	Restored string `json:"restored,omitempty"`
	// CheckedOut (workspace.create's dry run with place branch): the
	// branch is checked out already, there; git allows a branch in one
	// worktree only.
	CheckedOut *BranchHolder `json:"checked_out,omitempty"`
	PRNumber   int           `json:"pr_number,omitempty"`
	PRURL      string        `json:"pr_url,omitempty"`
	PRState    string        `json:"pr_state,omitempty"`
	// PRChecks are the open pull request's checks as the forge last
	// reported them: pending, success or failure ("": none, or not looked
	// at yet); PRMergeable whether it can be merged (nil: unknown).
	PRChecks    string `json:"pr_checks,omitempty"`
	PRMergeable *bool  `json:"pr_mergeable,omitempty"`
	// PRSince is when the pull request's state or checks last changed
	// (unix ms).
	PRSince int64 `json:"pr_since,omitempty"`
	// PRBranch is the branch the pull request was opened from. In a main or
	// direct workspace the daemon shows the pull request only while the
	// folder has that branch checked out.
	PRBranch string `json:"pr_branch,omitempty"`
	// Git facts, filled by the daemon from its periodic git check (never
	// stored; up to [daemon] conflict_check old between turns): commits
	// ahead of and behind the base and origin/<base>, and the size of the
	// change against the base, copy_files left out.
	Ahead        int `json:"ahead,omitempty"`
	Behind       int `json:"behind,omitempty"`
	BehindOrigin int `json:"behind_origin,omitempty"`
	// OriginMoved: the forge's tip of the base branch differs from the
	// local origin/<base> and is not in it, so a fetch would bring new
	// commits; BranchMoved: the head of the branch's open pull request on
	// the forge is not in the local branch (someone pushed to it). Both
	// are read from the forge, not from git (sulky never fetches by
	// itself), never stored, and set only where a token lets the daemon
	// ask.
	OriginMoved bool `json:"origin_moved,omitempty"`
	BranchMoved bool `json:"branch_moved,omitempty"`
	// OriginNew and BranchNew: how many commits the forge has that the
	// last fetch did not bring, behind the same two hints (the forge's
	// count of commits from the local origin/<base>, or origin/<branch>,
	// to its tip). Set only while the matching flag is, and only once the
	// forge has answered the comparison; 0 is "not known". Never stored.
	OriginNew int `json:"origin_new,omitempty"`
	BranchNew int `json:"branch_new,omitempty"`
	// HasOrigin: the repo has a remote named origin, whatever its URL (a
	// forge, another host or a local path), so project.fetch can act on
	// it. Read from the repo's config, never stored.
	HasOrigin bool `json:"has_origin,omitempty"`
	Added     int  `json:"added,omitempty"`
	Deleted   int  `json:"deleted,omitempty"`
	Changed   int  `json:"changed,omitempty"` // files
	// Landed and LandedBy: whether deleting the branch loses nothing, and
	// why (workspace.LandedBy: base, origin, pr, gone). Never stored. The
	// periodic git check fills them for status without the forge (a merged
	// pull request counts once the pull request poll saw it);
	// workspace.list with landed set asks the forge live.
	Landed   bool   `json:"landed,omitempty"`
	LandedBy string `json:"landed_by,omitempty"`
	// OwnCommits (filled with Landed): the branch had commits of its own
	// (workspace.HasOwnCommits), so a landed branch landed work, not just
	// the base it started from.
	OwnCommits bool `json:"own_commits,omitempty"`
	// ForgeHost is the host of the repo's origin (empty: no origin sulky
	// can read), Forge the kind of the configured forge that serves it
	// (github, gitlab, forgejo; empty: none). Filled by the daemon for
	// status and workspace.list, never stored.
	Forge     string `json:"forge,omitempty"`
	ForgeHost string `json:"forge_host,omitempty"`
	// BranchState, for an archived workspace's worktree repo in
	// workspace.list {archived}: kept, deleted or unknown if the repo
	// could not be checked. Never stored.
	BranchState string `json:"branch_state,omitempty"`
	// Head, for an archived workspace's worktree repo: the commit its
	// worktree had checked out when it was archived ("": archived before
	// sulky recorded it). workspace.restore continues the old branch only
	// while that branch still holds this work. Not sent.
	Head string `json:"-"`
	// RestoredWhy (workspace.restore and its dry run, with Restored new):
	// why a new branch started though the old branch still exists –
	// RestoredRecreated or RestoredLanded (package workspace). Neither
	// stored nor sent.
	RestoredWhy string `json:"-"`
}

// HasGit reports whether the repo is under git (a worktree or a git repo
// worked in directly).
func (r WorkspaceRepo) HasGit() bool { return r.IsWorktree || r.IsGit }

// BranchHolder is where a branch is checked out: a workspace of sulky's
// (its id, ref and title), or a worktree sulky does not know (only Path).
// Main: the project folder itself, which the main workspace and every
// direct one work in.
type BranchHolder struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	Workspace   string `json:"workspace,omitempty"`
	Title       string `json:"title,omitempty"`
	Path        string `json:"path"`
	Main        bool   `json:"main,omitempty"`
}

// Ref returns "<project>/<name>".
func (w Workspace) Ref() string { return w.ProjectID + "/" + w.Name }

// SetWorkspaceRepos replaces path and repo list of a workspace (the main
// workspace follows the project's repos in config.toml).
func (s *Store) SetWorkspaceRepos(w Workspace) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE workspace SET path=? WHERE id=?`, w.Path, w.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM workspace_repo WHERE workspace_id=?`, w.ID); err != nil {
		return err
	}
	for _, r := range w.Repos {
		if _, err := tx.Exec(`INSERT INTO workspace_repo(workspace_id,repo_id,path,branch,base,is_worktree,created_branch) VALUES(?,?,?,?,?,?,?)`,
			w.ID, r.RepoID, r.Path, nullStr(r.Branch), nullStr(r.Base), boolInt(r.IsWorktree), boolInt(r.CreatedBranch)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) CreateWorkspace(w Workspace) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if w.CreatedAt == 0 {
		w.CreatedAt = now()
	}
	if w.State == "" {
		w.State = WSReady
	}
	var port any
	if w.PortBase > 0 {
		port = w.PortBase
	}
	if _, err := tx.Exec(`INSERT INTO workspace(id,project_id,name,kind,path,port_base,state,state_detail,created_at,title,title_by_person,spawned_by,restored_from,branch_auto) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		w.ID, w.ProjectID, w.Name, w.Kind, w.Path, port, w.State, nullStr(w.StateDetail), w.CreatedAt, nullStr(w.Title), boolInt(w.TitleByPerson), nullStr(w.SpawnedBy), nullStr(w.RestoredFrom), boolInt(w.BranchAuto)); err != nil {
		return err
	}
	for _, r := range w.Repos {
		if _, err := tx.Exec(`INSERT INTO workspace_repo(workspace_id,repo_id,path,branch,base,is_worktree,created_branch) VALUES(?,?,?,?,?,?,?)`,
			w.ID, r.RepoID, r.Path, nullStr(r.Branch), nullStr(r.Base), boolInt(r.IsWorktree), boolInt(r.CreatedBranch)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const wsCols = `id,project_id,name,kind,path,COALESCE(port_base,0),state,COALESCE(state_detail,''),COALESCE(state_since,0),COALESCE(notified_since,0),created_at,COALESCE(archived_at,0),COALESCE(state_message,''),
	EXISTS(SELECT 1 FROM pending_start p WHERE p.workspace_id=workspace.id),COALESCE(title,''),title_by_person,COALESCE(spawned_by,''),
	COALESCE((SELECT pw.project_id||'/'||pw.name FROM session ps JOIN workspace pw ON pw.id=ps.workspace_id WHERE ps.id=workspace.spawned_by),''),COALESCE(restored_from,''),COALESCE(archived_by,''),branch_auto`

func scanWS(sc interface{ Scan(...any) error }) (Workspace, error) {
	var w Workspace
	var stateMsg string
	err := sc.Scan(&w.ID, &w.ProjectID, &w.Name, &w.Kind, &w.Path, &w.PortBase, &w.State, &w.StateDetail, &w.StateSince, &w.NotifiedSince, &w.CreatedAt, &w.ArchivedAt, &stateMsg, &w.StartPending,
		&w.Title, &w.TitleByPerson, &w.SpawnedBy, &w.SpawnedByWorkspace, &w.RestoredFrom, &w.ArchivedBy, &w.BranchAuto)
	w.StateMessage = decodeMessage(stateMsg)
	return w, err
}

// SetPendingStart holds a session start (JSON params) until the workspace's
// setup ends, replacing one held before.
func (s *Store) SetPendingStart(wsID string, params []byte) error {
	res, err := s.db.Exec(`INSERT INTO pending_start(workspace_id, params, created_at)
		SELECT id, ?, ? FROM workspace WHERE id=? AND archived_at IS NULL
		ON CONFLICT(workspace_id) DO UPDATE SET params=excluded.params, created_at=excluded.created_at`, string(params), now(), wsID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("active workspace %q: %w", wsID, ErrNotFound)
	}
	return nil
}

// TakePendingStart removes and returns the start held for a workspace.
func (s *Store) TakePendingStart(wsID string) ([]byte, bool, error) {
	var p string
	err := s.db.QueryRow(`DELETE FROM pending_start WHERE workspace_id=? RETURNING params`, wsID).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return []byte(p), err == nil, err
}

// SetWorkspaceState updates the runtime state of a workspace.
func (s *Store) SetWorkspaceState(id, state, detail string) error {
	return s.SetWorkspaceStateMessage(id, state, detail, nil)
}

// SetWorkspaceStateMessage is SetWorkspaceState with the detail also as a
// message clients translate.
func (s *Store) SetWorkspaceStateMessage(id, state, detail string, m *msg.Message) error {
	// state_since moves only when the state changes: a new detail for the
	// same state is no new entry.
	_, err := s.db.Exec(`UPDATE workspace SET state_since=CASE WHEN state=? AND state_since IS NOT NULL THEN state_since ELSE ? END, state=?, state_detail=?, state_message=? WHERE id=? AND archived_at IS NULL`,
		state, time.Now().UnixMilli(), state, nullStr(detail), encodeMessage(m), id)
	return err
}

// encodeMessage stores m as JSON (NULL: none); decodeMessage reads it
// back, nil for none or a row it cannot read.
func encodeMessage(m *msg.Message) any {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return string(b)
}

func decodeMessage(s string) *msg.Message {
	if s == "" {
		return nil
	}
	var m msg.Message
	if json.Unmarshal([]byte(s), &m) != nil || m.ID == "" {
		return nil
	}
	return &m
}

// SetWorkspaceNotified records the state entry a notification was sent for.
func (s *Store) SetWorkspaceNotified(id string, since int64) error {
	_, err := s.db.Exec(`UPDATE workspace SET notified_since=? WHERE id=?`, since, id)
	return err
}

// SetWorkspacePort assigns a port block.
func (s *Store) SetWorkspacePort(id string, base int) error {
	_, err := s.db.Exec(`UPDATE workspace SET port_base=? WHERE id=?`, base, id)
	return err
}

// UsedPorts returns the port bases of active workspaces.
func (s *Store) UsedPorts() (map[int]bool, error) {
	rows, err := s.db.Query(`SELECT port_base FROM workspace WHERE archived_at IS NULL AND port_base IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rows.Err()
}

// ArchiveWorkspace marks a workspace archived and frees its port block; a
// session start held for it goes too. by records who archived it ("": the
// person, ArchivedByAuto).
func (s *Store) ArchiveWorkspace(id, by string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM pending_start WHERE workspace_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM terminal_title WHERE workspace_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE workspace SET archived_at=?, state='archived', port_base=NULL, archived_by=NULLIF(?,'') WHERE id=?`, now(), by, id); err != nil {
		return err
	}
	return tx.Commit()
}

// PurgeWorkspace removes all history owned by an archived workspace in
// one transaction. Other workspaces and their sessions remain accessible.
func (s *Store) PurgeWorkspace(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var archived sql.NullInt64
	if err := tx.QueryRow(`SELECT archived_at FROM workspace WHERE id=?`, id).Scan(&archived); err != nil {
		return err
	}
	if !archived.Valid {
		return fmt.Errorf("workspace %s is not archived", id)
	}

	sessions := `SELECT id FROM session WHERE workspace_id=?1`
	statements := []string{
		`DELETE FROM snapshot_repo WHERE snapshot_id IN (SELECT id FROM snapshot WHERE workspace_id=?1)`,
		`DELETE FROM snapshot WHERE workspace_id=?1`,
		`DELETE FROM pending_start WHERE workspace_id=?1`,
		`DELETE FROM terminal_title WHERE workspace_id=?1`,
		`DELETE FROM pr_proposal WHERE workspace_id=?1`,
		`DELETE FROM inbox_hold WHERE entry = 'setup:' || ?1 OR entry = 'proposal:' || ?1
			OR substr(entry,1,length(?1)+4) = 'pr:' || ?1 || '/'
			OR entry IN (SELECT 'session:' || id FROM session WHERE workspace_id=?1)
			OR entry IN (SELECT 'wsproposal:' || id FROM workspace_proposal WHERE source_session IN (` + sessions + `))`,
		`DELETE FROM workspace_proposal WHERE source_session IN (` + sessions + `)`,
	}
	for _, table := range []string{"event", "approval", "search_doc", "search_progress", "queued_prompt", "session_history", "session_turn", "session_turn_state", "file_read"} {
		statements = append(statements, `DELETE FROM `+table+` WHERE session_id IN (`+sessions+`)`)
	}
	statements = append(statements,
		`DELETE FROM session WHERE workspace_id=?1`,
		`DELETE FROM workspace_repo WHERE workspace_id=?1`,
		`UPDATE workspace SET restored_from=(SELECT restored_from FROM workspace WHERE id=?1) WHERE restored_from=?1`,
		`DELETE FROM workspace WHERE id=?1`)
	for _, statement := range statements {
		if _, err := tx.Exec(statement, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// WorkspacesInState lists active workspaces in a given state.
func (s *Store) WorkspacesInState(state string) ([]Workspace, error) {
	rows, err := s.db.Query(`SELECT `+wsCols+` FROM workspace WHERE archived_at IS NULL AND state=?`, state)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		w, err := scanWS(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) Workspace(id string) (Workspace, error) {
	w, err := scanWS(s.db.QueryRow(`SELECT `+wsCols+` FROM workspace WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, fmt.Errorf("workspace %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return w, err
	}
	w.Repos, err = s.workspaceRepos(w.ID)
	return w, err
}

func (s *Store) WorkspaceByName(projectID, name string) (Workspace, error) {
	w, err := scanWS(s.db.QueryRow(`SELECT `+wsCols+` FROM workspace WHERE project_id=? AND name=? AND archived_at IS NULL`, projectID, name))
	if errors.Is(err, sql.ErrNoRows) {
		return w, fmt.Errorf("workspace %s/%s: %w", projectID, name, ErrNotFound)
	}
	if err != nil {
		return w, err
	}
	w.Repos, err = s.workspaceRepos(w.ID)
	return w, err
}

// ArchivedByName is the newest archived workspace of the project with
// that name: names repeat once a workspace is archived, ids never do.
func (s *Store) ArchivedByName(projectID, name string) (Workspace, error) {
	w, err := scanWS(s.db.QueryRow(`SELECT `+wsCols+` FROM workspace WHERE project_id=? AND name=? AND archived_at IS NOT NULL
		ORDER BY archived_at DESC, rowid DESC LIMIT 1`, projectID, name))
	if errors.Is(err, sql.ErrNoRows) {
		return w, fmt.Errorf("archived workspace %s/%s: %w", projectID, name, ErrNotFound)
	}
	if err != nil {
		return w, err
	}
	w.Repos, err = s.workspaceRepos(w.ID)
	return w, err
}

// ArchivedWorkspaces lists archived workspaces, the most recently archived
// first, optionally of one project: those archived before before (unix
// ms; 0: all), at most limit (0: all).
func (s *Store) ArchivedWorkspaces(projectID string, before int64, limit int) ([]Workspace, error) {
	q := `SELECT ` + wsCols + ` FROM workspace WHERE archived_at IS NOT NULL`
	var args []any
	if projectID != "" {
		q += ` AND project_id=?`
		args = append(args, projectID)
	}
	if before > 0 {
		q += ` AND archived_at < ?`
		args = append(args, before)
	}
	q += ` ORDER BY archived_at DESC, rowid DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	return s.workspacesWithRepos(q, args...)
}

// Workspaces lists active workspaces, optionally of one project.
func (s *Store) Workspaces(projectID string) ([]Workspace, error) {
	q := `SELECT ` + wsCols + ` FROM workspace WHERE archived_at IS NULL`
	var args []any
	if projectID != "" {
		q += ` AND project_id=?`
		args = append(args, projectID)
	}
	q += ` ORDER BY project_id, kind!='main', created_at DESC, rowid DESC`
	return s.workspacesWithRepos(q, args...)
}

// workspacesWithRepos runs a query over wsCols and reads each workspace's
// repos after the rows are closed.
func (s *Store) workspacesWithRepos(q string, args ...any) ([]Workspace, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var out []Workspace
	for rows.Next() {
		w, err := scanWS(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Repos, err = s.workspaceRepos(out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// wrCols are the workspace_repo columns a workspace's repos are read with,
// in the order scanWorkspaceRepo scans them.
const wrCols = `repo_id,path,COALESCE(branch,''),COALESCE(base,''),is_worktree,COALESCE(pr_number,0),COALESCE(pr_url,''),COALESCE(pr_state,''),
	COALESCE(pr_checks,''),pr_mergeable,COALESCE(pr_since,0),created_branch,COALESCE(pr_branch,''),COALESCE(head,''),
	COALESCE((SELECT r.is_git FROM repo r WHERE r.id = workspace_repo.repo_id),0)`

func (s *Store) workspaceRepos(wsID string) ([]WorkspaceRepo, error) {
	rows, err := s.db.Query(`SELECT `+wrCols+` FROM workspace_repo WHERE workspace_id=? ORDER BY repo_id`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkspaceRepo
	for rows.Next() {
		r, err := scanWorkspaceRepo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// scanWorkspaceRepo reads one workspace_repo row in wrCols' order. lead
// holds the destinations of the columns a query selects before them: the
// board reads every workspace's repos in one query, so its rows carry the
// workspace id along.
func scanWorkspaceRepo(sc interface{ Scan(...any) error }, lead ...any) (WorkspaceRepo, error) {
	var r WorkspaceRepo
	var wt int
	var mergeable sql.NullBool
	dest := append(lead, &r.RepoID, &r.Path, &r.Branch, &r.Base, &wt, &r.PRNumber, &r.PRURL, &r.PRState, &r.PRChecks, &mergeable, &r.PRSince,
		&r.CreatedBranch, &r.PRBranch, &r.Head, &r.IsGit)
	if err := sc.Scan(dest...); err != nil {
		return r, err
	}
	r.IsWorktree = wt != 0
	r.IsGit = r.IsGit || r.IsWorktree
	if mergeable.Valid {
		r.PRMergeable = &mergeable.Bool
	}
	return r, nil
}

// SetRepoHead records the commit a workspace's worktree of repo had
// checked out when the workspace was archived (WorkspaceRepo.Head).
func (s *Store) SetRepoHead(wsID, repoID, head string) error {
	_, err := s.db.Exec(`UPDATE workspace_repo SET head=NULLIF(?,'') WHERE workspace_id=? AND repo_id=?`, head, wsID, repoID)
	return err
}

// SetRepoPR records the pull request of a workspace repo; pr_since moves
// when its number or state changes (another pull request starts with no
// checks known).
func (s *Store) SetRepoPR(wsID, repoID, branch string, number int, url, state string) error {
	_, err := s.db.Exec(`UPDATE workspace_repo SET
		pr_since = CASE WHEN COALESCE(pr_number,0) IS NOT ?1 OR COALESCE(pr_state,'') IS NOT ?3 THEN ?6 ELSE pr_since END,
		pr_opened_at = CASE WHEN COALESCE(pr_number,0) IS NOT ?1 THEN ?6 ELSE pr_opened_at END,
		pr_checks = CASE WHEN COALESCE(pr_number,0) IS NOT ?1 THEN NULL ELSE pr_checks END,
		pr_mergeable = CASE WHEN COALESCE(pr_number,0) IS NOT ?1 THEN NULL ELSE pr_mergeable END,
		pr_number=?1, pr_url=?2, pr_state=?3, pr_branch=NULLIF(?7,'') WHERE workspace_id=?4 AND repo_id=?5`,
		number, url, state, wsID, repoID, now(), branch)
	return err
}

// ---- sessions ----

type Session struct {
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Harness        string `json:"harness"`
	HarnessVersion string `json:"harness_version,omitempty"`
	AdapterVersion string `json:"adapter_version,omitempty"`
	Model          string `json:"model,omitempty"`
	ModelName      string `json:"model_name,omitempty"` // display name reported by the agent
	Mode           string `json:"mode,omitempty"`
	Effort         string `json:"effort,omitempty"` // as the agent reports it
	AuthMode       string `json:"auth_mode"`
	ACPSessionID   string `json:"acp_session_id,omitempty"`
	ResumeHint     string `json:"resume_hint,omitempty"`
	Driver         string `json:"driver"`
	State          string `json:"state"`
	StateSince     int64  `json:"state_since"`
	LastEventSeq   int64  `json:"last_event_seq"`
	LastSummary    string `json:"last_summary,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	// LastErrorMessage says LastError in a form clients translate, when
	// the error is sulky's own (msg.HarnessExited), or why a stopped
	// session ended (msg.EndedWithSystem).
	LastErrorMessage *msg.Message `json:"last_error_message,omitempty"`
	PID              int          `json:"pid,omitempty"`
	// ShimVersion is the sulky version of the session's shim ("" for a
	// shim older than the field); it differs from the daemon's after an
	// update, until the session is reclaimed.
	ShimVersion string `json:"shim_version,omitempty"`
	// RateLimitResetsAt is when the rate limit of a rate_limited session
	// ends (unix seconds; 0: not limited, or the agent gave no time).
	RateLimitResetsAt int64 `json:"rate_limit_resets_at,omitempty"`
	// PromptQueuedFor is when a prompt held back until the rate limit
	// resets will be sent (unix seconds; session.prompt with after_reset).
	PromptQueuedFor int64 `json:"prompt_queued_for,omitempty"`
	// PromptQueuedAfterTurn: a prompt waits for the running turn to end
	// (session.prompt with after_turn). PromptQueued is the text of the
	// held prompt, either kind. All three describe the first of
	// PromptsQueued.
	PromptQueuedAfterTurn bool   `json:"prompt_queued_after_turn,omitempty"`
	PromptQueued          string `json:"prompt_queued,omitempty"`
	// PromptsQueued are the held prompts in the order they go out: the
	// first when its turn ends or its limit resets, the next at the end
	// of the turn after.
	PromptsQueued []QueuedPrompt `json:"prompts_queued,omitempty"`
	// Plan is the agent's latest plan (ACP plan entries) as it last sent
	// it; a new plan replaces it, a new turn does not clear it.
	Plan []PlanEntry `json:"plan,omitempty"`
	// PlanMarkdown is the agent's latest markdown plan (Claude's plan
	// mode, Codex' plan review); a newer one replaces it, a checklist in a
	// later turn clears it.
	PlanMarkdown string `json:"plan_markdown,omitempty"`
	// LastPlan is the newest markdown plan the agent showed (plan_update,
	// the plan of a switch_mode approval, Antigravity's
	// implementation_plan.md); unlike PlanMarkdown no checklist, plan_removed
	// or turn end clears it, only a different plan replaces it.
	LastPlan *LastPlan `json:"last_plan,omitempty"`
	// TurnStartedAt is when the running turn began (unix ms; 0: none runs);
	// unlike StateSince it stays through approvals. TurnTools and TurnFiles
	// count the tool calls of the running or last turn and the files its
	// edits named.
	TurnStartedAt int64 `json:"turn_started_at,omitempty"`
	TurnTools     int   `json:"turn_tools,omitempty"`
	TurnFiles     int   `json:"turn_files,omitempty"`
	// As the agent reports them: tokens in the context window and its
	// size, the cost so far (also on a subscription, where it is not
	// billed per use) and the session's title.
	ContextUsed  int64   `json:"context_used,omitempty"`
	ContextSize  int64   `json:"context_size,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	CostCurrency string  `json:"cost_currency,omitempty"`
	Title        string  `json:"title,omitempty"`
	// CompactedAt is when the agent last compacted the context, as its own
	// report says (unix ms; 0: never seen).
	CompactedAt int64 `json:"compacted_at,omitempty"`
	ExitCode    *int  `json:"exit_code,omitempty"`
	CreatedAt   int64 `json:"created_at"`
	EndedAt     int64 `json:"ended_at,omitempty"`
	// NotifiedSince is the StateSince a notification was last sent for.
	NotifiedSince int64 `json:"notified_since,omitempty"`
	// FilesRead counts the files the agent read or edited in the session
	// (session.files_read lists them).
	FilesRead int `json:"files_read,omitempty"`
	// Stop is the stop the session is in (plan, ask, edits, auto; empty:
	// a mode outside the ring or a harness without stops).
	Stop string `json:"stop,omitempty"`
	// ForkedFrom is the session this one was forked from (session.fork).
	ForkedFrom string `json:"forked_from,omitempty"`
	// SharedWith are the refs of other workspaces with a live session that
	// work in the same folder (main and direct workspaces of a project):
	// their agents' edits show in this one's snapshots and diffs, and its
	// files cannot be rewound (session.fork with files) meanwhile.
	SharedWith []string `json:"shared_with,omitempty"`
	// Warnings are launch and handshake notes retained across reclaims.
	Warnings []string `json:"warnings,omitempty"`
}

const sessCols = `id,workspace_id,harness,COALESCE(harness_version,''),COALESCE(adapter_version,''),COALESCE(model,''),COALESCE(model_name,''),COALESCE(mode,''),COALESCE(effort,''),
	auth_mode,COALESCE(acp_session_id,''),COALESCE(resume_hint,''),driver,state,state_since,last_event_seq,COALESCE(last_summary,''),
	COALESCE(last_error,''),COALESCE(pid,0),COALESCE(shim_version,''),COALESCE(rate_limit_resets_at,0),COALESCE(context_used,0),COALESCE(context_size,0),COALESCE(cost,0),COALESCE(cost_currency,''),COALESCE(title,''),exit_code,created_at,COALESCE(ended_at,0),COALESCE(notified_since,0),
	COALESCE((SELECT json_group_array(json_object('id',q.id,'text',COALESCE(json_extract(q.params,'$.text'),''),
		'after',CASE WHEN q.after_turn THEN 'turn' ELSE 'reset' END,'attachments',COALESCE(json_array_length(q.params,'$.attachments'),0),
		'queued_at',q.created_at,'queued_for',CASE WHEN q.after_turn THEN 0 ELSE q.not_before END,'from',json_extract(q.params,'$.from')) ORDER BY q.position, q.created_at)
		FROM queued_prompt q WHERE q.session_id = session.id),'[]'),
	COALESCE(turn_started_at,0),COALESCE(turn_tools,0),COALESCE(turn_files,0),COALESCE(last_error_message,''),COALESCE(compacted_at,0),COALESCE(plan,''),
	(SELECT COUNT(DISTINCT f.path) FROM file_read f WHERE f.session_id = session.id),COALESCE(stop,''),COALESCE(forked_from,''),COALESCE(plan_markdown,''),
	` + sharedWithSession + `,COALESCE(warnings,'[]'),COALESCE(last_plan,'')`

func scanSession(sc interface{ Scan(...any) error }) (Session, error) {
	var x Session
	var exit sql.NullInt64
	var lastMsg, queued, plan, shared, warnings, lastPlan string
	err := sc.Scan(&x.ID, &x.WorkspaceID, &x.Harness, &x.HarnessVersion, &x.AdapterVersion, &x.Model, &x.ModelName, &x.Mode, &x.Effort,
		&x.AuthMode, &x.ACPSessionID, &x.ResumeHint, &x.Driver, &x.State, &x.StateSince, &x.LastEventSeq, &x.LastSummary,
		&x.LastError, &x.PID, &x.ShimVersion, &x.RateLimitResetsAt, &x.ContextUsed, &x.ContextSize, &x.Cost, &x.CostCurrency, &x.Title, &exit, &x.CreatedAt, &x.EndedAt, &x.NotifiedSince,
		&queued, &x.TurnStartedAt, &x.TurnTools, &x.TurnFiles, &lastMsg, &x.CompactedAt, &plan, &x.FilesRead, &x.Stop, &x.ForkedFrom, &x.PlanMarkdown, &shared, &warnings, &lastPlan)
	_ = json.Unmarshal([]byte(warnings), &x.Warnings)
	if lastPlan != "" {
		_ = json.Unmarshal([]byte(lastPlan), &x.LastPlan)
	}
	x.SharedWith = decodeRefs(shared)
	x.LastErrorMessage = decodeMessage(lastMsg)
	if queued != "" && queued != "[]" {
		_ = json.Unmarshal([]byte(queued), &x.PromptsQueued)
	}
	if len(x.PromptsQueued) > 0 {
		q := x.PromptsQueued[0]
		x.PromptQueued, x.PromptQueuedAfterTurn, x.PromptQueuedFor = q.Text, q.After == QueueAfterTurn, q.QueuedFor
	}
	if plan != "" {
		_ = json.Unmarshal([]byte(plan), &x.Plan)
	}
	if exit.Valid {
		c := int(exit.Int64)
		x.ExitCode = &c
	}
	return x, err
}

func (s *Store) CreateSession(x Session) error {
	if x.CreatedAt == 0 {
		x.CreatedAt = now()
	}
	if x.StateSince == 0 {
		x.StateSince = x.CreatedAt
	}
	_, err := s.db.Exec(`INSERT INTO session(id,workspace_id,harness,harness_version,adapter_version,model,mode,auth_mode,driver,state,state_since,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		x.ID, x.WorkspaceID, x.Harness, nullStr(x.HarnessVersion), nullStr(x.AdapterVersion), nullStr(x.Model), nullStr(x.Mode),
		x.AuthMode, x.Driver, x.State, x.StateSince, x.CreatedAt)
	return err
}

func (s *Store) Session(id string) (Session, error) {
	x, err := scanSession(s.db.QueryRow(`SELECT `+sessCols+` FROM session WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, fmt.Errorf("session %q: %w", id, ErrNotFound)
	}
	return x, err
}

// LatestSession returns the most recent session of a workspace.
func (s *Store) LatestSession(wsID string) (Session, error) {
	x, err := scanSession(s.db.QueryRow(`SELECT `+sessCols+` FROM session WHERE workspace_id=? ORDER BY created_at DESC, rowid DESC LIMIT 1`, wsID))
	if errors.Is(err, sql.ErrNoRows) {
		return x, fmt.Errorf("no session in workspace: %w", ErrNotFound)
	}
	return x, err
}

// LatestSessionOfHarness returns the most recent session of a harness, in
// any project.
func (s *Store) LatestSessionOfHarness(harness string) (Session, error) {
	x, err := scanSession(s.db.QueryRow(`SELECT `+sessCols+` FROM session WHERE harness=? ORDER BY created_at DESC, rowid DESC LIMIT 1`, harness))
	if errors.Is(err, sql.ErrNoRows) {
		return x, fmt.Errorf("no session of harness %s: %w", harness, ErrNotFound)
	}
	return x, err
}

// OpenSessions returns sessions without ended_at.
func (s *Store) OpenSessions() ([]Session, error) {
	return s.querySessions(`SELECT ` + sessCols + ` FROM session WHERE ended_at IS NULL ORDER BY created_at`)
}

func (s *Store) querySessions(q string, args ...any) ([]Session, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SessionInfo holds handshake results.
type SessionInfo struct {
	ACPSessionID   string
	AdapterVersion string
	HarnessVersion string
	ResumeHint     string
	PID            int
	ShimVersion    string
}

func (s *Store) SetSessionInfo(id string, info SessionInfo) error {
	_, err := s.db.Exec(`UPDATE session SET
		acp_session_id=COALESCE(NULLIF(?,''),acp_session_id),
		adapter_version=COALESCE(NULLIF(?,''),adapter_version),
		harness_version=COALESCE(NULLIF(?,''),harness_version),
		resume_hint=COALESCE(NULLIF(?,''),resume_hint),
		pid=COALESCE(NULLIF(?,0),pid),
		shim_version=COALESCE(NULLIF(?,''),shim_version) WHERE id=?`,
		info.ACPSessionID, info.AdapterVersion, info.HarnessVersion, info.ResumeHint, info.PID, info.ShimVersion, id)
	return err
}

// SetNotified records that a notification was sent for the session's
// state entry since.
func (s *Store) SetNotified(id string, since int64) error {
	_, err := s.db.Exec(`UPDATE session SET notified_since=? WHERE id=?`, since, id)
	return err
}

// SetSessionOptions records model, its display name, mode and effort as
// the agent last reported them; empty values leave a column as it is.
func (s *Store) SetSessionOptions(id, model, modelName, mode, effort string) error {
	_, err := s.db.Exec(`UPDATE session SET model=COALESCE(NULLIF(?,''),model), model_name=COALESCE(NULLIF(?,''),model_name),
		mode=COALESCE(NULLIF(?,''),mode), effort=COALESCE(NULLIF(?,''),effort) WHERE id=?`, model, modelName, mode, effort, id)
	return err
}

// WorkspaceSessions returns all sessions of a workspace, oldest first.
func (s *Store) WorkspaceSessions(wsID string) ([]Session, error) {
	return s.querySessions(`SELECT `+sessCols+` FROM session WHERE workspace_id=? ORDER BY created_at`, wsID)
}

// SessionsBefore lists a workspace's sessions, the newest first: those
// created before before (unix ms; 0: all), at most limit (0: all).
func (s *Store) SessionsBefore(wsID string, before int64, limit int) ([]Session, error) {
	q := `SELECT ` + sessCols + ` FROM session WHERE workspace_id=?`
	args := []any{wsID}
	if before > 0 {
		q += ` AND created_at < ?`
		args = append(args, before)
	}
	q += ` ORDER BY created_at DESC, rowid DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	out, err := s.querySessions(q, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return out, err
}

// SessionProgress is the folded state written after each event.
type SessionProgress struct {
	State        string
	StateSince   int64
	LastEventSeq int64
	LastSummary  string
	LastError    string
	// LastErrorMessage: see Session.
	LastErrorMessage *msg.Message
	ExitCode         *int
	Ended            bool
	PID              int
	// RateLimitResetsAt, context, cost and title: see Session.
	RateLimitResetsAt        int64
	ContextUsed, ContextSize int64
	Cost                     float64
	CostCurrency, Title      string
	CompactedAt              int64
	// The running or last turn: see Session.
	TurnStartedAt        int64
	TurnTools, TurnFiles int
	// Plan, PlanMarkdown and LastPlan: see Session.
	Plan         []PlanEntry
	PlanMarkdown string
	LastPlan     *LastPlan
	Warnings     []string
}

// Event is one index row.
type Event struct {
	SessionID string `json:"session_id"`
	Seq       int64  `json:"seq"`
	TS        int64  `json:"ts"`
	Direction string `json:"direction"`
	Method    string `json:"method,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Summary   string `json:"summary,omitempty"`
}

// Approval is a permission request.
type Approval struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	RequestSeq  int64  `json:"request_seq"`
	RPCID       string `json:"rpc_id"`
	RequestedAt int64  `json:"requested_at"`
	ToolKind    string `json:"tool_kind,omitempty"`
	Title       string `json:"title,omitempty"`
	Detail      string `json:"detail,omitempty"`
	// MCP is "server.tool" when the request is for an MCP tool call; Detail
	// then holds only its arguments. ToolKind and Title stay the harness's.
	MCP      string `json:"mcp,omitempty"`
	Options  string `json:"options,omitempty"`
	Decision string `json:"decision,omitempty"`
	OptionID string `json:"option_id,omitempty"` // the option chosen, when sulky answered
	// Subagent is the task of the subagent that asks (empty: the agent
	// itself); the approval is the same either way.
	Subagent  string `json:"subagent,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
	DecidedAt int64  `json:"decided_at,omitempty"`
	// Rule is the index of the policy rule that decided (decided_by
	// policy) or, an ask rule, sent it to the person, at the time; RuleHash
	// identifies its text (config.Policy.Hash).
	Rule     *int   `json:"rule,omitempty"`
	RuleHash string `json:"rule_hash,omitempty"`
	// Question is the form of a question (tool_kind "question"), Answer
	// the answer given, in words.
	Question *acp.Question `json:"question,omitempty"`
	Answer   string        `json:"answer,omitempty"`
	// AnswerContent is the answer as sent (JSON by field id), for a
	// daemon that has to send it again after a restart.
	AnswerContent string `json:"-"`
}

// Apply writes a batch of folded results atomically: index rows, new
// approvals, closed approvals and the session progress.
type Apply struct {
	SessionID string
	Events    []Event
	Opened    []Approval
	// Closed approval ids with the decision observed in the log (e.g. the
	// daemon answered before crashing). Only open approvals are updated.
	Closed map[string]string
	// Answers: the answers in words of the questions among Closed.
	Answers  map[string]string
	Progress *SessionProgress
	// PlanWindows the agent reported (subscription limits).
	PlanWindows []PlanWindow
	// FilesSeen: files completed read and edit tool calls named.
	FilesSeen []FileSeen
}

func (s *Store) Apply(a Apply) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := setPlanWindows(tx, a.SessionID, a.PlanWindows); err != nil {
		return err
	}
	for _, f := range a.FilesSeen {
		// A log folded again fills in the subagent of rows written before
		// the column; the hash columns stay.
		if _, err := tx.Exec(`INSERT INTO file_read(session_id,seq,path,kind,ts,subagent,shell) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(session_id,seq,path) DO UPDATE SET subagent=excluded.subagent WHERE subagent<>excluded.subagent`,
			a.SessionID, f.Seq, f.Path, f.Kind, f.TS, f.Subagent, f.Shell); err != nil {
			return err
		}
	}
	if len(a.Events) > 0 {
		// One statement for the batch: preparing it per row costs more
		// than the insert.
		ins, err := tx.Prepare(`INSERT OR IGNORE INTO event(session_id,seq,ts,direction,method,kind,summary) VALUES(?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer ins.Close()
		for _, e := range a.Events {
			if _, err := ins.Exec(a.SessionID, e.Seq, e.TS, e.Direction, nullStr(e.Method), nullStr(e.Kind), nullStr(e.Summary)); err != nil {
				return err
			}
		}
	}
	for _, ap := range a.Opened {
		// A log folded again brings the detail a newer fold gives (a
		// plan's heading instead of its request's JSON); the rest of the
		// row, the decision above all, stays.
		if _, err := tx.Exec(`INSERT INTO approval(id,session_id,request_seq,rpc_id,requested_at,tool_kind,title,detail,options,subagent,mcp,question) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET detail=excluded.detail WHERE detail IS NOT excluded.detail`,
			ap.ID, a.SessionID, ap.RequestSeq, ap.RPCID, ap.RequestedAt, nullStr(ap.ToolKind), nullStr(ap.Title), nullStr(ap.Detail), nullStr(ap.Options), nullStr(ap.Subagent), nullStr(ap.MCP), encodeQuestion(ap.Question)); err != nil {
			return err
		}
	}
	for id, decision := range a.Closed {
		if _, err := tx.Exec(`UPDATE approval SET decision=?, decided_by=COALESCE(decided_by,'user'), decided_at=? WHERE id=? AND decision IS NULL`,
			decision, now(), id); err != nil {
			return err
		}
	}
	for id, answer := range a.Answers {
		if _, err := tx.Exec(`UPDATE approval SET answer=? WHERE id=? AND answer IS NULL`, answer, id); err != nil {
			return err
		}
	}
	if p := a.Progress; p != nil {
		var exit any
		if p.ExitCode != nil {
			exit = *p.ExitCode
		}
		var warnings any
		if len(p.Warnings) > 0 {
			b, _ := json.Marshal(p.Warnings)
			warnings = string(b)
		}
		// A cost the agent reported counts whatever its amount (a currency
		// says it was reported): 0 is what an own provider costs, not "not
		// reported".
		// The folded progress is authoritative (a reclaimed session becomes
		// un-ended again). A finished handoff shows as "external".
		if _, err := tx.Exec(`UPDATE session SET
			state = CASE WHEN driver='external' AND ?1 THEN 'external' ELSE ?2 END,
			state_since=?3, last_event_seq=MAX(last_event_seq,?4), last_summary=?5, last_error=?6,
			exit_code=?7, ended_at = CASE WHEN ?1 THEN COALESCE(ended_at, ?8) ELSE NULL END,
			pid=COALESCE(NULLIF(?9,0),pid), rate_limit_resets_at=NULLIF(?11,0),
			context_used=COALESCE(NULLIF(?12,0),context_used), context_size=COALESCE(NULLIF(?13,0),context_size),
			cost=CASE WHEN ?14<>0 OR ?15 IS NOT NULL THEN ?14 ELSE cost END, cost_currency=COALESCE(?15,cost_currency), title=COALESCE(?16,title),
			turn_started_at=NULLIF(?17,0), turn_tools=?18, turn_files=?19, last_error_message=?20,
			compacted_at=COALESCE(NULLIF(?21,0),compacted_at), plan=?22, plan_markdown=?23, warnings=COALESCE(?24,warnings), last_plan=COALESCE(?25,last_plan) WHERE id=?10`,
			p.Ended, p.State, p.StateSince, p.LastEventSeq, nullStr(p.LastSummary), nullStr(p.LastError), exit, now(), p.PID, a.SessionID, p.RateLimitResetsAt,
			p.ContextUsed, p.ContextSize, p.Cost, nullStr(p.CostCurrency), nullStr(p.Title), p.TurnStartedAt, p.TurnTools, p.TurnFiles, encodeMessage(p.LastErrorMessage), p.CompactedAt,
			encodePlan(p.Plan), nullStr(p.PlanMarkdown), warnings, encodeLastPlan(p.LastPlan)); err != nil {
			return err
		}
		if p.Title != "" {
			if _, err := tx.Exec(followTitle, p.Title, a.SessionID); err != nil {
				return err
			}
		}
		// Only a rate-limited session can need a reset time; this runs
		// for every event of a live session.
		if p.State == "rate_limited" {
			if _, err := fillLimitResets(tx, "id=?2", a.SessionID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Events returns index rows with seq > after.
func (s *Store) Events(sessionID string, after int64, limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := s.db.Query(`SELECT session_id,seq,ts,direction,COALESCE(method,''),COALESCE(kind,''),COALESCE(summary,'')
		FROM event WHERE session_id=? AND seq>? ORDER BY seq LIMIT ?`, sessionID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.SessionID, &e.Seq, &e.TS, &e.Direction, &e.Method, &e.Kind, &e.Summary); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const apCols = `id,session_id,request_seq,rpc_id,requested_at,COALESCE(tool_kind,''),COALESCE(title,''),COALESCE(detail,''),COALESCE(options,''),
	COALESCE(decision,''),COALESCE(option_id,''),COALESCE(subagent,''),COALESCE(mcp,''),COALESCE(decided_by,''),COALESCE(decided_at,0),rule,COALESCE(rule_hash,''),
	COALESCE(question,''),COALESCE(answer,''),COALESCE(answer_content,'')`

func scanApproval(sc interface{ Scan(...any) error }) (Approval, error) {
	var a Approval
	var rule sql.NullInt64
	var question string
	err := sc.Scan(&a.ID, &a.SessionID, &a.RequestSeq, &a.RPCID, &a.RequestedAt, &a.ToolKind, &a.Title, &a.Detail, &a.Options,
		&a.Decision, &a.OptionID, &a.Subagent, &a.MCP, &a.DecidedBy, &a.DecidedAt, &rule, &a.RuleHash, &question, &a.Answer, &a.AnswerContent)
	if rule.Valid {
		r := int(rule.Int64)
		a.Rule = &r
	}
	if question != "" {
		var q acp.Question
		if json.Unmarshal([]byte(question), &q) == nil {
			a.Question = &q
		}
	}
	return a, err
}

func encodeQuestion(q *acp.Question) any {
	if q == nil {
		return nil
	}
	b, _ := json.Marshal(q)
	return string(b)
}

func (s *Store) Approval(id string) (Approval, error) {
	a, err := scanApproval(s.db.QueryRow(`SELECT `+apCols+` FROM approval WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, fmt.Errorf("approval %q: %w", id, ErrNotFound)
	}
	return a, err
}

// Approvals lists approvals; openOnly restricts to undecided ones.
func (s *Store) Approvals(openOnly bool, sessionID string) ([]Approval, error) {
	q := `SELECT ` + apCols + ` FROM approval WHERE 1=1`
	var args []any
	if openOnly {
		q += ` AND decision IS NULL`
	}
	if sessionID != "" {
		q += ` AND session_id=?`
		args = append(args, sessionID)
	}
	q += ` ORDER BY requested_at`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DecidedRule is the policy rule behind a decision.
type DecidedRule struct {
	Index int
	Hash  string
}

// DecideApproval records a decision on an open approval; rule names the
// policy rule that made it (nil: a person, keeping an ask rule noted by
// NoteApprovalRule).
func (s *Store) DecideApproval(id, decision, optionID, by string, rule *DecidedRule) error {
	var idx, hash any
	if rule != nil {
		idx, hash = rule.Index, rule.Hash
	}
	res, err := s.db.Exec(`UPDATE approval SET decision=?, option_id=NULLIF(?,''), decided_by=?, decided_at=?, rule=COALESCE(?,rule), rule_hash=COALESCE(?,rule_hash) WHERE id=? AND decision IS NULL`,
		decision, optionID, by, now(), idx, hash, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("approval %q is not open", id)
	}
	return nil
}

// AnswerQuestion records the person's answer to an open question: the
// decision (answered, declined), the answer in words and as sent.
func (s *Store) AnswerQuestion(id, decision, answer, content, by string) error {
	res, err := s.db.Exec(`UPDATE approval SET decision=?, answer=NULLIF(?,''), answer_content=NULLIF(?,''), decided_by=?, decided_at=? WHERE id=? AND decision IS NULL`,
		decision, answer, content, by, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("approval %q is not open", id)
	}
	return nil
}

// SetDriver switches between "sulky" and "external" (handoff).
func (s *Store) SetDriver(id, driver string) error {
	_, err := s.db.Exec(`UPDATE session SET driver=? WHERE id=?`, driver, id)
	return err
}

// SetState overrides the state of an ended session (e.g. dismissing an error).
func (s *Store) SetState(id, state string) error {
	_, err := s.db.Exec(`UPDATE session SET state=?, state_since=? WHERE id=?`, state, now(), id)
	return err
}

// EndedErrorsBetween returns the ended sessions in error whose state began
// between from and to (unix ms): for a harness that exited while the
// daemon watched, the moment it exited.
func (s *Store) EndedErrorsBetween(from, to int64) ([]Session, error) {
	return s.querySessions(`SELECT `+sessCols+` FROM session WHERE ended_at IS NOT NULL AND state='error' AND state_since BETWEEN ? AND ? ORDER BY created_at`, from, to)
}

// SetEndedWithSystem turns an ended session in error into a stopped one
// that the system took down (msg.EndedWithSystem); ended_at stays. It
// reports whether the session was still such a one.
func (s *Store) SetEndedWithSystem(id string, since int64, lastError string, m *msg.Message) (bool, error) {
	res, err := s.db.Exec(`UPDATE session SET state='stopped', state_since=?, last_error=?, last_error_message=? WHERE id=? AND state='error' AND ended_at IS NOT NULL`,
		since, nullStr(lastError), encodeMessage(m), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ReopenSession prepares an ended session for a new harness process.
func (s *Store) ReopenSession(id string) error {
	_, err := s.db.Exec(`UPDATE session SET driver='sulky', state='starting', state_since=?, ended_at=NULL, exit_code=NULL, last_error=NULL WHERE id=?`, now(), id)
	return err
}

// NoteApprovalRule records the ask rule that sent an open approval to the
// person.
func (s *Store) NoteApprovalRule(id string, rule DecidedRule) error {
	_, err := s.db.Exec(`UPDATE approval SET rule=?, rule_hash=? WHERE id=? AND decision IS NULL`, rule.Index, rule.Hash, id)
	return err
}

// RuleHits counts the approvals of a project's sessions decided (or, by an
// ask rule, sent to the person) by each policy rule, by hash, since since
// (unix ms).
func (s *Store) RuleHits(projectID string, since int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT a.rule_hash, COUNT(*) FROM approval a
		JOIN session s ON s.id = a.session_id JOIN workspace w ON w.id = s.workspace_id
		WHERE w.project_id=? AND a.rule_hash IS NOT NULL AND COALESCE(a.decided_at, a.requested_at)>=? GROUP BY a.rule_hash`, projectID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var h string
		var n int
		if err := rows.Scan(&h, &n); err != nil {
			return nil, err
		}
		out[h] = n
	}
	return out, rows.Err()
}

// ReopenApproval undoes a decision whose delivery to the agent failed.
func (s *Store) ReopenApproval(id string) error {
	_, err := s.db.Exec(`UPDATE approval SET decision=NULL, option_id=NULL, decided_by=NULL, decided_at=NULL, rule=NULL, rule_hash=NULL, answer=NULL, answer_content=NULL WHERE id=?`, id)
	return err
}

// ---- board ----

// BoardRow is one workspace with its latest session.
type BoardRow struct {
	Project   Project    `json:"project"`
	Workspace Workspace  `json:"workspace"`
	Session   *Session   `json:"session,omitempty"`
	Approvals []Approval `json:"approvals,omitempty"`
	// Proposal is a pull request an agent proposed for the workspace.
	Proposal *PRProposal `json:"proposal,omitempty"`
}

// Board returns all active workspaces with their latest session.
//
// Every part is one set-based query — the projects, the pull request
// proposals, all active workspaces, their repos, the latest session of
// each workspace and the open approvals — joined here by id. The store
// holds a single connection (Open sets SetMaxOpenConns(1)), so reading a
// project's workspaces or a workspace's session on its own would cost a
// round trip each, and the board is read by status, inbox.list, the digest
// and the hold sweep.
func (s *Store) Board() ([]BoardRow, error) {
	projects, err := s.Projects()
	if err != nil {
		return nil, err
	}
	proposals, err := s.PRProposals()
	if err != nil {
		return nil, err
	}
	byProject, err := s.boardWorkspaces()
	if err != nil {
		return nil, err
	}
	latest, err := s.boardLatestSessions()
	if err != nil {
		return nil, err
	}
	open, err := s.boardOpenApprovals()
	if err != nil {
		return nil, err
	}
	var out []BoardRow
	for _, p := range projects {
		for _, w := range byProject[p.ID] {
			row := BoardRow{Project: p, Workspace: w}
			if x, ok := proposals[w.ID]; ok {
				row.Proposal = &x
			}
			if x, ok := latest[w.ID]; ok {
				row.Session = &x
				row.Approvals = open[x.ID]
			}
			out = append(out, row)
		}
	}
	return out, nil
}

// boardWorkspaces lists the active workspaces of every project, each with
// its repos, grouped by project in the order Workspaces gives them.
func (s *Store) boardWorkspaces() (map[string][]Workspace, error) {
	rows, err := s.db.Query(`SELECT ` + wsCols + ` FROM workspace WHERE archived_at IS NULL
		ORDER BY project_id, kind!='main', created_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	var all []Workspace
	for rows.Next() {
		w, err := scanWS(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The repos follow the closed rows: one connection serves one query at
	// a time.
	repos, err := s.boardRepos()
	if err != nil {
		return nil, err
	}
	for i := range all {
		all[i].Repos = repos[all[i].ID]
	}
	out := map[string][]Workspace{}
	for _, w := range all {
		out[w.ProjectID] = append(out[w.ProjectID], w)
	}
	return out, nil
}

// boardRepos reads every active workspace's repos in one query, by
// workspace and in the order workspaceRepos gives them.
func (s *Store) boardRepos() (map[string][]WorkspaceRepo, error) {
	rows, err := s.db.Query(`SELECT workspace_id, ` + wrCols + ` FROM workspace_repo
		WHERE workspace_id IN (SELECT id FROM workspace WHERE archived_at IS NULL) ORDER BY workspace_id, repo_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]WorkspaceRepo{}
	for rows.Next() {
		var wsID string
		r, err := scanWorkspaceRepo(rows, &wsID)
		if err != nil {
			return nil, err
		}
		out[wsID] = append(out[wsID], r)
	}
	return out, rows.Err()
}

// boardLatestSessions returns the newest session of every active workspace
// that has one, by workspace: the one LatestSession gives for it. The
// archived workspaces stay out: their sessions cost the same row read and
// reach no board row.
func (s *Store) boardLatestSessions() (map[string]Session, error) {
	rows, err := s.db.Query(`SELECT ` + sessCols + ` FROM session WHERE rowid IN (
		SELECT rowid FROM (SELECT rowid, ROW_NUMBER() OVER (PARTITION BY workspace_id ORDER BY created_at DESC, rowid DESC) AS rn
			FROM session WHERE workspace_id IN (SELECT id FROM workspace WHERE archived_at IS NULL)) WHERE rn=1)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out[x.WorkspaceID] = x
	}
	return out, rows.Err()
}

// boardOpenApprovals returns the undecided approvals by session, oldest
// first as Approvals(true, …) lists them.
func (s *Store) boardOpenApprovals() (map[string][]Approval, error) {
	rows, err := s.db.Query(`SELECT ` + apCols + ` FROM approval WHERE decision IS NULL ORDER BY requested_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Approval{}
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out[a.SessionID] = append(out[a.SessionID], a)
	}
	return out, rows.Err()
}

// ---- helpers ----

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func anys(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// UsageRow sums the sessions of one harness and billing mode.
type UsageRow struct {
	Harness  string `json:"harness"`
	AuthMode string `json:"auth_mode"`          // subscription | api_key | provider
	Currency string `json:"currency,omitempty"` // of the reported costs; empty: none reported
	Sessions int    `json:"sessions"`
	// Costed is how many of them reported a cost. sulky never estimates
	// one. A subscription session may report one too (what the use would
	// cost), which is not billed per use.
	Costed int     `json:"costed"`
	Cost   float64 `json:"cost"`
	// Tokens of the turns that ended since since (also of sessions started
	// before), as the prompts' answers reported them.
	Turns            int   `json:"turns"`
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	// ThoughtTokens: see TurnTokens; part of OutputTokens, not an addition.
	ThoughtTokens int64 `json:"thought_tokens"`
	// Speed and context of the same turns, see TurnSpeed.
	TurnSpeed
}

// Usage sums the reported cost of a project's sessions of acct started
// since since (unix ms; 0: all); projectID "" sums every project's. A
// session counts whole, also the part of it after since.
func (s *Store) Usage(projectID string, since int64, acct UsageAccount) ([]UsageRow, error) {
	rows, err := s.db.Query(`SELECT s.harness, s.auth_mode, COALESCE(MAX(s.cost_currency),''), COUNT(*), COUNT(s.cost), COALESCE(SUM(s.cost),0)
		FROM session s JOIN workspace w ON w.id = s.workspace_id
		WHERE `+inProject+` AND `+ofAccount+` AND s.created_at>=?2 GROUP BY 1,2 ORDER BY 1,2`, projectID, since, acct.Harness, acct.AuthMode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageRow{}
	for rows.Next() {
		var u UsageRow
		if err := rows.Scan(&u.Harness, &u.AuthMode, &u.Currency, &u.Sessions, &u.Costed, &u.Cost); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	trows, err := s.db.Query(`SELECT s.harness, s.auth_mode, `+turnTokenSums+`, `+turnSpeedSums+`
		`+projectTurns+` GROUP BY 1,2 ORDER BY 1,2`, projectID, since, acct.Harness, acct.AuthMode)
	if err != nil {
		return nil, err
	}
	defer trows.Close()
	for trows.Next() {
		var t UsageRow
		if err := trows.Scan(&t.Harness, &t.AuthMode, &t.Turns, &t.InputTokens, &t.OutputTokens, &t.CacheReadTokens, &t.CacheWriteTokens, &t.ThoughtTokens,
			&t.GenTokens, &t.GenMS, &t.ContextPeak, &t.ContextSize); err != nil {
			return nil, err
		}
		if t.ContextPeak == 0 {
			t.ContextSize = 0
		}
		i := slices.IndexFunc(out, func(u UsageRow) bool { return u.Harness == t.Harness && u.AuthMode == t.AuthMode })
		if i < 0 { // turns of sessions started before since
			out = append(out, t)
			continue
		}
		out[i].Turns, out[i].InputTokens, out[i].OutputTokens, out[i].CacheReadTokens, out[i].CacheWriteTokens, out[i].ThoughtTokens = t.Turns, t.InputTokens, t.OutputTokens, t.CacheReadTokens, t.CacheWriteTokens, t.ThoughtTokens
		out[i].TurnSpeed = t.TurnSpeed
	}
	return out, trows.Err()
}

// QueuedPrompt is a held prompt as clients see it (Session.PromptsQueued).
type QueuedPrompt struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// After is what it waits for: the end of the running turn (turn) or
	// of the rate limit (reset).
	After       string `json:"after"`
	Attachments int    `json:"attachments,omitempty"` // how many go with it
	QueuedAt    int64  `json:"queued_at"`             // unix ms
	// QueuedFor: when a prompt held until the limit resets goes out
	// (unix seconds); 0 for one held until the turn ends.
	QueuedFor int64 `json:"queued_for,omitempty"`
	// From is the agent that sent it (session.prompt from; nil: the
	// person), as the transcript will name it once it went out.
	From *PromptFrom `json:"from,omitempty"`
}

// PromptFrom names the agent that sent a held prompt: its session, its
// workspace (project/name) and that workspace's title when it was sent.
// It has the shape of attention.EntryFrom, which the store does not
// import.
type PromptFrom struct {
	Session   string `json:"session"`
	Workspace string `json:"workspace"`
	Title     string `json:"title,omitempty"`
}

// QueuedPrompt.After values.
const (
	QueueAfterTurn  = "turn"
	QueueAfterReset = "reset"
)

// PlanEntry is one step of the agent's plan, as ACP's plan update names
// it: priority high | medium | low, status pending | in_progress |
// completed.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status,omitempty"`
}

func encodePlan(p []PlanEntry) any {
	if len(p) == 0 {
		return nil
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil
	}
	return string(b)
}

// LastPlan is the newest markdown plan of a session (Session.LastPlan).
type LastPlan struct {
	// Markdown is the plan text.
	Markdown string `json:"markdown"`
	// Path is the file the harness wrote it to, when the log names one.
	Path string `json:"path,omitempty"`
	// At is when it last changed (unix ms); Turn the start_seq of the turn
	// it came in (Turn.StartSeq).
	At   int64 `json:"at"`
	Turn int64 `json:"turn,omitempty"`
	// Decided is the answer to the approval request that carried it; nil
	// while it waits or when the harness asks nothing.
	Decided *PlanDecision `json:"decided,omitempty"`
}

// PlanDecision answers a plan's approval request: the chosen option's kind
// (allow_once, allow_always, reject_once, ...; "cancelled" when none was
// chosen), its name as the harness words it, and when (unix ms).
type PlanDecision struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	At   int64  `json:"at"`
}

// encodeLastPlan is nil for none, which leaves the column as it is: a plan
// is never taken back.
func encodeLastPlan(p *LastPlan) any {
	if p == nil {
		return nil
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil
	}
	return string(b)
}

// HeldPrompt is a prompt held back for a session: until not_before (unix
// seconds) or, AfterTurn, until the running turn ends (NotBefore is then
// when it was held). A session's held prompts go out in Position order.
type HeldPrompt struct {
	ID        string
	SessionID string
	Position  int64
	Params    []byte // JSON, as the API stored it
	NotBefore int64
	CreatedAt int64
	AfterTurn bool
}

// ErrQueueFull refuses a held prompt over the limit per session.
var ErrQueueFull = errors.New("the session holds the most prompts it can")

const heldCols = `id, session_id, position, params, not_before, created_at, after_turn`

func scanHeld(rows *sql.Rows) ([]HeldPrompt, error) {
	defer rows.Close()
	var out []HeldPrompt
	for rows.Next() {
		var q HeldPrompt
		var p string
		if err := rows.Scan(&q.ID, &q.SessionID, &q.Position, &p, &q.NotBefore, &q.CreatedAt, &q.AfterTurn); err != nil {
			return nil, err
		}
		q.Params = []byte(p)
		out = append(out, q)
	}
	return out, rows.Err()
}

// HoldPrompt appends a prompt (q.ID set by the caller) to the end of a
// session's held prompts; at most max per session.
func (s *Store) HoldPrompt(q HeldPrompt, max int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	var last int64
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(position),0) FROM queued_prompt WHERE session_id=?`, q.SessionID).Scan(&n, &last); err != nil {
		return err
	}
	if max > 0 && n >= max {
		return ErrQueueFull
	}
	if _, err := tx.Exec(`INSERT INTO queued_prompt(`+heldCols+`) VALUES(?,?,?,?,?,?,?)`,
		q.ID, q.SessionID, last+1, string(q.Params), q.NotBefore, now(), q.AfterTurn); err != nil {
		return err
	}
	return tx.Commit()
}

// HoldNotice holds one of sulky's own messages to a session (q.Params
// carries "notice": true): when the session holds one already, text is
// appended to it, so the messages go out in one prompt and the agent
// does not spend a turn on each; else q goes to the end like HoldPrompt.
// True if it was appended.
func (s *Store) HoldNotice(q HeldPrompt, text string, max int) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRow(`SELECT id FROM queued_prompt WHERE session_id=? AND json_extract(params,'$.notice')=1 ORDER BY position, created_at LIMIT 1`, q.SessionID).Scan(&id)
	switch {
	case err == nil:
		if _, err := tx.Exec(`UPDATE queued_prompt SET params=json_set(params,'$.text',json_extract(params,'$.text')||?) WHERE id=?`, "\n\n"+text, id); err != nil {
			return false, err
		}
		return true, tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}
	var n int
	var last int64
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(position),0) FROM queued_prompt WHERE session_id=?`, q.SessionID).Scan(&n, &last); err != nil {
		return false, err
	}
	if max > 0 && n >= max {
		return false, ErrQueueFull
	}
	if _, err := tx.Exec(`INSERT INTO queued_prompt(`+heldCols+`) VALUES(?,?,?,?,?,?,?)`,
		q.ID, q.SessionID, last+1, string(q.Params), q.NotBefore, now(), q.AfterTurn); err != nil {
		return false, err
	}
	return false, tx.Commit()
}

// PutBackPrompt puts a taken prompt back in its place for notBefore,
// unless it is there already.
func (s *Store) PutBackPrompt(q HeldPrompt, notBefore int64) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO queued_prompt(`+heldCols+`) VALUES(?,?,?,?,?,?,?)`,
		q.ID, q.SessionID, q.Position, string(q.Params), notBefore, q.CreatedAt, q.AfterTurn)
	return err
}

// ReleaseHeldPrompts lets a session's held prompts go as soon as the
// turn before them ends (after_turn), no longer at a time.
func (s *Store) ReleaseHeldPrompts(sessionID string, notBefore int64) error {
	_, err := s.db.Exec(`UPDATE queued_prompt SET not_before=?, after_turn=1 WHERE session_id=?`, notBefore, sessionID)
	return err
}

// RescheduleHeldPrompt moves a held prompt to notBefore; it then waits
// for that time, not for a turn's end.
func (s *Store) RescheduleHeldPrompt(id string, notBefore int64) error {
	_, err := s.db.Exec(`UPDATE queued_prompt SET not_before=?, after_turn=0 WHERE id=?`, notBefore, id)
	return err
}

// HeldPrompts lists every held prompt, by session and then in the order
// they go out.
func (s *Store) HeldPrompts() ([]HeldPrompt, error) {
	rows, err := s.db.Query(`SELECT ` + heldCols + ` FROM queued_prompt ORDER BY session_id, position, created_at`)
	if err != nil {
		return nil, err
	}
	return scanHeld(rows)
}

// SessionHeldPrompts lists a session's held prompts in the order they go
// out.
func (s *Store) SessionHeldPrompts(sessionID string) ([]HeldPrompt, error) {
	rows, err := s.db.Query(`SELECT `+heldCols+` FROM queued_prompt WHERE session_id=? ORDER BY position, created_at`, sessionID)
	if err != nil {
		return nil, err
	}
	return scanHeld(rows)
}

// TakeHeldPrompt removes a held prompt, false if it is gone.
func (s *Store) TakeHeldPrompt(id string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM queued_prompt WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DropHeldPrompt removes one of a session's held prompts, the first if id
// is empty; false if there is no such prompt.
func (s *Store) DropHeldPrompt(sessionID, id string) (bool, error) {
	q := `DELETE FROM queued_prompt WHERE session_id=?1 AND id=?2`
	if id == "" {
		q = `DELETE FROM queued_prompt WHERE id=(SELECT id FROM queued_prompt WHERE session_id=?1 ORDER BY position, created_at LIMIT 1)`
	}
	res, err := s.db.Exec(q, sessionID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DropHeldPrompts removes all of a session's held prompts and says how
// many there were.
func (s *Store) DropHeldPrompts(sessionID string) (int, error) {
	res, err := s.db.Exec(`DELETE FROM queued_prompt WHERE session_id=?`, sessionID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// EditHeldPrompt changes a held prompt in place: text, if not nil,
// replaces its text; move puts it before the prompt before (at the end
// when before is empty). ErrNotFound if either prompt is not the
// session's.
func (s *Store) EditHeldPrompt(sessionID, id string, text *string, move bool, before string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM queued_prompt WHERE session_id=? ORDER BY position, created_at`, sessionID)
	if err != nil {
		return err
	}
	var order []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			rows.Close()
			return err
		}
		order = append(order, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if !slices.Contains(order, id) || (move && before != "" && !slices.Contains(order, before)) {
		return ErrNotFound
	}
	if text != nil {
		// New words are the person's, also in a prompt an agent or sulky
		// sent: no later notice is appended to them.
		if _, err := tx.Exec(`UPDATE queued_prompt SET params=json_remove(json_set(params,'$.text',?),'$.from','$.notice') WHERE id=?`, *text, id); err != nil {
			return err
		}
	}
	if move && before != id {
		order = slices.DeleteFunc(order, func(x string) bool { return x == id })
		at := len(order)
		if before != "" {
			at = slices.Index(order, before)
		}
		order = slices.Insert(order, at, id)
		for i, x := range order {
			if _, err := tx.Exec(`UPDATE queued_prompt SET position=? WHERE id=?`, i+1, x); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
