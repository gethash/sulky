package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gethash/sulky/internal/paths"
)

// Shims are the processes of the shims a daemon under test started from a
// binary under dir (a Bins.Dir) with SULKY_HOME home: the session shim of
// each session in home's sessions folder (`sulky shim <id>`) and every
// terminal shim of home (`sulky tshim <home>/run/t/<spec>.json`).
//
// Shims ignore SIGTERM and outlive their daemon by design, so nothing ends
// them once a test's daemon is gone: a teardown has to find them itself,
// whether or not the daemon still runs. Matching on dir keeps the person's
// own sulky and other test runs out of it.
func Shims(dir, home string) []int {
	bin := "^" + regexp.QuoteMeta(dir+"/") + "[^ ]*"
	pats := []string{bin + " tshim " + regexp.QuoteMeta(filepath.Join(paths.Layout{Home: home}.RunDir(), "t")+"/")}
	if ents, err := os.ReadDir(paths.Layout{Home: home}.SessionsDir()); err == nil {
		for _, e := range ents {
			pats = append(pats, bin+" shim "+regexp.QuoteMeta(e.Name())+"$")
		}
	}
	var pids []int
	for _, p := range pats {
		pids = append(pids, pgrep("-f", p)...)
	}
	return pids
}

// KillShims ends the shims Shims finds, and with each everything it
// started, and waits until they are gone. It returns the commands it found
// running (empty when none), so a teardown can fail the test that left
// them, and the ones still there after the wait.
func KillShims(dir, home string) (found, survivors []string) {
	pids := Shims(dir, home)
	if len(pids) == 0 {
		return nil, nil
	}
	found = commands(pids)
	KillTree(pids...)
	for deadline := time.Now().Add(5 * time.Second); ; {
		left := Shims(dir, home)
		if len(left) == 0 {
			return found, nil
		}
		if time.Now().After(deadline) {
			return found, commands(left)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// KillTree SIGKILLs each process and all its descendants. A shim runs in a
// session of its own and starts its harness in a process group of its own
// (which may hold the harness's MCP servers): each process's group is
// killed as well. Descendants are collected first, as a killed shim's
// children are handed to init and no longer found under it.
func KillTree(pids ...int) {
	var all []int
	var walk func(int)
	walk = func(pid int) {
		all = append(all, pid)
		for _, c := range pgrep("-P", strconv.Itoa(pid)) {
			walk(c)
		}
	}
	for _, p := range pids {
		walk(p)
	}
	for _, p := range all {
		_ = syscall.Kill(-p, syscall.SIGKILL) // no such group unless p leads one
		_ = syscall.Kill(p, syscall.SIGKILL)
	}
}

func pgrep(args ...string) []int {
	out, _ := exec.Command("pgrep", args...).Output()
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// commands are the processes' pids and command lines, one per process.
func commands(pids []int) []string {
	var cmds []string
	for _, p := range pids {
		out, _ := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(p)).Output()
		cmds = append(cmds, strconv.Itoa(p)+" "+strings.TrimSpace(string(out)))
	}
	return cmds
}
