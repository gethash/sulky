// Package forge talks to code hosting services (pull requests) over their
// REST APIs, without their command line tools: GitHub, GitLab (merge
// requests) and Forgejo. The interface keeps the rest of sulky independent
// of them (§10.3).
package forge

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Repo identifies a repository on a forge. Owner is the whole namespace,
// which on GitLab may hold subgroups (group/sub).
type Repo struct {
	Host  string `json:"host"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

func (r Repo) String() string { return r.Owner + "/" + r.Name }

// PR is a pull request (a merge request on GitLab).
type PR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	State  string `json:"state"` // open | closed | merged
	// HeadSHA is the commit the pull request's branch pointed to (for a
	// merged one: what was merged).
	HeadSHA string `json:"head_sha,omitempty"`
	Draft   bool   `json:"draft,omitempty"`
	Title   string `json:"title,omitempty"`
	// Mergeable: whether the forge can merge it now: not a draft, no
	// conflicts, nothing branch protection waits for (nil: it does not
	// know yet; GitHub computes it after a change).
	Mergeable *bool `json:"mergeable,omitempty"`
}

// Check states of a commit, all its checks taken together.
const (
	ChecksNone    = "none"
	ChecksPending = "pending"
	ChecksSuccess = "success"
	ChecksFailure = "failure"
)

// NewPR describes a pull request to open.
type NewPR struct {
	Title string
	Body  string
	Head  string // branch with the changes
	Base  string // target branch
	Draft bool
}

// Forge is one code hosting service.
type Forge interface {
	Name() string
	// Handles reports whether a remote host belongs to this forge.
	Handles(host string) bool
	// FindPR returns the open pull request for head → base, or nil.
	FindPR(ctx context.Context, r Repo, head, base string) (*PR, error)
	CreatePR(ctx context.Context, r Repo, p NewPR) (*PR, error)
	UpdateBody(ctx context.Context, r Repo, number int, body string) error
	GetPR(ctx context.Context, r Repo, number int) (*PR, error)
	// DefaultBranch is the repository's default branch as the forge has
	// it: what pull requests go into when the clone does not know
	// (no refs/remotes/origin/HEAD).
	DefaultBranch(ctx context.Context, r Repo) (string, error)
	// BranchHead is the commit a branch points to on the forge (the
	// forge's tip of a base branch, to compare with the local
	// refs/remotes/origin/<branch>), without any git network call.
	BranchHead(ctx context.Context, r Repo, branch string) (sha string, err error)
	// Compare counts the commits reachable from `to` and not from `from`
	// (the forge's "ahead_by"), both commit ids the forge knows: how many
	// commits a fetch would bring when `from` is what the clone last
	// fetched and `to` what the forge has now. Anything that is not a
	// commit id is refused before a URL is built.
	Compare(ctx context.Context, r Repo, from, to string) (ahead int, err error)
	// Checks returns the state of every check on a commit taken together:
	// failure if one failed, else pending if one runs, else success, or
	// none without checks.
	Checks(ctx context.Context, r Repo, sha string) (string, error)
	// User returns the login the token belongs to (for `sulky forge status`).
	User(ctx context.Context) (string, error)
	// Ref names a pull request the way the forge links it in text
	// (owner/name#3, group/name!3).
	Ref(r Repo, number int) string
}

// validCommit reports whether s is a full or abbreviated commit id (4 to
// 64 hex digits), so it is safe in a URL path or query.
func validCommit(s string) bool {
	if len(s) < 4 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// checkCompare refuses a comparison whose ends are no commit ids.
func checkCompare(from, to string) error {
	if !validCommit(from) || !validCommit(to) {
		return fmt.Errorf("compare: %q and %q must be commit ids", from, to)
	}
	return nil
}

// ErrNoToken means no credentials are available for the forge.
var ErrNoToken = errors.New("no token")

// Redact hides what in a URL may be a credential, for API results and the
// log: it is sulky's one URL redactor. The whole user info becomes ***,
// since a token is as often given as the user name (https://ghp_…@host) as
// the password; only ssh URLs keep the user (ssh://git@host), which
// names an account, not a secret, and lose a password. Every query value
// becomes *** too: ntfy takes ?auth=, MCP servers ?api_key= or a signature,
// and a list of names would never be complete. scp-like remotes
// (git@host:path) and paths keep their user part. The URL is cut by hand,
// so it is never rejected and the asterisks stay unescaped.
func Redact(raw string) string {
	raw = strings.TrimSpace(raw)
	out, rest := "", raw
	if scheme, r, ok := strings.Cut(raw, "://"); ok {
		out, rest = scheme+"://", r
		hostEnd := strings.IndexAny(rest, "/?#")
		if hostEnd < 0 {
			hostEnd = len(rest)
		}
		if at := strings.LastIndexByte(rest[:hostEnd], '@'); at >= 0 {
			user, _, hasPassword := strings.Cut(rest[:at], ":")
			switch s := strings.ToLower(scheme); {
			case s != "ssh" && s != "git+ssh" && s != "ssh+git":
				rest = "***" + rest[at:]
			case hasPassword:
				rest = user + ":***" + rest[at:]
			}
		}
	}
	rest, frag, hasFrag := strings.Cut(rest, "#")
	rest, query, hasQuery := strings.Cut(rest, "?")
	out += rest
	if hasQuery {
		parts := strings.Split(query, "&")
		for i, p := range parts {
			if name, _, ok := strings.Cut(p, "="); ok {
				parts[i] = name + "=***"
			} else if p != "" {
				parts[i] = "***"
			}
		}
		out += "?" + strings.Join(parts, "&")
	}
	if hasFrag {
		out += "#" + frag
	}
	return out
}

// ParseRemote extracts host, owner and name from a git remote URL:
// https://host/owner/name(.git), ssh://git@host/owner/name.git and
// scp-like git@host:owner/name.git. Everything before the name is the
// owner, so GitLab's subgroups stay in it.
func ParseRemote(remote string) (Repo, bool) {
	remote = strings.TrimSpace(remote)
	var host, path string
	switch {
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil {
			return Repo{}, false
		}
		host, path = u.Hostname(), u.Path
	case strings.Contains(remote, "@") && strings.Contains(remote, ":"):
		at := strings.Index(remote, "@")
		rest := remote[at+1:]
		h, p, _ := strings.Cut(rest, ":")
		host, path = h, p
	default:
		return Repo{}, false
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if host == "" || len(parts) < 2 || slices.Contains(parts, "") {
		return Repo{}, false
	}
	return Repo{Host: strings.ToLower(host), Owner: strings.Join(parts[:len(parts)-1], "/"), Name: parts[len(parts)-1]}, true
}
