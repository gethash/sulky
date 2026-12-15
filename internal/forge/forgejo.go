package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Forgejo implements Forge for one Forgejo instance (Codeberg, or one of
// its own; Gitea speaks the same API v1) with the REST API, no tea CLI
// needed.
type Forgejo struct {
	Host   string // remote host, e.g. codeberg.org
	APIURL string // e.g. https://codeberg.org/api/v1
	Token  func() (string, error)
	Client *http.Client
}

func (f *Forgejo) Name() string { return "forgejo" }

func (f *Forgejo) Handles(host string) bool { return strings.EqualFold(f.Host, host) }

// Ref names a pull request the way Forgejo links it in text.
func (f *Forgejo) Ref(r Repo, number int) string { return fmt.Sprintf("%s#%d", r, number) }

func (f *Forgejo) api() rest {
	return rest{name: "forgejo", base: f.APIURL, token: f.Token, client: f.Client, auth: func(h http.Header, tok string) {
		h.Set("Authorization", "token "+tok)
	}}
}

func (f *Forgejo) repo(r Repo) string {
	return "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Name)
}

// wipPrefix marks a pull request as work in progress (Forgejo's draft) when
// it is created: the first of the instance's default prefixes.
const wipPrefix = "WIP: "

type fjPR struct {
	Number    int    `json:"number"`
	HTMLURL   string `json:"html_url"`
	State     string `json:"state"` // open | closed
	Merged    bool   `json:"merged"`
	Draft     bool   `json:"draft"`
	Title     string `json:"title"`
	Mergeable bool   `json:"mergeable"`
	Head      struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (p fjPR) pr() *PR {
	st := p.State
	if p.Merged {
		st = "merged"
	}
	m := p.Mergeable && !p.Draft
	return &PR{Number: p.Number, URL: p.HTMLURL, State: st, Draft: p.Draft, Title: p.Title, HeadSHA: p.Head.SHA, Mergeable: &m}
}

// FindPR pages through the open pull requests: the API filters them by
// state but not by branch.
func (f *Forgejo) FindPR(ctx context.Context, r Repo, head, base string) (*PR, error) {
	for page := 1; page <= 20; page++ {
		var prs []fjPR
		q := url.Values{"state": {"open"}, "limit": {"50"}, "page": {fmt.Sprint(page)}}
		if err := f.api().do(ctx, http.MethodGet, f.repo(r)+"/pulls?"+q.Encode(), nil, &prs); err != nil {
			return nil, err
		}
		for _, p := range prs {
			if p.Head.Ref == head && p.Base.Ref == base {
				return p.pr(), nil
			}
		}
		if len(prs) < 50 {
			break
		}
	}
	return nil, nil
}

func (f *Forgejo) CreatePR(ctx context.Context, r Repo, p NewPR) (*PR, error) {
	title := p.Title
	if p.Draft && !strings.HasPrefix(strings.ToUpper(title), "WIP:") && !strings.HasPrefix(strings.ToUpper(title), "[WIP]") {
		title = wipPrefix + title
	}
	var out fjPR
	body := map[string]any{"head": p.Head, "base": p.Base, "title": title, "body": p.Body}
	if err := f.api().do(ctx, http.MethodPost, f.repo(r)+"/pulls", body, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (f *Forgejo) UpdateBody(ctx context.Context, r Repo, number int, body string) error {
	return f.api().do(ctx, http.MethodPatch, fmt.Sprintf("%s/pulls/%d", f.repo(r), number), map[string]any{"body": body}, nil)
}

func (f *Forgejo) GetPR(ctx context.Context, r Repo, number int) (*PR, error) {
	var out fjPR
	if err := f.api().do(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", f.repo(r), number), nil, &out); err != nil {
		return nil, err
	}
	return out.pr(), nil
}

func (f *Forgejo) DefaultBranch(ctx context.Context, r Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := f.api().do(ctx, http.MethodGet, f.repo(r), nil, &out); err != nil {
		return "", err
	}
	return out.DefaultBranch, nil
}

// BranchHead reads the branch's tip commit.
func (f *Forgejo) BranchHead(ctx context.Context, r Repo, branch string) (string, error) {
	var out struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if err := f.api().do(ctx, http.MethodGet, f.repo(r)+"/branches/"+branchPath(branch), nil, &out); err != nil {
		return "", err
	}
	return out.Commit.ID, nil
}

// Compare counts the commits of to that from does not have.
func (f *Forgejo) Compare(ctx context.Context, r Repo, from, to string) (int, error) {
	if err := checkCompare(from, to); err != nil {
		return 0, err
	}
	var out struct {
		TotalCommits int `json:"total_commits"`
	}
	if err := f.api().do(ctx, http.MethodGet, f.repo(r)+"/compare/"+from+"..."+to, nil, &out); err != nil {
		return 0, err
	}
	return out.TotalCommits, nil
}

// Checks reads the commit's combined status, where Forgejo Actions and
// outside CI report.
func (f *Forgejo) Checks(ctx context.Context, r Repo, sha string) (string, error) {
	var st struct {
		State      string `json:"state"` // pending | success | error | failure | warning
		TotalCount int    `json:"total_count"`
	}
	if err := f.api().do(ctx, http.MethodGet, f.repo(r)+"/commits/"+url.PathEscape(sha)+"/status", nil, &st); err != nil {
		return "", err
	}
	if st.TotalCount == 0 {
		return ChecksNone, nil
	}
	switch st.State {
	case "success", "warning":
		return ChecksSuccess, nil
	case "pending", "":
		return ChecksPending, nil
	}
	return ChecksFailure, nil
}

func (f *Forgejo) User(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := f.api().do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	return u.Login, nil
}
