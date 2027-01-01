package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// GitHub implements Forge with the REST API (no gh CLI needed).
type GitHub struct {
	APIURL string   // e.g. https://api.github.com
	Hosts  []string // remote hosts served by this API, e.g. github.com
	Token  func() (string, error)
	Client *http.Client
}

func (g *GitHub) Name() string { return "github" }

func (g *GitHub) Handles(host string) bool {
	return slices.ContainsFunc(g.Hosts, func(h string) bool { return strings.EqualFold(h, host) })
}

type ghPR struct {
	Number    int    `json:"number"`
	HTMLURL   string `json:"html_url"`
	State     string `json:"state"`
	Draft     bool   `json:"draft"`
	Title     string `json:"title"`
	MergedAt  string `json:"merged_at"`
	Mergeable *bool  `json:"mergeable"`
	// MergeableState also says why it cannot be merged yet: clean,
	// unstable (checks that are not required fail), has_hooks; or blocked
	// (reviews, protection), behind, dirty (conflicts), draft, unknown.
	MergeableState string `json:"mergeable_state"`
	Head           struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

func (p ghPR) pr() *PR {
	st := p.State
	if p.MergedAt != "" {
		st = "merged"
	}
	return &PR{Number: p.Number, URL: p.HTMLURL, State: st, Draft: p.Draft, Title: p.Title, HeadSHA: p.Head.SHA, Mergeable: p.mergeable()}
}

// mergeable: whether the pull request can be merged now – not a draft,
// no conflicts, nothing the repository's protection still waits for; nil
// while GitHub computes it.
func (p ghPR) mergeable() *bool {
	yes, no := true, false
	switch {
	case p.Draft:
		return &no
	case p.MergeableState == "clean" || p.MergeableState == "unstable" || p.MergeableState == "has_hooks":
		if p.Mergeable != nil && !*p.Mergeable {
			return &no
		}
		return &yes
	case p.MergeableState == "" || p.MergeableState == "unknown":
		if p.Mergeable != nil && !*p.Mergeable {
			return &no
		}
		return nil
	}
	return &no
}

func (g *GitHub) api() rest {
	return rest{name: "github", base: g.APIURL, token: g.Token, client: g.Client, auth: func(h http.Header, tok string) {
		h.Set("Authorization", "Bearer "+tok)
		h.Set("Accept", "application/vnd.github+json")
		h.Set("X-GitHub-Api-Version", "2022-11-28")
	}}
}

func (g *GitHub) do(ctx context.Context, method, path string, body, out any) error {
	return g.api().do(ctx, method, path, body, out)
}

// Ref names a pull request the way GitHub links it in text.
func (g *GitHub) Ref(r Repo, number int) string { return fmt.Sprintf("%s#%d", r, number) }

func (g *GitHub) FindPR(ctx context.Context, r Repo, head, base string) (*PR, error) {
	q := url.Values{"head": {r.Owner + ":" + head}, "base": {base}, "state": {"open"}}
	var prs []ghPR
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/pulls?%s", url.PathEscape(r.Owner), url.PathEscape(r.Name), q.Encode()), nil, &prs); err != nil {
		return nil, err
	}
	if len(prs) == 0 {
		return nil, nil
	}
	return prs[0].pr(), nil
}

func (g *GitHub) CreatePR(ctx context.Context, r Repo, p NewPR) (*PR, error) {
	var out ghPR
	body := map[string]any{"title": p.Title, "head": p.Head, "base": p.Base, "body": p.Body, "draft": p.Draft}
	if err := g.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(r.Owner), url.PathEscape(r.Name)), body, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (g *GitHub) UpdateBody(ctx context.Context, r Repo, number int, body string) error {
	return g.do(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(r.Owner), url.PathEscape(r.Name), number), map[string]any{"body": body}, nil)
}

func (g *GitHub) GetPR(ctx context.Context, r Repo, number int) (*PR, error) {
	var out ghPR
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(r.Owner), url.PathEscape(r.Name), number), nil, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (g *GitHub) DefaultBranch(ctx context.Context, r Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s", url.PathEscape(r.Owner), url.PathEscape(r.Name)), nil, &out); err != nil {
		return "", err
	}
	return out.DefaultBranch, nil
}

// BranchHead reads the branch's tip commit.
func (g *GitHub) BranchHead(ctx context.Context, r Repo, branch string) (string, error) {
	var out struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/branches/%s", url.PathEscape(r.Owner), url.PathEscape(r.Name), branchPath(branch)), nil, &out); err != nil {
		return "", err
	}
	return out.Commit.SHA, nil
}

// Compare counts the commits of to that from does not have (ahead_by);
// per_page=1 keeps the commits list short, the count does not depend on
// it. The files list GitHub also sends cannot be switched off, so a very
// large comparison may still exceed the body cap; the caller remembers
// such a failure instead of asking again at once.
func (g *GitHub) Compare(ctx context.Context, r Repo, from, to string) (int, error) {
	if err := checkCompare(from, to); err != nil {
		return 0, err
	}
	var out struct {
		AheadBy int `json:"ahead_by"`
	}
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/compare/%s...%s?per_page=1", url.PathEscape(r.Owner), url.PathEscape(r.Name), from, to), nil, &out); err != nil {
		return 0, err
	}
	return out.AheadBy, nil
}

// maxCheckPages caps how many pages of 100 check runs Checks reads (1,000
// runs), so a commit with an absurd number of runs does not cost a
// request per page forever. Beyond it a failure seen so far still wins;
// otherwise the answer is pending.
const maxCheckPages = 10

// Checks combines GitHub's two kinds of checks on a commit: check runs
// (GitHub Actions and apps) and commit statuses (older integrations).
func (g *GitHub) Checks(ctx context.Context, r Repo, sha string) (string, error) {
	base := fmt.Sprintf("/repos/%s/%s/commits/%s", url.PathEscape(r.Owner), url.PathEscape(r.Name), url.PathEscape(sha))
	type checkRun struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	var all []checkRun
	truncated := false
	for page := 1; ; page++ {
		var runs struct {
			TotalCount int        `json:"total_count"`
			CheckRuns  []checkRun `json:"check_runs"`
		}
		if err := g.do(ctx, http.MethodGet, fmt.Sprintf("%s/check-runs?per_page=100&page=%d", base, page), nil, &runs); err != nil {
			return "", err
		}
		all = append(all, runs.CheckRuns...)
		if len(all) >= runs.TotalCount || len(runs.CheckRuns) == 0 {
			break
		}
		if page == maxCheckPages {
			// Runs beyond the cap are unseen and may hide a failure or a
			// pending run, so the answer below is never passed.
			truncated = true
			break
		}
	}
	var status struct {
		State      string `json:"state"`
		TotalCount int    `json:"total_count"`
	}
	if err := g.do(ctx, http.MethodGet, base+"/status", nil, &status); err != nil {
		return "", err
	}
	failed, pending, passed := false, false, false
	for _, c := range all {
		switch {
		case c.Status != "completed":
			pending = true
		case c.Conclusion == "success" || c.Conclusion == "neutral" || c.Conclusion == "skipped":
			passed = true
		default: // failure, timed_out, cancelled, action_required, stale, startup_failure
			failed = true
		}
	}
	if status.TotalCount > 0 {
		switch status.State {
		case "success":
			passed = true
		case "pending":
			pending = true
		default:
			failed = true
		}
	}
	switch {
	case failed:
		return ChecksFailure, nil
	case pending || truncated:
		return ChecksPending, nil
	case passed:
		return ChecksSuccess, nil
	}
	return ChecksNone, nil
}

func (g *GitHub) User(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := g.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	return u.Login, nil
}
