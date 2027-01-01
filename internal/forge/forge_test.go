package forge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gethash/sulky/internal/forge/forgetest"
)

func TestParseRemote(t *testing.T) {
	cases := map[string]string{
		"https://github.com/gethash/sulky.git":   "github.com gethash/sulky",
		"https://github.com/gethash/sulky":       "github.com gethash/sulky",
		"git@github.com:gethash/sulky.git":       "github.com gethash/sulky",
		"ssh://git@GitHub.com/gethash/sulky.git": "github.com gethash/sulky",
		"https://ghe.example.com/team/app.git":   "ghe.example.com team/app",
		"https://user:pw@github.com/a/b.git":     "github.com a/b",
		"/srv/git/bare.git":                      "",
		"https://github.com/onlyowner":           "",
		"git@git.example.org:group/sub/app.git":  "git.example.org group/sub/app",
		"ssh://git@git.example.org:2222/a/b/c":   "git.example.org a/b/c",
		"https://git.example.org/a//b":           "",
	}
	for in, want := range cases {
		r, ok := ParseRemote(in)
		got := ""
		if ok {
			got = r.Host + " " + r.String()
		}
		if got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

// fakeGitHub is a minimal pulls API.
type fakeGitHub struct {
	mu    sync.Mutex
	prs   []map[string]any
	auths []string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	switch {
	case r.Method == "GET" && r.URL.Path == "/user":
		json.NewEncoder(w).Encode(map[string]string{"login": "octo"})
	case r.Method == "GET" && r.URL.Path == "/repos/acme/site/pulls":
		var out []map[string]any
		for _, p := range f.prs {
			if r.URL.Query().Get("head") == "acme:"+p["head"].(map[string]any)["ref"].(string) && p["state"] == "open" {
				out = append(out, p)
			}
		}
		json.NewEncoder(w).Encode(out)
	case r.Method == "POST" && r.URL.Path == "/repos/acme/site/pulls":
		var in map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		if in["base"] == "missing" {
			w.WriteHeader(422)
			w.Write([]byte(`{"message":"Validation Failed","errors":[{"message":"base invalid"}]}`))
			return
		}
		n := len(f.prs) + 1
		pr := map[string]any{"number": n, "html_url": "https://github.example/acme/site/pull/" + string(rune('0'+n)), "state": "open", "head": map[string]any{"ref": in["head"], "sha": "c0ffee"}, "title": in["title"], "body": in["body"], "draft": in["draft"]}
		f.prs = append(f.prs, pr)
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(pr)
	case r.Method == "PATCH" && strings.HasPrefix(r.URL.Path, "/repos/acme/site/pulls/"):
		var in map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		f.prs[0]["body"] = in["body"]
		json.NewEncoder(w).Encode(f.prs[0])
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/repos/acme/site/pulls/"):
		p := map[string]any{}
		for k, v := range f.prs[0] {
			p[k] = v
		}
		p["state"], p["merged_at"] = "closed", "2026-12-01T00:00:00Z"
		json.NewEncoder(w).Encode(p)
	default:
		w.WriteHeader(404)
		w.Write([]byte(`{"message":"Not Found"}`))
	}
}

func TestGitHub(t *testing.T) {
	fake := &fakeGitHub{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	g := &GitHub{APIURL: srv.URL, Hosts: []string{"github.example"}, Token: func() (string, error) { return "tok", nil }}
	ctx := context.Background()
	r := Repo{Host: "github.example", Owner: "acme", Name: "site"}

	if !g.Handles("GitHub.Example") || g.Handles("gitlab.com") {
		t.Fatal("Handles")
	}
	if u, err := g.User(ctx); err != nil || u != "octo" {
		t.Fatal(u, err)
	}
	if pr, err := g.FindPR(ctx, r, "sulky/x", "main"); err != nil || pr != nil {
		t.Fatalf("no PR yet: %v %v", pr, err)
	}
	pr, err := g.CreatePR(ctx, r, NewPR{Title: "T", Body: "B", Head: "sulky/x", Base: "main", Draft: true})
	if err != nil || pr.Number != 1 || pr.State != "open" || !pr.Draft {
		t.Fatalf("create: %+v %v", pr, err)
	}
	if found, _ := g.FindPR(ctx, r, "sulky/x", "main"); found == nil || found.Number != 1 {
		t.Fatal("find existing")
	}
	if err := g.UpdateBody(ctx, r, 1, "new body"); err != nil || fake.prs[0]["body"] != "new body" {
		t.Fatal("update body", err)
	}
	if got, err := g.GetPR(ctx, r, 1); err != nil || got.State != "merged" || got.HeadSHA != "c0ffee" {
		t.Fatalf("merged state: %+v %v", got, err)
	}
	_, err = g.CreatePR(ctx, r, NewPR{Title: "T", Head: "h", Base: "missing"})
	if err == nil || !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "base invalid") {
		t.Fatalf("error mapping: %v", err)
	}
	if fake.auths[0] != "Bearer tok" {
		t.Fatal(fake.auths[0])
	}
	noTok := &GitHub{APIURL: srv.URL, Token: func() (string, error) { return "", ErrNoToken }}
	if _, err := noTok.User(ctx); err != ErrNoToken {
		t.Fatal(err)
	}
}

// TestGitHubChecksPaged: check runs come 100 to a page; Checks follows
// the pages up to maxCheckPages, so a failure or a pending run on a later
// page counts, a long all-green list is success, and only a list beyond
// the cap (with no failure seen) stays pending.
func TestGitHubChecksPaged(t *testing.T) {
	ctx := context.Background()
	repo := Repo{Host: "github.example", Owner: "acme", Name: "site"}
	cases := []struct {
		name      string
		total     int
		at        int    // index of the one odd run, -1 for none
		odd       string // its conclusion; "pending" is an unfinished run
		want      string
		wantPages int
	}{
		{"150 runs, all successful", 150, -1, "", ChecksSuccess, 2},
		{"failure on page 2", 150, 120, "failure", ChecksFailure, 2},
		{"pending run on page 2", 150, 120, "pending", ChecksPending, 2},
		{"failure on page 1 stays failure", 150, 0, "failure", ChecksFailure, 2},
		{"exactly 100 runs is one page", 100, -1, "", ChecksSuccess, 1},
		{"1000 runs is the cap, all read", 1000, -1, "", ChecksSuccess, maxCheckPages},
		{"beyond the cap: pending", 1500, -1, "", ChecksPending, maxCheckPages},
		{"beyond the cap: failure seen wins", 1500, 950, "failure", ChecksFailure, maxCheckPages},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			pages := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch {
				case strings.HasSuffix(req.URL.Path, "/check-runs"):
					page, _ := strconv.Atoi(req.URL.Query().Get("page"))
					mu.Lock()
					pages++
					mu.Unlock()
					runs := []map[string]any{}
					for i := (page - 1) * 100; i < min(page*100, tc.total); i++ {
						run := map[string]any{"status": "completed", "conclusion": "success"}
						if i == tc.at {
							if tc.odd == "pending" {
								run = map[string]any{"status": "in_progress"}
							} else {
								run["conclusion"] = tc.odd
							}
						}
						runs = append(runs, run)
					}
					json.NewEncoder(w).Encode(map[string]any{"total_count": tc.total, "check_runs": runs})
				case strings.HasSuffix(req.URL.Path, "/status"):
					json.NewEncoder(w).Encode(map[string]any{"state": "", "total_count": 0})
				default:
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			g := &GitHub{APIURL: srv.URL, Token: func() (string, error) { return "tok", nil }}
			got, err := g.Checks(ctx, repo, "c0ffee")
			if err != nil || got != tc.want {
				t.Fatalf("checks: %q %v, want %q", got, err, tc.want)
			}
			mu.Lock()
			defer mu.Unlock()
			if pages != tc.wantPages {
				t.Fatalf("read %d pages, want %d", pages, tc.wantPages)
			}
		})
	}
}

// TestRestOversizedResponse: a body larger than the 4 MB cap is named
// as such, instead of failing the JSON parse with a confusing error.
func TestRestOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Write(make([]byte, (4<<20)+10))
	}))
	defer srv.Close()
	g := &GitHub{APIURL: srv.URL, Token: func() (string, error) { return "tok", nil }}
	_, err := g.User(context.Background())
	if err == nil || !strings.Contains(err.Error(), "larger than 4 MB") || !strings.Contains(err.Error(), "/user") {
		t.Fatalf("oversized response: %v", err)
	}
}

