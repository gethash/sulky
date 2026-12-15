package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// GitLab implements Forge for one GitLab instance with the REST API v4
// (no glab CLI needed). Pull requests are merge requests; their number is
// the iid, the number within the project.
type GitLab struct {
	Host   string // remote host, e.g. gitlab.com
	APIURL string // e.g. https://gitlab.com/api/v4
	Token  func() (string, error)
	Client *http.Client
}

func (g *GitLab) Name() string { return "gitlab" }

func (g *GitLab) Handles(host string) bool { return strings.EqualFold(g.Host, host) }

// Ref names a merge request the way GitLab links it in text.
func (g *GitLab) Ref(r Repo, number int) string { return fmt.Sprintf("%s!%d", r, number) }

func (g *GitLab) api() rest {
	return rest{name: "gitlab", base: g.APIURL, token: g.Token, client: g.Client, auth: func(h http.Header, tok string) {
		h.Set("Authorization", "Bearer "+tok) // personal, group, project and OAuth tokens alike
	}}
}

// project is the API path of a project: its full path, URL-encoded as one
// segment.
func (g *GitLab) project(r Repo) string {
	return "/projects/" + url.PathEscape(r.Owner+"/"+r.Name)
}

// draftPrefix marks a merge request as a draft when it is created; GitLab
// has no draft flag on create.
const draftPrefix = "Draft: "

type glMR struct {
	IID         int    `json:"iid"`
	WebURL      string `json:"web_url"`
	State       string `json:"state"` // opened | closed | locked | merged
	Draft       bool   `json:"draft"`
	WIP         bool   `json:"work_in_progress"` // before GitLab 14
	Title       string `json:"title"`
	SHA         string `json:"sha"` // the source branch's head
	HasConflict bool   `json:"has_conflicts"`
	// DetailedMergeStatus says whether and why not it can be merged:
	// mergeable; checking, unchecked, preparing, approvals_syncing while
	// GitLab computes it; otherwise a reason (conflict, ci_must_pass,
	// not_approved, draft_status, discussions_not_resolved, …).
	DetailedMergeStatus string `json:"detailed_merge_status"`
	MergeStatus         string `json:"merge_status"` // before GitLab 15.6: can_be_merged | cannot_be_merged | unchecked | checking
}

func (m glMR) pr() *PR {
	st := m.State
	switch st {
	case "opened":
		st = "open"
	case "locked":
		st = "closed"
	}
	return &PR{Number: m.IID, URL: m.WebURL, State: st, Draft: m.Draft || m.WIP, Title: m.Title, HeadSHA: m.SHA, Mergeable: m.mergeable()}
}

func (m glMR) mergeable() *bool {
	yes, no := true, false
	if m.Draft || m.WIP || m.HasConflict {
		return &no
	}
	switch m.DetailedMergeStatus {
	case "mergeable":
		return &yes
	case "checking", "unchecked", "preparing", "approvals_syncing":
		return nil
	case "":
		switch m.MergeStatus {
		case "can_be_merged":
			return &yes
		case "cannot_be_merged", "cannot_be_merged_recheck":
			return &no
		}
		return nil
	}
	return &no
}

func (g *GitLab) FindPR(ctx context.Context, r Repo, head, base string) (*PR, error) {
	q := url.Values{"source_branch": {head}, "target_branch": {base}, "state": {"opened"}}
	var mrs []glMR
	if err := g.api().do(ctx, http.MethodGet, g.project(r)+"/merge_requests?"+q.Encode(), nil, &mrs); err != nil {
		return nil, err
	}
	if len(mrs) == 0 {
		return nil, nil
	}
	return mrs[0].pr(), nil
}

func (g *GitLab) CreatePR(ctx context.Context, r Repo, p NewPR) (*PR, error) {
	title := p.Title
	if p.Draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
		title = draftPrefix + title
	}
	body := map[string]any{"source_branch": p.Head, "target_branch": p.Base, "title": title, "description": p.Body}
	var out glMR
	if err := g.api().do(ctx, http.MethodPost, g.project(r)+"/merge_requests", body, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (g *GitLab) UpdateBody(ctx context.Context, r Repo, number int, body string) error {
	return g.api().do(ctx, http.MethodPut, fmt.Sprintf("%s/merge_requests/%d", g.project(r), number), map[string]any{"description": body}, nil)
}

func (g *GitLab) GetPR(ctx context.Context, r Repo, number int) (*PR, error) {
	var out glMR
	// The recheck asks GitLab to compute a stale merge status anew; the
	// answer may still say checking, then the next poll sees the result.
	if err := g.api().do(ctx, http.MethodGet, fmt.Sprintf("%s/merge_requests/%d?with_merge_status_recheck=true", g.project(r), number), nil, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (g *GitLab) DefaultBranch(ctx context.Context, r Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.api().do(ctx, http.MethodGet, g.project(r), nil, &out); err != nil {
		return "", err
	}
	return out.DefaultBranch, nil
}

// BranchHead reads the branch's tip commit.
func (g *GitLab) BranchHead(ctx context.Context, r Repo, branch string) (string, error) {
	var out struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if err := g.api().do(ctx, http.MethodGet, g.project(r)+"/repository/branches/"+url.PathEscape(branch), nil, &out); err != nil {
		return "", err
	}
	return out.Commit.ID, nil
}

// Compare counts the commits of to that from does not have: the length
// of the commits list GitLab returns.
func (g *GitLab) Compare(ctx context.Context, r Repo, from, to string) (int, error) {
	if err := checkCompare(from, to); err != nil {
		return 0, err
	}
	var out struct {
		Commits []json.RawMessage `json:"commits"`
	}
	q := url.Values{"from": {from}, "to": {to}}
	if err := g.api().do(ctx, http.MethodGet, g.project(r)+"/repository/compare?"+q.Encode(), nil, &out); err != nil {
		return 0, err
	}
	return len(out.Commits), nil
}

// Checks takes the newest pipeline of each source (push, merge request,
// external statuses, …) that ran for the commit; a retried pipeline
// replaces the one before it.
func (g *GitLab) Checks(ctx context.Context, r Repo, sha string) (string, error) {
	q := url.Values{"sha": {sha}, "order_by": {"id"}, "sort": {"desc"}, "per_page": {"50"}}
	var pipes []struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
		Source string `json:"source"`
	}
	if err := g.api().do(ctx, http.MethodGet, g.project(r)+"/pipelines?"+q.Encode(), nil, &pipes); err != nil {
		return "", err
	}
	sort.Slice(pipes, func(i, j int) bool { return pipes[i].ID > pipes[j].ID })
	seen := map[string]bool{}
	failed, pending, passed := false, false, false
	for _, p := range pipes {
		if seen[p.Source] {
			continue
		}
		seen[p.Source] = true
		switch p.Status {
		case "success":
			passed = true
		case "failed", "canceled", "canceling":
			failed = true
		case "skipped":
		default: // created, waiting_for_resource, preparing, pending, running, scheduled, manual
			pending = true
		}
	}
	switch {
	case failed:
		return ChecksFailure, nil
	case pending:
		return ChecksPending, nil
	case passed:
		return ChecksSuccess, nil
	}
	return ChecksNone, nil
}

func (g *GitLab) User(ctx context.Context) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	if err := g.api().do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	return u.Username, nil
}
