// Package forgetest is a fake forge for tests: the few user, pull request,
// branch and checks endpoints sulky uses, behind the token Token, in the dialect
// of GitHub (any repository of the owner "acme"), GitLab (any project
// path, merge requests) or Forgejo (owner "acme"). A Go test steers it in
// process (SetChecks, …); a test in another process runs the fakegh binary
// and steers it over HTTP under /_control/ (see Control).
package forgetest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// What the fake accepts and reports.
const (
	Token = "gh-test-token"
	User  = "octo"
	Owner = "acme"
)

// Server serves the fake. Pull request heads come from a bare repository
// per repo name (SetBare): pushes go there, and a pull request's head sha
// is what its branch points to in it.
type Server struct {
	kind   string // github | gitlab | forgejo
	mu     sync.Mutex
	prs    map[string][]map[string]any // by repo name
	merged bool
	bares  map[string]string
	// defaults: each repo's default branch ("main" when unset).
	defaults map[string]string
	// tips: branch tips set by a test (SetBranchTip), by repo and branch;
	// a branch without one points to where it points in the repo's bare
	// repository (SetBare), else it does not exist (404).
	tips map[string]string
	// compares: commit counts set by a test (SetCompare), by repo and
	// "from...to"; a pair nobody set is unknown to the forge (404).
	compares map[string]int
	// bigCompares: pairs whose answer is larger than any client reads
	// (SetCompareTooLarge); compareReqs counts the compare requests that
	// arrived, answered or not.
	bigCompares map[string]bool
	compareReqs int
	// checks of every commit: "" none, else one check run in that state
	// (pending, success, failure); unmergeable: pull requests have conflicts.
	checks      string
	unmergeable bool
	// noChecks: the token may not read checks (403), like a fine-grained
	// GitHub token without Checks and Commit statuses in a private repo.
	noChecks bool
	// delay holds every request that creates a pull request before it is
	// served (SetDelay); creates counts those requests as they arrive.
	delay   time.Duration
	creates int
	// getDelay holds every request that reads one pull request
	// (SetGetDelay), so a test can stand in for a forge that hangs.
	getDelay time.Duration
	// gets counts the requests that read one pull request (GetPR), so a
	// test can see whether a cached answer spared the forge.
	gets int
}

// New returns a fake GitHub without repositories and pull requests.
func New() *Server { return NewForge("github") }

// NewForge returns a fake of the forge github, gitlab or forgejo.
func NewForge(kind string) *Server {
	return &Server{kind: kind, prs: map[string][]map[string]any{}, bares: map[string]string{}, defaults: map[string]string{}, tips: map[string]string{}, compares: map[string]int{}}
}

// SetDefaultBranch sets the default branch the repo reports ("main" when
// unset).
func (s *Server) SetDefaultBranch(repo, branch string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaults[repo] = branch
}

// SetBranchTip sets the commit the forge reports for a branch (its
// branches endpoint), whatever the bare repository holds; an empty sha
// takes it back.
func (s *Server) SetBranchTip(repo, branch, sha string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sha == "" {
		delete(s.tips, repo+"\x00"+branch)
		return
	}
	s.tips[repo+"\x00"+branch] = sha
}

// SetCompare sets how many commits the forge counts between two commits
// (the commits of to that from does not have), in the shape of the
// dialect's compare endpoint; a pair nobody set answers 404, like commits
// the forge does not know.
func (s *Server) SetCompare(repo, from, to string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.compares[repo+"\x00"+from+"..."+to] = n
}

// SetCompareTooLarge makes the comparison of two commits answer a body of
// 5 MB, as a big move of the base branch does (its diffs or files).
func (s *Server) SetCompareTooLarge(repo, from, to string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bigCompares == nil {
		s.bigCompares = map[string]bool{}
	}
	s.bigCompares[repo+"\x00"+from+"..."+to] = true
}

// CompareRequests counts the compare requests that arrived.
func (s *Server) CompareRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.compareReqs
}