// TestRedact: one rule for every URL sulky shows. A token given as the
// user name goes as surely as a password; ssh keeps its account name; every
// query value goes (ntfy's ?auth=); scp-like remotes and paths pass.
func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"https://octo:ghp_secret@github.com/acme/site.git": "https://***@github.com/acme/site.git",
		"https://ghp_secret@github.com/acme/site.git":      "https://***@github.com/acme/site.git",
		"https://user:secret@example.org":                  "https://***@example.org",
		"https://github.com/acme/site.git":                 "https://github.com/acme/site.git",
		"git@github.com:acme/site.git":                     "git@github.com:acme/site.git",
		"ssh://git@github.com/acme/site.git":               "ssh://git@github.com/acme/site.git",
		"ssh://git:secret@host/a.git":                      "ssh://git:***@host/a.git",
		"https://u:secret@ntfy.example/t?auth=secret&x=1":  "https://***@ntfy.example/t?auth=***&x=***",
		"https://ntfy.sh/topic?auth=secret":                "https://ntfy.sh/topic?auth=***",
		"https://mcp.example/sse?secret#frag":              "https://mcp.example/sse?***#frag",
		"https://host/a@b":                                 "https://host/a@b",
		"https://secret@host?x=1":                          "https://***@host?x=***",
		"https://host?next=a@b":                            "https://host?next=***",
		"  https://secret@host/a.git\n":                    "https://***@host/a.git",
		"/srv/git/a.git":                                   "/srv/git/a.git",
		"ntfy.example/t?auth=secret":                       "ntfy.example/t?auth=***",
		"":                                                 "",
	} {
		if got := Redact(in); got != want || strings.Contains(got, "secret") {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
		if got := Redact(Redact(in)); got != want {
			t.Errorf("Redact twice (%q) = %q", in, got)
		}
	}
}

