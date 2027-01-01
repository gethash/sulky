// Package hostid derives the app-specific machine id sulky reports and
// compares, and the home directory of its user.
package hostid

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// machineIDAppKey is the message AppMachineID hashes under the machine id
// as the HMAC key; it names the derivation, so the value cannot be matched
// with other apps' ids. The app computes the same value from IOKit
// (SulkyKit's MachineID), so both must stay byte for byte the same.
const machineIDAppKey = "io.sulky.machine-id.v1"

// normalizeMachineID turns a raw machine id (Linux's machine-id file, the
// IOPlatformUUID line of ioreg on macOS) into the 16 bytes it stands for:
// space trimmed, lowercased, '-' removed, then exactly 32 hex characters.
// Anything else, "uninitialized" and all-zero bytes give nil.
func normalizeMachineID(raw string) []byte {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 16 {
		return nil
	}
	for _, c := range b {
		if c != 0 {
			return b
		}
	}
	return nil
}

// AppMachineID derives an app-specific id from the machine's raw id, like
// systemd's sd_id128_get_machine_app_specific: the raw id never leaves the
// machine and the value cannot be matched with other apps' ids.
func AppMachineID(raw string) string {
	b := normalizeMachineID(raw)
	if b == nil {
		return ""
	}
	mac := hmac.New(sha256.New, b)
	mac.Write([]byte(machineIDAppKey))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// ReadMachineID returns the machine's raw id: /etc/machine-id on Linux
// (falling back to /var/lib/dbus/machine-id), the IOPlatformUUID of ioreg
// on macOS. "" on any error.
func ReadMachineID(ctx context.Context, goos string) string {
	switch goos {
	case "linux":
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
			if b, err := os.ReadFile(p); err == nil {
				if s := strings.TrimSpace(string(b)); s != "" {
					return s
				}
			}
		}
		return ""
	case "darwin":
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			if _, v, ok := strings.Cut(line, `"IOPlatformUUID" = "`); ok {
				if id, _, ok := strings.Cut(v, `"`); ok && id != "" {
					return id
				}
			}
		}
	}
	return ""
}

var (
	identityOnce sync.Once
	identity     struct{ machineID, home string }
)

// Identity returns the machine's app-specific machine id and the home
// directory of its user, computed once and kept.
func Identity() (machineID, home string) {
	identityOnce.Do(func() {
		identity.machineID = AppMachineID(ReadMachineID(context.Background(), runtime.GOOS))
		identity.home, _ = os.UserHomeDir()
	})
	return identity.machineID, identity.home
}

// Remote tells whether a daemon runs on another machine: only a socket
// that was overridden (--socket, $SULKY_SOCKET) can lead elsewhere, and
// then differing ids say so. Fail closed: a missing id on either side
// counts as remote, so no client takes the daemon's files for its own.
func Remote(overridden bool, daemonID, localID string) bool {
	if !overridden {
		return false
	}
	return daemonID == "" || localID == "" || daemonID != localID
}