// compare answers a GET of a comparison: GitHub "ahead_by", Forgejo
// "total_commits", GitLab a list of "commits".
func (s *Server) compare(w http.ResponseWriter, repo, from, to string) {
	s.compareReqs++
	if s.bigCompares[repo+"\x00"+from+"..."+to] {
		w.Write([]byte(`{"commits":[],"pad":"`))
		w.Write(make([]byte, 5<<20))
		w.Write([]byte(`"}`))
		return
	}
	n, ok := s.compares[repo+"\x00"+from+"..."+to]
	if !ok {
		notFound(w)
		return
	}
	switch s.kind {
	case "gitlab":
		commits := make([]map[string]any, n)
		for i := range commits {
			commits[i] = map[string]any{"id": fmt.Sprintf("%040d", i)}
		}
		json.NewEncoder(w).Encode(map[string]any{"commits": commits})
	case "forgejo":
		json.NewEncoder(w).Encode(map[string]any{"total_commits": n})
	default:
		json.NewEncoder(w).Encode(map[string]any{"ahead_by": n, "total_commits": n})
	}
}

// branch answers a GET of one branch in the dialect's shape: the commit
// under "commit", its id as "sha" (GitHub) or "id" (GitLab, Forgejo).
func (s *Server) branch(w http.ResponseWriter, repo, branch string) {
	sha := s.tips[repo+"\x00"+branch]
	if sha == "" && s.bares[repo] != "" {
		out, _ := exec.Command("git", "-C", s.bares[repo], "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output()
		sha = strings.TrimSpace(string(out))
	}
	if sha == "" {
		notFound(w)
		return
	}
	key := "id"
	if s.kind == "github" {
		key = "sha"
	}
	json.NewEncoder(w).Encode(map[string]any{"name": branch, "commit": map[string]any{key: sha}})
}

// repoInfo answers a GET of the repository itself: its default branch.
func (s *Server) repoInfo(w http.ResponseWriter, repo string) {
	b := s.defaults[repo]
	if b == "" {
		b = "main"
	}
	json.NewEncoder(w).Encode(map[string]any{"name": repo, "default_branch": b})
}

// SetDelay holds every request that creates a pull request (or merge
// request) for d before the fake serves it, so a test can keep a caller
// busy while its request is in flight; 0 turns it off. Other requests are
// not delayed.
func (s *Server) SetDelay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delay = d
}

// SetGetDelay holds every request that reads one pull request (GetPR) for
// d before the fake serves it, or until the client gives up; 0 turns it
// off. The request still counts in GetPRRequests when it arrives.
func (s *Server) SetGetDelay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getDelay = d
}

// holdGet counts a request that reads one pull request and waits out the
// delay, before ServeHTTP takes the lock that serves the other requests.
func (s *Server) holdGet(r *http.Request) {
	if r.Method != "GET" || !countsGetPR(r.URL.Path) {
		return
	}
	s.mu.Lock()
	s.gets++
	d := s.getDelay
	s.mu.Unlock()
	if d > 0 {
		select {
		case <-time.After(d):
		case <-r.Context().Done():
		}
	}
}

// CreateRequests counts the requests to create a pull request that have
// arrived, delayed ones included, so a test can wait until one is in flight.
func (s *Server) CreateRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates
}

// holdCreate counts a request that creates a pull request and waits out the
// delay, before ServeHTTP takes the lock that serves the other requests.
func (s *Server) holdCreate(r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method != "POST" || !(strings.HasSuffix(path, "/pulls") || strings.HasSuffix(path, "/merge_requests")) {
		return
	}
	s.mu.Lock()
	s.creates++
	d := s.delay
	s.mu.Unlock()
	if d > 0 {
		select {
		case <-time.After(d):
		case <-r.Context().Done():
		}
	}
}

// Kind is the forge the fake speaks.
func (s *Server) Kind() string { return s.kind }

// SetChecks sets the state of every commit's checks: "" (none), pending,
// success or failure.
func (s *Server) SetChecks(c string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checks = c
}

// SetChecksForbidden makes reading checks fail with 403.
func (s *Server) SetChecksForbidden(forbidden bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noChecks = forbidden
}

