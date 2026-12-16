package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/service"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/supervisor"
)

func TestSummarizeAndInbox(t *testing.T) {
	p := store.Project{ID: "p", Name: "P"}
	q := store.Project{ID: "q", Name: "Q"}
	sess := func(id, state string, since int64) *store.Session {
		return &store.Session{ID: id, State: state, StateSince: since}
	}
	rows := []store.BoardRow{
		{Project: p, Workspace: store.Workspace{ProjectID: "p", Name: "main"}, Session: sess("a", attention.Running, 1)},
		{Project: p, Workspace: store.Workspace{ProjectID: "p", Name: "x"}, Session: sess("b", attention.NeedsApproval, 5)},
		{Project: p, Workspace: store.Workspace{ProjectID: "p", Name: "y"}, Session: sess("c", attention.AwaitingInput, 2)},
		{Project: q, Workspace: store.Workspace{ProjectID: "q", Name: "main"}},
		{Project: q, Workspace: store.Workspace{ID: "q-vpn", ProjectID: "q", Name: "vpn", State: store.WSError, StateDetail: "setup failed (exit 7)"}},
		// setup rerun under a waiting session, and failed: both wait
		{Project: q, Workspace: store.Workspace{ID: "q-db", ProjectID: "q", Name: "db", State: store.WSError, StateDetail: "setup failed (exit 1)"}, Session: sess("d", attention.NeedsApproval, 9)},
	}
	sum := summarize([]store.Project{p, q}, rows, nil, config.Sidebar{})
	if len(sum) != 2 || sum[0].ID != "p" || sum[0].State != attention.NeedsApproval || sum[0].Inbox != 2 || sum[0].Counts[attention.Running] != 1 {
		t.Fatalf("summary p: %+v", sum)
	}
	// A failed setup waits for a person: it counts in the project's rollup.
	if sum[1].ID != "q" || sum[1].Inbox != 3 || sum[1].State != attention.NeedsApproval || sum[1].Label != "1 approval · 2 setup failed" {
		t.Fatalf("summary q: %+v", sum[1])
	}
	in := inbox(rows, func(wsID string) int64 { return map[string]int64{"q-vpn": 5, "q-db": 6}[wsID] })
	// A failed setup comes right after errors, before the waiting session.
	if len(in) != 5 || in[0].SessionID != "b" || in[1].SessionID != "d" || in[2].State != attention.SetupFailed || in[4].SessionID != "c" || in[0].Workspace != "p/x" {
		t.Fatalf("inbox order: %+v", in)
	}
	if s := in[2]; s.Workspace != "q/vpn" || s.Since != 5 || s.LastError != "setup failed (exit 7)" || s.SessionID != "" {
		t.Fatalf("setup entry: %+v", s)
	}
}

