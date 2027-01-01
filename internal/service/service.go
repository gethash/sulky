// Package service knows who starts the daemon. On macOS that is
// `sulky install` (a launchd agent in ~/Library/LaunchAgents) or the app (a
// launchd agent inside sulky.app, registered with SMAppService); exactly one
// of them may own the daemon: the daemon's lock would stop a second one,
// but launchd would keep restarting it. On Linux it is `sulky install` as a
// systemd user unit (docs/PROJECT.md §19). It also reads when the machine
// last shut down or the person logged out (SystemEnds), which ends every
// session with it.
package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/testhook"
)

// launchd labels of the two ways to start the daemon.
const (
	InstallLabel = "local.sulky.daemon"
	AppLabel     = "io.sulky.daemon" // bundle id io.sulky
	// DevAppLabel is the agent of a development build (bundle id
	// io.sulky.dev, signed ad hoc or with a Personal Team): it must count
	// as the app too, or `sulky install` would start a second agent next
	// to it.
	DevAppLabel = "io.sulky.dev.daemon"
)

// probeTimeout bounds each external command that asks the service manager
// or the login manager a question.
const probeTimeout = 5 * time.Second

// SystemdUnit is the systemd user unit `sulky install` writes on Linux.
// Loaded(InstallLabel) asks for it there.
const SystemdUnit = "sulky.service"

// AppLabels are the labels the app's agent may have.
var AppLabels = []string{AppLabel, DevAppLabel}

// Owner is what started the daemon.
type Owner string

const (
	OwnerInstall Owner = "install" // launchd agent or systemd user unit from `sulky install`
	OwnerApp     Owner = "app"     // launchd agent of sulky.app
	OwnerManual  Owner = "manual"  // a terminal, a test, another service manager
)

// Current tells who started this process.
func Current() Owner { return OwnerFrom(os.Getenv, readCgroup()) }

// OwnerFrom tells from the daemon's environment and its cgroup (the
// contents of /proc/self/cgroup, "" outside Linux) who started it. launchd
// sets XPC_SERVICE_NAME to the job's label; a shell inherits the variable
// from its terminal app, whose label is neither of ours. systemd sets
// INVOCATION_ID for every process it starts and runs it in the unit's
// cgroup; both must hold, so neither a shell in some other service nor a
// process the daemon started (in the same cgroup, but with a whitelisted
// environment) counts.
func OwnerFrom(getenv func(string) string, cgroup string) Owner {
	switch getenv("XPC_SERVICE_NAME") {
	case InstallLabel:
		return OwnerInstall
	case AppLabel, DevAppLabel:
		return OwnerApp
	}
	if getenv("INVOCATION_ID") != "" && UnitOf(cgroup) == SystemdUnit {
		return OwnerInstall
	}
	return OwnerManual
}

// UnitOf returns the systemd service a process runs in from its
// /proc/<pid>/cgroup, "" when it runs in none: the last element of the
// unified hierarchy's path ("0::/user.slice/user-1000.slice/
// user@1000.service/app.slice/sulky.service"), or of the name=systemd
// hierarchy under cgroup v1.
func UnitOf(cgroup string) string {
	for _, l := range strings.Split(cgroup, "\n") {
		parts := strings.SplitN(strings.TrimSpace(l), ":", 3)
		if len(parts) != 3 || (parts[1] != "" && parts[1] != "name=systemd") {
			continue
		}
		if base := path.Base(parts[2]); strings.HasSuffix(base, ".service") {
			return base
		}
	}
	return ""
}

func readCgroup() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	b, _ := os.ReadFile("/proc/self/cgroup")
	return string(b)
}

// Loaded reports whether a launchd job with label is loaded in the
// person's GUI domain; on Linux, for InstallLabel, whether the systemd
// user unit is active (the app's labels never are). Always false
// elsewhere. For tests only, SULKY_TEST_LAUNCHD lists the loaded labels
// instead (comma-separated, "-" for none), so no test depends on the
// person's own launchd agents or units.
func Loaded(label string) bool {
	if fake, ok := testhook.Lookup("SULKY_TEST_LAUNCHD"); ok {
		return slices.Contains(strings.Split(fake, ","), label)
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(ctx, "launchctl", "print", Domain()+"/"+label).Run() == nil
	case "linux":
		return label == InstallLabel && exec.CommandContext(ctx, "systemctl", "--user", "--quiet", "is-active", SystemdUnit).Run() == nil
	}
	return false
}

// AppLoaded reports whether an agent of the app (release or development
// build) is loaded.
func AppLoaded() bool { return slices.ContainsFunc(AppLabels, Loaded) }

// Domain is the person's launchd GUI domain (gui/<uid>).
func Domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

// Linger says whether systemd keeps the person's user manager, and with it
// the daemon and its sessions, running after their last login session
// ends (`loginctl enable-linger`): "yes", "no", or "" where it cannot be
// told (outside Linux, no logind). For tests only, SULKY_TEST_LINGER
// answers instead.
func Linger(ctx context.Context) string {
	if fake, ok := testhook.Lookup("SULKY_TEST_LINGER"); ok {
		return fake
	}
	if runtime.GOOS != "linux" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "loginctl", "show-user", fmt.Sprint(os.Getuid()), "--property=Linger", "--value").Output()
	if err != nil {
		return ""
	}
	return ParseLinger(string(out))
}

// ParseLinger reads the answer of `loginctl show-user <uid>
// --property=Linger --value`.
func ParseLinger(out string) string {
	switch strings.TrimSpace(out) {
	case "yes":
		return "yes"
	case "no":
		return "no"
	}
	return ""
}