func forbidden(w http.ResponseWriter) {
	w.WriteHeader(403)
	w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
}

// SetBare names the bare repository the repo's pushes go to.
func (s *Server) SetBare(repo, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bares[repo] = path
}

// SetMerged makes every pull request report as merged (closed, merged_at).
func (s *Server) SetMerged(merged bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.merged = merged
}

// SetUnmergeable makes every pull request report conflicts.
func (s *Server) SetUnmergeable(unmergeable bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unmergeable = unmergeable
}

// SetDraft marks one pull request as a draft, or not.
func (s *Server) SetDraft(repo string, number int, draft bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.prs[repo] {
		if p["number"] == number {
			p["draft"] = draft
		}
	}
}

// Pulls returns the repo's pull requests as created (number, title, body,
// base, head.ref, draft), in every dialect.
func (s *Server) Pulls(repo string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prs[repo]
}

// head is the PR's head object as GitHub returns it: the branch and the
// commit it points to on the remote.
func (s *Server) head(repo, ref string) map[string]any {
	sha, _ := exec.Command("git", "-C", s.bares[repo], "rev-parse", "refs/heads/"+ref).Output()
	return map[string]any{"ref": ref, "sha": strings.TrimSpace(string(sha))}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/_control/") {
		s.control(w, r)
		return
	}
	s.holdCreate(r)
	s.holdGet(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	auth := "Bearer " + Token
	if s.kind == "forgejo" {
		auth = "token " + Token
	}
	if r.Header.Get("Authorization") != auth {
		w.WriteHeader(401)
		w.Write([]byte(`{"message":"Bad credentials"}`))
		return
	}
	if r.URL.Path == "/user" {
		json.NewEncoder(w).Encode(map[string]string{"login": User, "username": User})
		return
	}
	switch s.kind {
	case "gitlab":
		s.gitlab(w, r)
	case "forgejo":
		s.forgejo(w, r)
	default:
		s.github(w, r)
	}
}

func notFound(w http.ResponseWriter) {
	w.WriteHeader(404)
	w.Write([]byte(`{"message":"Not Found"}`))
}

// countsGetPR reports whether a GET reads one pull request (GetPR): its
// last path segment is the pull request's number under "pulls" or
// "merge_requests" (GitHub, Forgejo, GitLab).
func countsGetPR(path string) bool {
	seg := strings.Split(strings.Trim(path, "/"), "/")
	if len(seg) < 2 {
		return false
	}
	last := seg[len(seg)-1]
	if last == "" || last[0] < '0' || last[0] > '9' {
		return false
	}
	return seg[len(seg)-2] == "pulls" || seg[len(seg)-2] == "merge_requests"
}

// GetPRRequests counts the requests that read one pull request (GetPR).
func (s *Server) GetPRRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gets
}

