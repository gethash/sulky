package main

import (
	"os"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/hostid"
	"github.com/gethash/sulky/internal/paths"
)

// daemonRemote tells whether the daemon the CLI talks to runs on another
// machine: the socket was overridden (--socket or $SULKY_SOCKET, a forward
// or a remote daemon) and its machine id differs from this machine's. The
// default socket is this machine's daemon, so no call is made. Fail closed:
// a missing id on either side counts as remote.
func daemonRemote() (remote bool, err error) {
	_, overridden, err := paths.ResolveSocket(socketFlag, os.Getenv)
	if err != nil {
		return false, err
	}
	if !overridden {
		return false, nil
	}
	var v api.VersionResult
	if err := call(api.MVersion, nil, &v); err != nil {
		return false, err
	}
	local, _ := hostid.Identity()
	return isRemote(true, v.MachineID, local), nil
}

// isRemote compares the daemon's machine id with this machine's: an
// overridden socket whose ids differ (or are missing) is another machine's
// daemon.
func isRemote(overridden bool, daemonID, localID string) bool {
	if !overridden {
		return false
	}
	return daemonID == "" || localID == "" || daemonID != localID
}