// ParseRemote never panics, and what it accepts has all parts set.
func FuzzParseRemote(f *testing.F) {
	for _, s := range []string{"https://github.com/acme/site.git", "git@github.com:acme/site.git", "ssh://git@github.com/acme/site", "https://user:tok@ghe.example.com/a/b", "file:///x", "", "@:", "x@y:/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, remote string) {
		r, ok := ParseRemote(remote)
		if ok && (r.Host == "" || r.Owner == "" || r.Name == "") {
			t.Fatalf("accepted %q with empty parts: %+v", remote, r)
		}
		// A URL with credentials keeps only the placeholder.
		if in, err := url.Parse(strings.TrimSpace(remote)); err == nil && in.Scheme != "" && in.User != nil {
			if u, err := url.Parse(Redact(remote)); err == nil && u.User != nil {
				// ssh keeps its account name, never a password.
				ssh := strings.Contains(strings.ToLower(u.Scheme), "ssh")
				pw, hasPW := u.User.Password()
				if (hasPW && (!ssh || pw != "***")) || (!ssh && u.User.Username() != "***") {
					t.Fatalf("credentials kept in %q", Redact(remote))
				}
			}
		}
	})
}

// TestForges runs GitLab and Forgejo against the fake forge in their
// dialect: find, create (as a draft by the title), update, checks,
// mergeable and merged, the error of a wrong token.
func TestForges(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"github", "gitlab", "forgejo"} {
		t.Run(kind, func(t *testing.T) {
			fake := forgetest.NewForge(kind)
			srv := httptest.NewServer(fake)
			defer srv.Close()
			tok := func() (string, error) { return forgetest.Token, nil }
			var f Forge
			r := Repo{Host: "forge.test", Owner: forgetest.Owner, Name: "site"}
			switch kind {
			case "github":
				f = &GitHub{APIURL: srv.URL, Hosts: []string{"forge.test"}, Token: tok}
			case "gitlab":
				f = &GitLab{Host: "forge.test", APIURL: srv.URL, Token: tok}
				r.Owner = forgetest.Owner + "/web" // a subgroup
			case "forgejo":
				f = &Forgejo{Host: "forge.test", APIURL: srv.URL, Token: tok}
			}
			if !f.Handles("Forge.Test") || f.Handles("other.test") {
				t.Fatal("Handles")
			}
			if u, err := f.User(ctx); err != nil || u != forgetest.User {
				t.Fatal(u, err)
			}
			if b, err := f.DefaultBranch(ctx, r); err != nil || b != "main" {
				t.Fatalf("default branch: %q %v", b, err)
			}
			fake.SetDefaultBranch("site", "trunk")
			if b, err := f.DefaultBranch(ctx, r); err != nil || b != "trunk" {
				t.Fatalf("default branch set: %q %v", b, err)
			}
			// A branch's tip, with a slash in the name too.
			if _, err := f.BranchHead(ctx, r, "main"); err == nil || !strings.Contains(err.Error(), "404") {
				t.Fatalf("an unknown branch: %v", err)
			}
			fake.SetBranchTip("site", "main", "aaaa1111")
			fake.SetBranchTip("site", "release/1.0", "bbbb2222")
			for branch, want := range map[string]string{"main": "aaaa1111", "release/1.0": "bbbb2222"} {
				if got, err := f.BranchHead(ctx, r, branch); err != nil || got != want {
					t.Fatalf("branch head of %s: %q %v", branch, got, err)
				}
			}
			// Commits between two commits; ids only, whatever else never
			// reaches a URL.
			if _, err := f.Compare(ctx, r, "aaaa1111", "bbbb2222"); err == nil || !strings.Contains(err.Error(), "404") {
				t.Fatalf("commits the forge does not know: %v", err)
			}
			fake.SetCompare("site", "aaaa1111", "bbbb2222", 3)
			if n, err := f.Compare(ctx, r, "aaaa1111", "bbbb2222"); err != nil || n != 3 {
				t.Fatalf("compare: %d %v", n, err)
			}
			fake.SetCompare("site", "aaaa1111", "bbbb2222", 0)
			if n, err := f.Compare(ctx, r, "aaaa1111", "bbbb2222"); err != nil || n != 0 {
				t.Fatalf("compare of nothing: %d %v", n, err)
			}
			for _, bad := range [][2]string{{"main", "bbbb2222"}, {"aaaa1111", "x/../y"}, {"aaaa1111", ""}, {"aaaa1111", "bbbb2222?x=1"}, {"abc", "bbbb2222"}} {
				if _, err := f.Compare(ctx, r, bad[0], bad[1]); err == nil || !strings.Contains(err.Error(), "must be commit ids") {
					t.Fatalf("compare %q: %v", bad, err)
				}
			}
			if pr, err := f.FindPR(ctx, r, "sulky/x", "main"); err != nil || pr != nil {
				t.Fatalf("no PR yet: %v %v", pr, err)
			}
			pr, err := f.CreatePR(ctx, r, NewPR{Title: "T", Body: "B", Head: "sulky/x", Base: "main", Draft: true})
			if err != nil || pr.Number != 1 || pr.State != "open" || !pr.Draft || pr.Mergeable == nil || *pr.Mergeable {
				t.Fatalf("create: %+v %v", pr, err)
			}
			if p := fake.Pulls("site")[0]; p["draft"] != true || p["body"] != "B" {
				t.Fatalf("stored: %v", p)
			}
			if found, err := f.FindPR(ctx, r, "sulky/x", "main"); err != nil || found == nil || found.Number != 1 {
				t.Fatalf("find existing: %v %v", found, err)
			}
			if found, _ := f.FindPR(ctx, r, "sulky/x", "dev"); found != nil {
				t.Fatal("found for another base")
			}
			if err := f.UpdateBody(ctx, r, 1, "new body"); err != nil || fake.Pulls("site")[0]["body"] != "new body" {
				t.Fatal("update body", err)
			}
			fake.SetDraft("site", 1, false)
			if got, err := f.GetPR(ctx, r, 1); err != nil || got.Mergeable == nil || !*got.Mergeable || got.Draft {
				t.Fatalf("mergeable: %+v %v", got, err)
			}
			fake.SetUnmergeable(true)
			if got, _ := f.GetPR(ctx, r, 1); got.Mergeable == nil || *got.Mergeable {
				t.Fatalf("conflicts: %+v", got)
			}
			for _, c := range []string{"", "pending", "success", "failure"} {
				fake.SetChecks(c)
				want := c
				if c == "" {
					want = ChecksNone
				}
				if got, err := f.Checks(ctx, r, "c0ffee"); err != nil || got != want {
					t.Fatalf("checks %q: %q %v", c, got, err)
				}
			}
			fake.SetMerged(true)
			if got, err := f.GetPR(ctx, r, 1); err != nil || got.State != "merged" {
				t.Fatalf("merged: %+v %v", got, err)
			}
			if !strings.Contains(f.Ref(r, 3), "3") {
				t.Fatal(f.Ref(r, 3))
			}
			bad := func() (string, error) { return "wrong", nil }
			var g Forge
			switch kind {
			case "github":
				g = &GitHub{APIURL: srv.URL, Token: bad}
			case "gitlab":
				g = &GitLab{APIURL: srv.URL, Token: bad}
			case "forgejo":
				g = &Forgejo{APIURL: srv.URL, Token: bad}
			}
			if _, err := g.User(ctx); err == nil || !strings.Contains(err.Error(), kind+": HTTP 401: Bad credentials") {
				t.Fatalf("wrong token: %v", err)
			}
		})
	}
}

func TestRefs(t *testing.T) {
	r := Repo{Owner: "group/sub", Name: "app"}
	if got := (&GitLab{}).Ref(r, 4); got != "group/sub/app!4" {
		t.Fatal(got)
	}
	if got := (&Forgejo{}).Ref(r, 4); got != "group/sub/app#4" {
		t.Fatal(got)
	}
}

func TestErrorMessage(t *testing.T) {
	for in, want := range map[string]string{
		`{"message":"Validation Failed","errors":[{"message":"base invalid"}]}`: "Validation Failed; base invalid",
		`{"message":["Another open merge request already exists"]}`:             "Another open merge request already exists",
		`{"message":{"title":["can't be blank"]}}`:                              "title [can't be blank]",
		`{"error":"insufficient_scope"}`:                                        "insufficient_scope",
		`<html>`:                                                                "502 Bad Gateway",
	} {
		if got := errorMessage([]byte(in), "502 Bad Gateway"); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
