package forgetest_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/forge/forgetest"
)

func call(t *testing.T, method, url, body string, token bool) (int, map[string]any, []map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if token {
		req.Header.Set("Authorization", "Bearer "+forgetest.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	var obj map[string]any
	var list []map[string]any
	if bytes.HasPrefix(bytes.TrimSpace(buf.Bytes()), []byte("[")) {
		json.Unmarshal(buf.Bytes(), &list)
	} else {
		json.Unmarshal(buf.Bytes(), &obj)
	}
	return resp.StatusCode, obj, list
}

// TestControl: the control endpoints need no token and steer what the
// GitHub endpoints report; the GitHub endpoints refuse a missing token.
func TestControl(t *testing.T) {
	srv := httptest.NewServer(forgetest.New())
	defer srv.Close()
	repos := "/repos/" + forgetest.Owner + "/site"

	if code, _, _ := call(t, "GET", srv.URL+"/user", "", false); code != 401 {
		t.Fatalf("without token: %d", code)
	}
	if _, u, _ := call(t, "GET", srv.URL+"/user", "", true); u["login"] != forgetest.User {
		t.Fatalf("user: %v", u)
	}

	code, pr, _ := call(t, "POST", srv.URL+repos+"/pulls", `{"head":"sulky/a","base":"main","title":"T","body":"B"}`, true)
	if code != 201 || pr["number"] != 1.0 {
		t.Fatalf("create: %d %v", code, pr)
	}
	if _, _, pulls := call(t, "GET", srv.URL+forgetest.Control+"pulls?repo=site", "", false); len(pulls) != 1 || pulls[0]["title"] != "T" {
		t.Fatalf("control pulls: %v", pulls)
	}
	if _, _, none := call(t, "GET", srv.URL+forgetest.Control+"pulls?repo=other", "", false); none == nil || len(none) != 0 {
		t.Fatalf("control pulls of an unknown repo: %v", none)
	}

	get := func() map[string]any {
		_, p, _ := call(t, "GET", srv.URL+repos+"/pulls/1", "", true)
		return p
	}
	if p := get(); p["mergeable"] != true || p["mergeable_state"] != "clean" || p["state"] != "open" {
		t.Fatalf("fresh pull request: %v", p)
	}
	call(t, "POST", srv.URL+forgetest.Control+"draft", `{"repo":"site","number":1,"draft":true}`, false)
	if p := get(); p["mergeable_state"] != "draft" {
		t.Fatalf("draft: %v", p)
	}
	call(t, "POST", srv.URL+forgetest.Control+"draft", `{"repo":"site","number":1,"draft":false}`, false)
	call(t, "POST", srv.URL+forgetest.Control+"mergeable", `{"unmergeable":true}`, false)
	if p := get(); p["mergeable"] != false || p["mergeable_state"] != "dirty" {
		t.Fatalf("unmergeable: %v", p)
	}
	call(t, "POST", srv.URL+forgetest.Control+"merged", `{"merged":true}`, false)
	if p := get(); p["state"] != "closed" || p["merged_at"] == nil {
		t.Fatalf("merged: %v", p)
	}

	if code, _, _ := call(t, "GET", srv.URL+repos+"/branches/main", "", true); code != 404 {
		t.Fatalf("a branch nobody set: %d", code)
	}
	call(t, "POST", srv.URL+forgetest.Control+"branch_tip", `{"repo":"site","branch":"main","sha":"abc123"}`, false)
	if _, b, _ := call(t, "GET", srv.URL+repos+"/branches/main", "", true); b["commit"].(map[string]any)["sha"] != "abc123" {
		t.Fatalf("branch tip: %v", b)
	}

	if code, _, _ := call(t, "GET", srv.URL+repos+"/compare/aaa1...bbb2", "", true); code != 404 {
		t.Fatalf("a comparison nobody set: %d", code)
	}
	call(t, "POST", srv.URL+forgetest.Control+"compare", `{"repo":"site","from":"aaa1","to":"bbb2","count":4}`, false)
	if _, b, _ := call(t, "GET", srv.URL+repos+"/compare/aaa1...bbb2", "", true); b["ahead_by"] != 4.0 {
		t.Fatalf("compare: %v", b)
	}

	checks := func() map[string]any {
		_, c, _ := call(t, "GET", srv.URL+repos+"/commits/abc/check-runs", "", true)
		return c
	}
	if c := checks(); c["total_count"] != 0.0 {
		t.Fatalf("checks before any: %v", c)
	}
	call(t, "POST", srv.URL+forgetest.Control+"checks", `{"state":"success"}`, false)
	if c := checks(); c["total_count"] != 1.0 || c["check_runs"].([]any)[0].(map[string]any)["conclusion"] != "success" {
		t.Fatalf("checks after success: %v", c)
	}
	if code, _, _ := call(t, "POST", srv.URL+forgetest.Control+"checks", `nonsense`, false); code != 400 {
		t.Fatalf("bad control body: %d", code)
	}
	if code, _, _ := call(t, "GET", srv.URL+forgetest.Control+"nothing", "", false); code != 404 {
		t.Fatalf("unknown control: %d", code)
	}
}

// TestBinary: fakegh prints its URL first, serves the fake, and ends when
// its stdin closes.
func TestBinary(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "fakegh")
	if out, err := exec.Command("go", "build", "-o", bin, "./fakegh").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	url, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("first line %q: %v", url, err)
	}
	url = strings.TrimSpace(url)
	if _, u, _ := call(t, "GET", url+"/user", "", true); u["login"] != forgetest.User {
		t.Fatalf("user over the binary: %v", u)
	}
	call(t, "POST", url+forgetest.Control+"checks", `{"state":"pending"}`, false)
	if _, c, _ := call(t, "GET", url+"/repos/"+forgetest.Owner+"/x/commits/abc/check-runs", "", true); c["total_count"] != 1.0 {
		t.Fatalf("checks over the binary: %v", c)
	}
	stdin.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("fakegh did not end when stdin closed")
	}
}