func (s *Server) github(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/repos/"+Owner+"/"), "/")
	if len(parts) == 4 && parts[1] == "commits" {
		if s.noChecks {
			forbidden(w)
			return
		}
		runs := []map[string]any{}
		switch s.checks {
		case "pending":
			runs = append(runs, map[string]any{"status": "in_progress"})
		case "success", "failure":
			runs = append(runs, map[string]any{"status": "completed", "conclusion": s.checks})
		}
		if parts[3] == "check-runs" {
			json.NewEncoder(w).Encode(map[string]any{"total_count": len(runs), "check_runs": runs})
		} else {
			json.NewEncoder(w).Encode(map[string]any{"state": "pending", "total_count": 0})
		}
		return
	}
	if len(parts) == 1 && parts[0] != "" && r.Method == "GET" {
		s.repoInfo(w, parts[0])
		return
	}
	if len(parts) == 3 && parts[1] == "compare" && r.Method == "GET" {
		from, to, _ := strings.Cut(parts[2], "...")
		s.compare(w, parts[0], from, to)
		return
	}
	if len(parts) > 2 && parts[1] == "branches" && r.Method == "GET" {
		s.branch(w, parts[0], strings.Join(parts[2:], "/"))
		return
	}
	if len(parts) < 2 || parts[1] != "pulls" {
		notFound(w)
		return
	}
	repo := parts[0]
	switch {
	case len(parts) == 2 && r.Method == "GET":
		out := []map[string]any{}
		for _, p := range s.prs[repo] {
			q := r.URL.Query()
			if Owner+":"+p["head"].(map[string]any)["ref"].(string) == q.Get("head") && (q.Get("base") == "" || p["base"] == q.Get("base")) {
				out = append(out, p)
			}
		}
		json.NewEncoder(w).Encode(out)
	case len(parts) == 2 && r.Method == "POST":
		var in map[string]any
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &in)
		n := len(s.prs[repo]) + 1
		p := map[string]any{"number": n, "html_url": fmt.Sprintf("https://gh.test/%s/%s/pull/%d", Owner, repo, n), "state": "open",
			"head": s.head(repo, in["head"].(string)), "base": in["base"], "title": in["title"], "body": in["body"], "draft": in["draft"] == true}
		s.prs[repo] = append(s.prs[repo], p)
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(p)
	case len(parts) == 3:
		var pr map[string]any
		for _, p := range s.prs[repo] {
			if fmt.Sprint(p["number"]) == parts[2] {
				pr = p
			}
		}
		if pr == nil {
			notFound(w)
			return
		}
		if r.Method == "PATCH" {
			var in map[string]any
			b, _ := io.ReadAll(r.Body)
			json.Unmarshal(b, &in)
			pr["body"] = in["body"]
		}
		out := map[string]any{}
		for k, v := range pr {
			out[k] = v
		}
		out["head"] = s.head(repo, pr["head"].(map[string]any)["ref"].(string))
		out["mergeable"], out["mergeable_state"] = true, "clean"
		if s.unmergeable {
			out["mergeable"], out["mergeable_state"] = false, "dirty"
		}
		if pr["draft"] == true {
			out["mergeable_state"] = "draft"
		}
		if s.merged {
			out["state"], out["merged_at"] = "closed", "2026-12-02T10:00:00Z"
		}
		json.NewEncoder(w).Encode(out)
	default:
		w.WriteHeader(405)
	}
}

// Open records a pull request as if someone opened it outside sulky.
func (s *Server) Open(repo, head, base, title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.create(repo, "https://forge.test/"+repo+"/pull/%d", head, base, title, "", false)
}

// find returns the repo's pull request with the number, or nil.
func (s *Server) find(repo, number string) map[string]any {
	for _, p := range s.prs[repo] {
		if fmt.Sprint(p["number"]) == number {
			return p
		}
	}
	return nil
}

// create records a pull request; draft says whether the title makes it one.
func (s *Server) create(repo, url, head, base, title, body string, draft bool) map[string]any {
	n := len(s.prs[repo]) + 1
	p := map[string]any{"number": n, "html_url": fmt.Sprintf(url, n), "state": "open",
		"head": s.head(repo, head), "base": base, "title": title, "body": body, "draft": draft}
	s.prs[repo] = append(s.prs[repo], p)
	return p
}

func decode(r *http.Request) map[string]any {
	var in map[string]any
	b, _ := io.ReadAll(r.Body)
	json.Unmarshal(b, &in)
	return in
}

func str(v any) string { s, _ := v.(string); return s }