// A planner inside a wait holds back the entries of the workspaces it
// started that it waits for and whose turn ended: not those of another
// planner's, not one that waits for an approval, not a stopped one, and
// none once the wait is over. They still count in the project's state.
func TestWaitedOn(t *testing.T) {
	p := store.Project{ID: "shop", Name: "shop"}
	sess := func(id, state string) *store.Session {
		return &store.Session{ID: id, State: state, StateSince: 1, LastSummary: "done"}
	}
	ws := func(id, name, by string) store.Workspace {
		return store.Workspace{ID: id, ProjectID: "shop", Name: name, SpawnedByWorkspace: by}
	}
	rows := []store.BoardRow{
		{Project: p, Workspace: ws("w-plan", "plan", ""), Session: sess("plan", attention.Running)},
		{Project: p, Workspace: ws("w-tax", "tax-tests", "shop/plan"), Session: sess("tax", attention.AwaitingInput)},
		{Project: p, Workspace: ws("w-docs", "docs", "shop/plan"), Session: sess("docs", attention.AwaitingInput)},
		{Project: p, Workspace: ws("w-ask", "ask", "shop/plan"), Session: sess("ask", attention.NeedsApproval)},
		{Project: p, Workspace: ws("w-gone", "gone", "shop/plan"), Session: &store.Session{ID: "gone", State: attention.AwaitingInput, EndedAt: 5}},
		{Project: p, Workspace: ws("w-other", "other", "shop/other-plan"), Session: sess("other", attention.AwaitingInput)},
		{Project: p, Workspace: ws("w-mine", "mine", ""), Session: sess("mine", attention.AwaitingInput)},
	}
	held := func(waits ...supervisor.Wait) string {
		var ids []string
		for id := range waitedOn(rows, waits) {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return strings.Join(ids, ",")
	}
	all := supervisor.Wait{SessionID: "plan", WorkspaceID: "w-plan", Cover: attention.WaitCover{All: true}}
	for _, c := range []struct {
		waits []supervisor.Wait
		want  string
	}{
		{nil, ""},
		{[]supervisor.Wait{all}, "docs,tax"},
		{[]supervisor.Wait{{SessionID: "plan", WorkspaceID: "w-plan", Cover: attention.WaitCover{Workspaces: []string{"tax-tests", "ask", "other"}}}}, "tax"},
		{[]supervisor.Wait{{SessionID: "x", WorkspaceID: "w-mine", Cover: attention.WaitCover{All: true}}}, ""},
	} {
		if got := held(c.waits...); got != c.want {
			t.Errorf("waits %+v: held back %q, want %q", c.waits, got, c.want)
		}
	}
	hidden := waitedOn(rows, []supervisor.Wait{all})
	var refs []string
	for _, e := range withoutWaitedOn(inbox(rows, func(string) int64 { return 0 }), hidden) {
		refs = append(refs, e.Workspace)
	}
	if got := strings.Join(refs, " "); got != "shop/ask shop/gone shop/other shop/mine" {
		t.Fatalf("inbox while the plan waits: %s", got)
	}
	sum := summarize([]store.Project{p}, rows, hidden, config.Sidebar{})
	if sum[0].Inbox != 4 || sum[0].Counts[attention.AwaitingInput] != 5 {
		t.Fatalf("counts while the plan waits: %+v", sum[0])
	}
}

func TestAgeParsing(t *testing.T) {
	for in, want := range map[string]time.Duration{"14d": 14 * 24 * time.Hour, "0d": 0, "36h": 36 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := api.ParseAge(in); err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "-1d", "-3h", "1w"} {
		if _, err := api.ParseAge(bad); err == nil {
			t.Errorf("ParseAge(%q) must fail", bad)
		}
	}
	for d, want := range map[time.Duration]string{3 * 24 * time.Hour: "3d", 30 * time.Hour: "30h", 45 * time.Minute: "45m"} {
		if got := roundAge(d); got != want {
			t.Errorf("roundAge(%v) = %s, want %s", d, got, want)
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := lastLines([]byte("a\r\n\n b \nc\nd\n"), 2); got != "c / d" {
		t.Errorf("lastLines: %q", got)
	}
	if got := lastLines(nil, 3); got != "" {
		t.Errorf("lastLines(nil): %q", got)
	}
	if got := prBody(store.Workspace{}, []string{"one", "two"}); got != "Commits:\n- one\n- two" {
		t.Errorf("prBody: %q", got)
	}
	if got := prBody(store.Workspace{}, nil); got != "" {
		t.Errorf("prBody empty: %q", got)
	}
	t.Setenv("SHELL", "/bin/bash")
	if got := shellCommand("echo hi"); len(got) != 3 || got[0] != "/bin/bash" || got[1] != "-lc" || got[2] != "echo hi" {
		t.Errorf("shellCommand: %v", got)
	}
	t.Setenv("SHELL", "")
	if got := shellCommand("x"); got[0] != "/bin/zsh" && got[0] != "/bin/sh" {
		t.Errorf("shellCommand without SHELL: %v", got)
	}
}

func TestCheckOwner(t *testing.T) {
	cases := []struct {
		owner  service.Owner
		loaded string
		status string
	}{
		{service.OwnerApp, "-", api.CheckOK},
		{service.OwnerApp, service.InstallLabel, api.CheckWarn},
		{service.OwnerInstall, "-", api.CheckOK},
		{service.OwnerInstall, service.AppLabel, api.CheckWarn},
		{service.OwnerInstall, service.DevAppLabel, api.CheckWarn},
		{service.OwnerManual, "-", api.CheckInfo},
	}
	for _, c := range cases {
		t.Setenv("SULKY_TEST_LAUNCHD", c.loaded)
		if it := checkOwner(c.owner); it.Status != c.status {
			t.Errorf("%s with %s loaded: %+v", c.owner, c.loaded, it)
		}
	}
}

func TestCheckLinger(t *testing.T) {
	if _, ok := checkLinger("darwin", service.OwnerInstall, "no"); ok {
		t.Error("no linger item on macOS")
	}
	if _, ok := checkLinger("linux", service.OwnerInstall, ""); ok {
		t.Error("no item when logind cannot tell")
	}
	for _, c := range []struct {
		owner  service.Owner
		linger string
		status string
	}{
		{service.OwnerInstall, "yes", api.CheckOK},
		{service.OwnerInstall, "no", api.CheckWarn},
		{service.OwnerManual, "no", api.CheckInfo},
	} {
		it, ok := checkLinger("linux", c.owner, c.linger)
		if !ok || it.Status != c.status || (c.linger == "no" && it.Fix != "loginctl enable-linger") {
			t.Errorf("%s with linger %s: %+v", c.owner, c.linger, it)
		}
	}
}

func TestCheckNotify(t *testing.T) {
	cfg := &config.Config{}
	if _, ok := checkNotify("darwin", cfg); ok {
		t.Error("macOS has Notification Center")
	}
	if it, ok := checkNotify("linux", cfg); !ok || it.Status != api.CheckInfo || !strings.Contains(it.Fix, "ntfy_url") {
		t.Errorf("linux without ntfy: %+v", it)
	}
	cfg.Notify.NtfyURL = "https://ntfy.sh/x"
	if it, _ := checkNotify("linux", cfg); it.Status != api.CheckOK {
		t.Errorf("linux with ntfy: %+v", it)
	}
}

func TestWorse(t *testing.T) {
	if worse(api.CheckInfo, api.CheckWarn) != api.CheckWarn || worse(api.CheckError, api.CheckOK) != api.CheckError {
		t.Fatal("worse")
	}
}

// A daemon in an app bundle puts its helper's folder at the end of the
// PATH of workspace scripts and shells.
func TestBundleHelperOnPath(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/sulky.app/Contents/Helpers/sulky": "/Applications/sulky.app/Contents/Helpers",
		"/tmp/x/Sulky Dev.app/Contents/Helpers/sulky":    "/tmp/x/Sulky Dev.app/Contents/Helpers",
		"/usr/local/bin/sulky":                           "",
		"/opt/homebrew/Cellar/sulky/1.0/bin/sulky":       "",
		"/tmp/Contents/Helpers/sulky":                    "",
		"/tmp/a.app/Contents/MacOS/sulky":                "",
	} {
		if got := bundleHelperDir(exe); got != want {
			t.Errorf("bundleHelperDir(%q) = %q, want %q", exe, got, want)
		}
	}
	h := "/A/sulky.app/Contents/Helpers"
	for _, c := range []struct{ in, want []string }{
		{[]string{"HOME=/h", "PATH=/usr/bin:/bin"}, []string{"HOME=/h", "PATH=/usr/bin:/bin:" + h}},
		{[]string{"PATH=" + h + ":/usr/bin"}, []string{"PATH=" + h + ":/usr/bin"}},
		{[]string{"PATH="}, []string{"PATH=" + h}},
		{[]string{"HOME=/h"}, []string{"HOME=/h", "PATH=" + h}},
	} {
		if got := appendPath(slices.Clone(c.in), h); !slices.Equal(got, c.want) {
			t.Errorf("appendPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := appendPath([]string{"PATH=/bin"}, ""); !slices.Equal(got, []string{"PATH=/bin"}) {
		t.Errorf("no helper dir: %q", got)
	}
}

// A daemon in an app bundle finds the app's executable, which posts its
// notifications as sulky.
func TestBundleAppExecutable(t *testing.T) {
	root := t.TempDir()
	mk := func(app string, files ...string) string {
		dir := filepath.Join(root, app, "Contents")
		for _, d := range []string{"Helpers", "MacOS"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(dir, "MacOS", f), nil, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(dir, "Helpers")
	}
	for _, c := range []struct {
		helpers, want string
	}{
		{mk("sulky.app", "Sulky", "other"), filepath.Join(root, "sulky.app/Contents/MacOS/Sulky")},
		{mk("Renamed.app", "Sulky"), filepath.Join(root, "Renamed.app/Contents/MacOS/Sulky")},
		{mk("two.app", "a", "b"), ""},
		{mk("empty.app"), ""},
		{"", ""},
	} {
		if got := bundleAppExecutable(c.helpers); got != c.want {
			t.Errorf("bundleAppExecutable(%q) = %q, want %q", c.helpers, got, c.want)
		}
	}
}