// TestDelay: the delay holds the request that creates a pull request in
// every dialect, counts it while it is held, and leaves reads alone.
func TestDelay(t *testing.T) {
	const delay = 300 * time.Millisecond
	for _, c := range []struct{ kind, path, body string }{
		{"github", "/repos/" + forgetest.Owner + "/site/pulls", `{"head":"a","base":"main","title":"T"}`},
		{"forgejo", "/repos/" + forgetest.Owner + "/site/pulls", `{"head":"a","base":"main","title":"T"}`},
		{"gitlab", "/projects/acme%2Fsite/merge_requests", `{"source_branch":"a","target_branch":"main","title":"T"}`},
	} {
		t.Run(c.kind, func(t *testing.T) {
			fake := forgetest.NewForge(c.kind)
			srv := httptest.NewServer(fake)
			defer srv.Close()
			if code, _, _ := call(t, "POST", srv.URL+forgetest.Control+"delay", `{"ms":300}`, false); code != 200 {
				t.Fatalf("delay control: %d", code)
			}
			token := "Bearer " + forgetest.Token
			if c.kind == "forgejo" {
				token = "token " + forgetest.Token
			}
			done := make(chan int, 1)
			start := time.Now()
			go func() {
				req, _ := http.NewRequest("POST", srv.URL+c.path, strings.NewReader(c.body))
				req.Header.Set("Authorization", token)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					done <- 0
					return
				}
				resp.Body.Close()
				done <- resp.StatusCode
			}()
			deadline := time.Now().Add(10 * time.Second)
			for fake.CreateRequests() == 0 {
				if time.Now().After(deadline) {
					t.Fatal("the create request never arrived")
				}
				time.Sleep(5 * time.Millisecond)
			}
			// A read is not held while the create is.
			code, _, _ := call(t, "GET", srv.URL+forgetest.Control+"pulls?repo=site", "", false)
			select {
			case <-done:
				t.Fatal("the create was answered before the read")
			default:
			}
			if code != 200 {
				t.Fatalf("a read during the delay: %d", code)
			}
			if code := <-done; code != 201 {
				t.Fatalf("create: %d", code)
			}
			if took := time.Since(start); took < delay {
				t.Fatalf("create answered after %v, want at least %v", took, delay)
			}
			if n := len(fake.Pulls("site")); n != 1 {
				t.Fatalf("pulls: %d", n)
			}
			call(t, "POST", srv.URL+forgetest.Control+"delay", `{"ms":0}`, false)
			start = time.Now()
			req, _ := http.NewRequest("POST", srv.URL+c.path, strings.NewReader(c.body))
			req.Header.Set("Authorization", token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if took := time.Since(start); took >= delay {
				t.Fatalf("create with the delay off took %v", took)
			}
		})
	}
}