// gitlab serves /projects/<path>/merge_requests…, /pipelines and the
// project's path as one URL-encoded segment; the repo is its last part.
func (s *Server) gitlab(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	if len(parts) == 2 && parts[0] == "projects" && r.Method == "GET" {
		path, _ := url.PathUnescape(parts[1])
		s.repoInfo(w, path[strings.LastIndex(path, "/")+1:])
		return
	}
	if len(parts) < 3 || parts[0] != "projects" {
		notFound(w)
		return
	}
	path, _ := url.PathUnescape(parts[1])
	repo := path[strings.LastIndex(path, "/")+1:]
	mr := func(p map[string]any) map[string]any {
		state := "opened"
		if s.merged {
			state = "merged"
		}
		status := "mergeable"
		switch {
		case p["draft"] == true:
			status = "draft_status"
		case s.unmergeable:
			status = "conflict"
		}
		head := s.head(repo, p["head"].(map[string]any)["ref"].(string))
		return map[string]any{"iid": p["number"], "web_url": p["html_url"], "state": state, "title": p["title"], "description": p["body"],
			"draft": p["draft"], "sha": head["sha"], "source_branch": head["ref"], "target_branch": p["base"],
			"detailed_merge_status": status, "has_conflicts": s.unmergeable}
	}
	if len(parts) == 4 && parts[2] == "repository" && parts[3] == "compare" && r.Method == "GET" {
		s.compare(w, repo, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		return
	}
	if len(parts) == 5 && parts[2] == "repository" && parts[3] == "branches" && r.Method == "GET" {
		b, _ := url.PathUnescape(parts[4])
		s.branch(w, repo, b)
		return
	}
	switch {
	case parts[2] == "pipelines" && s.noChecks:
		forbidden(w)
	case parts[2] == "pipelines":
		out := []map[string]any{}
		if s.checks != "" {
			st := map[string]string{"pending": "running", "success": "success", "failure": "failed"}[s.checks]
			out = append(out, map[string]any{"id": 7, "status": st, "source": "push", "sha": r.URL.Query().Get("sha")})
		}
		json.NewEncoder(w).Encode(out)
	case parts[2] != "merge_requests":
		notFound(w)
	case len(parts) == 3 && r.Method == "GET":
		q := r.URL.Query()
		out := []map[string]any{}
		for _, p := range s.prs[repo] {
			if p["head"].(map[string]any)["ref"] == q.Get("source_branch") && p["base"] == q.Get("target_branch") && (!s.merged || q.Get("state") != "opened") {
				out = append(out, mr(p))
			}
		}
		json.NewEncoder(w).Encode(out)
	case len(parts) == 3 && r.Method == "POST":
		in := decode(r)
		title := str(in["title"])
		p := s.create(repo, "https://gl.test/"+path+"/-/merge_requests/%d", str(in["source_branch"]), str(in["target_branch"]), title, str(in["description"]),
			strings.HasPrefix(strings.ToLower(title), "draft:"))
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(mr(p))
	case len(parts) == 4:
		p := s.find(repo, parts[3])
		if p == nil {
			notFound(w)
			return
		}
		if r.Method == "PUT" {
			p["body"] = decode(r)["description"]
		}
		json.NewEncoder(w).Encode(mr(p))
	default:
		w.WriteHeader(405)
	}
}

// forgejo serves /repos/acme/<repo>/pulls… and the combined commit status.
func (s *Server) forgejo(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/repos/"+Owner+"/"), "/")
	if len(parts) == 4 && parts[1] == "commits" && parts[3] == "status" {
		if s.noChecks {
			forbidden(w)
			return
		}
		st := map[string]any{"state": "", "total_count": 0}
		if s.checks != "" {
			st = map[string]any{"state": s.checks, "total_count": 1}
		}
		json.NewEncoder(w).Encode(st)
		return
	}
	if len(parts) == 1 && parts[0] != "" && r.Method == "GET" {
		s.repoInfo(w, parts[0])
		return
	}
	if len(parts) == 3 && parts[1] == "compare" && r.Method == "GET" {
		from, to, _ := strings.Cut(parts[2], "...")
		s.compare(w, parts[0], from, to)
		return
	}
	if len(parts) > 2 && parts[1] == "branches" && r.Method == "GET" {
		s.branch(w, parts[0], strings.Join(parts[2:], "/"))
		return
	}
	if len(parts) < 2 || parts[1] != "pulls" {
		notFound(w)
		return
	}
	repo := parts[0]
	pr := func(p map[string]any) map[string]any {
		head := s.head(repo, p["head"].(map[string]any)["ref"].(string))
		out := map[string]any{"number": p["number"], "html_url": p["html_url"], "state": "open", "title": p["title"], "body": p["body"],
			"draft": p["draft"], "head": head, "base": map[string]any{"ref": p["base"]}, "mergeable": !s.unmergeable, "merged": s.merged}
		if s.merged {
			out["state"] = "closed"
		}
		return out
	}
	switch {
	case len(parts) == 2 && r.Method == "GET":
		out := []map[string]any{}
		if r.URL.Query().Get("page") == "1" && !s.merged {
			for _, p := range s.prs[repo] {
				out = append(out, pr(p))
			}
		}
		json.NewEncoder(w).Encode(out)
	case len(parts) == 2 && r.Method == "POST":
		in := decode(r)
		title := str(in["title"])
		up := strings.ToUpper(title)
		p := s.create(repo, "https://fj.test/"+Owner+"/"+repo+"/pulls/%d", str(in["head"]), str(in["base"]), title, str(in["body"]),
			strings.HasPrefix(up, "WIP:") || strings.HasPrefix(up, "[WIP]"))
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(pr(p))
	case len(parts) == 3:
		p := s.find(repo, parts[2])
		if p == nil {
			notFound(w)
			return
		}
		if r.Method == "PATCH" {
			p["body"] = decode(r)["body"]
		}
		json.NewEncoder(w).Encode(pr(p))
	default:
		w.WriteHeader(405)
	}
}

// Control is what a test in another process may do, without the token:
//
//	POST /_control/checks    {"state": "pending" | "success" | "failure" | ""}
//	POST /_control/merged    {"merged": true}
//	POST /_control/mergeable {"unmergeable": true}
//	POST /_control/draft     {"repo": "site", "number": 1, "draft": true}
//	POST /_control/bare      {"repo": "site", "path": "/tmp/…/origin.git"}
//	POST /_control/default_branch {"repo": "site", "branch": "trunk"}
//	POST /_control/branch_tip {"repo": "site", "branch": "main", "sha": "<commit>"}
//	POST /_control/compare   {"repo": "site", "from": "<commit>", "to": "<commit>", "count": 3}
//	POST /_control/delay     {"ms": 1500}  holds every request that creates a pull request
//	                         for that long (0 turns it off)
//	GET  /_control/pulls?repo=site   → the pull requests as Pulls returns them
const Control = "/_control/"

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var in struct {
		State       string `json:"state"`
		Merged      bool   `json:"merged"`
		Unmergeable bool   `json:"unmergeable"`
		Repo        string `json:"repo"`
		Number      int    `json:"number"`
		Draft       bool   `json:"draft"`
		Path        string `json:"path"`
		Branch      string `json:"branch"`
		SHA         string `json:"sha"`
		From        string `json:"from"`
		To          string `json:"to"`
		Count       int    `json:"count"`
		MS          int    `json:"ms"`
	}
	if r.Method == "POST" {
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &in); err != nil {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"message":%q}`, err.Error())
			return
		}
	}
	switch strings.TrimPrefix(r.URL.Path, Control) {
	case "checks":
		s.SetChecks(in.State)
	case "merged":
		s.SetMerged(in.Merged)
	case "mergeable":
		s.SetUnmergeable(in.Unmergeable)
	case "draft":
		s.SetDraft(in.Repo, in.Number, in.Draft)
	case "bare":
		s.SetBare(in.Repo, in.Path)
	case "default_branch":
		s.SetDefaultBranch(in.Repo, in.Branch)
	case "branch_tip":
		s.SetBranchTip(in.Repo, in.Branch, in.SHA)
	case "compare":
		s.SetCompare(in.Repo, in.From, in.To, in.Count)
	case "delay":
		s.SetDelay(time.Duration(in.MS) * time.Millisecond)
	case "pulls":
		pulls := s.Pulls(r.URL.Query().Get("repo"))
		if pulls == nil {
			pulls = []map[string]any{}
		}
		json.NewEncoder(w).Encode(pulls)
		return
	default:
		w.WriteHeader(404)
		return
	}
	w.Write([]byte("{}"))
}
