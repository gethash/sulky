//go:build forgelive

package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These tests read public repositories on the real forges, without a
// token and without writing anything, to check what the fake forge cannot:
// that branch names with a slash are escaped the way each forge accepts
// them, and that the compare endpoints answer in the shapes the code reads.
// Run them by hand: go test -tags forgelive ./internal/forge -run Live -v
// A forge that rate limits (HTTP 403 or 429) is skipped.

var sha40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// anonymous drops the Authorization header the forge code always sets, so
// the requests go out like those of a visitor.
type anonymous struct{}

func (anonymous) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Del("Authorization")
	return http.DefaultTransport.RoundTrip(r)
}

func anonClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: anonymous{}}
}

func liveToken() (string, error) { return "anonymous", nil }

// getJSON reads one public URL; a rate limit skips the test.
func getJSON(t *testing.T, u string, out any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("User-Agent", "sulky")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Skipf("%s unreachable: %v", u, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		t.Skipf("%s rate limited (HTTP %d): %s", u, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: HTTP %d: %s", u, resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("%s: %v", u, err)
	}
}

// skipLimited turns a rate limit of the forge code's own request into a
// skip.
func skipLimited(t *testing.T, err error) {
	t.Helper()
	if ae, ok := err.(*apiError); ok && (ae.Status == http.StatusForbidden || ae.Status == http.StatusTooManyRequests) {
		t.Skipf("rate limited: %v", err)
	}
}

// liveCase is one forge to read: where, which repository, a branch with a
// slash, and how to find the tip's parent.
type liveCase struct {
	name   string
	forge  Forge
	repo   Repo
	branch func(t *testing.T) string
	parent func(t *testing.T, tip string) string
}

func TestLiveForges(t *testing.T) {
	ghRepo := Repo{Host: "github.com", Owner: "microsoft", Name: "vscode"}
	glRepo := Repo{Host: "gitlab.com", Owner: "gitlab-org", Name: "gitlab"}
	fjRepo := Repo{Host: "codeberg.org", Owner: "forgejo", Name: "forgejo"}
	cases := []liveCase{
		{
			name:  "github",
			forge: &GitHub{APIURL: "https://api.github.com", Hosts: []string{"github.com"}, Token: liveToken, Client: anonClient()},
			repo:  ghRepo,
			// release/<version>: a long-lived branch with a slash.
			branch: func(t *testing.T) string { return "release/1.100" },
			parent: func(t *testing.T, tip string) string {
				var c struct {
					Parents []struct {
						SHA string `json:"sha"`
					} `json:"parents"`
				}
				getJSON(t, "https://api.github.com/repos/microsoft/vscode/commits/"+tip, &c)
				if len(c.Parents) == 0 {
					t.Fatal("the tip has no parent")
				}
				return c.Parents[0].SHA
			},
		},
		{
			name:  "gitlab",
			forge: &GitLab{Host: "gitlab.com", APIURL: "https://gitlab.com/api/v4", Token: liveToken, Client: anonClient()},
			repo:  glRepo,
			branch: func(t *testing.T) string {
				var bs []struct {
					Name string `json:"name"`
				}
				getJSON(t, "https://gitlab.com/api/v4/projects/"+url.PathEscape("gitlab-org/gitlab")+"/repository/branches?search="+url.QueryEscape("/")+"&per_page=20", &bs)
				for _, b := range bs {
					if strings.Contains(b.Name, "/") {
						return b.Name
					}
				}
				t.Skip("no branch with a slash found")
				return ""
			},
			parent: func(t *testing.T, tip string) string {
				var c struct {
					ParentIDs []string `json:"parent_ids"`
				}
				getJSON(t, "https://gitlab.com/api/v4/projects/"+url.PathEscape("gitlab-org/gitlab")+"/repository/commits/"+tip, &c)
				if len(c.ParentIDs) == 0 {
					t.Fatal("the tip has no parent")
				}
				return c.ParentIDs[0]
			},
		},
		{
			name:   "forgejo",
			forge:  &Forgejo{Host: "codeberg.org", APIURL: "https://codeberg.org/api/v1", Token: liveToken, Client: anonClient()},
			repo:   fjRepo,
			branch: func(t *testing.T) string { return "v11.0/forgejo" },
			parent: func(t *testing.T, tip string) string {
				var c struct {
					Parents []struct {
						SHA string `json:"sha"`
					} `json:"parents"`
				}
				getJSON(t, "https://codeberg.org/api/v1/repos/forgejo/forgejo/git/commits/"+tip, &c)
				if len(c.Parents) == 0 {
					t.Fatal("the tip has no parent")
				}
				return c.Parents[0].SHA
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			branch := c.branch(t)
			t.Logf("%s/%s on %s, branch %q", c.repo.Owner, c.repo.Name, c.repo.Host, branch)
			tip, err := c.forge.BranchHead(ctx, c.repo, branch)
			skipLimited(t, err)
			if err != nil {
				t.Fatalf("BranchHead of %q: %v", branch, err)
			}
			if !sha40.MatchString(tip) {
				t.Fatalf("BranchHead of %q: %q is no commit id", branch, tip)
			}
			t.Logf("tip %s", tip)

			parent := c.parent(t, tip)
			n, err := c.forge.Compare(ctx, c.repo, parent, tip)
			skipLimited(t, err)
			if err != nil {
				t.Fatalf("Compare(%s, %s): %v", parent[:8], tip[:8], err)
			}
			if n < 1 {
				t.Fatalf("Compare(parent, tip) = %d, want at least 1", n)
			}
			t.Logf("Compare(parent, tip) = %d", n)
			if n, err := c.forge.Compare(ctx, c.repo, tip, tip); err != nil || n != 0 {
				t.Fatalf("Compare(tip, tip) = %d, %v", n, err)
			}
			if _, err := c.forge.BranchHead(ctx, c.repo, branch+"-does-not-exist"); err == nil || !strings.Contains(fmt.Sprint(err), "404") {
				t.Fatalf("an unknown branch: %v", err)
			}
		})
	}
}
