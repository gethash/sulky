package service

import (
	"bufio"
	"bytes"
	"context"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/testhook"
)

// SystemEnd is a moment the system ended every process of the person: a
// shutdown or restart, or their logout. A harness that died then did not
// fail; the machine took it down (docs/PROJECT.md §7.1).
type SystemEnd struct {
	At   int64  // unix ms
	Kind string // EndShutdown or EndLogout
}

const (
	EndShutdown = "shutdown"
	EndLogout   = "logout"
)

// An end of a session counts as one with the system when it falls within
// EndWindow before a SystemEnd or EndSlack after it. macOS takes the
// person's processes down a few seconds before it writes the record
// (one restart: harnesses at 08:56:28.5, logout at 31.3, shutdown at 31.6).
const (
	EndWindow = 120 * time.Second
	EndSlack  = 5 * time.Second
)

// EndedWith returns the system end that endMS (unix ms) belongs to: the
// nearest one whose window holds it.
func EndedWith(endMS int64, ends []SystemEnd) (SystemEnd, bool) {
	var best SystemEnd
	found := false
	for _, e := range ends {
		if endMS < e.At-EndWindow.Milliseconds() || endMS > e.At+EndSlack.Milliseconds() {
			continue
		}
		if !found || abs(e.At-endMS) < abs(best.At-endMS) {
			best, found = e, true
		}
	}
	return best, found
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// EndsSince is how far back SystemEnds looks.
const EndsSince = 30 * 24 * time.Hour

// SystemEnds returns the shutdowns and the person's logouts of the last 30
// days, oldest first; nothing where the system does not say (when its log
// cannot be read). macOS keeps both in its system log; Linux keeps
// shutdowns in /var/log/wtmp (wtmp.go) and logouts there are left out: with
// linger a logout ends nothing. For tests only, SULKY_TEST_SYSTEM_ENDS
// lists them instead ("shutdown@<unix ms>, logout@<unix ms>"; empty for
// none), so no test depends on the machine's own history.
func SystemEnds(ctx context.Context) []SystemEnd {
	if fake, ok := testhook.Lookup("SULKY_TEST_SYSTEM_ENDS"); ok {
		return parseFakeEnds(fake)
	}
	name := ""
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return systemEnds(ctx, name)
}

func parseFakeEnds(s string) []SystemEnd {
	var out []SystemEnd
	for _, f := range strings.Split(s, ",") {
		kind, at, ok := strings.Cut(strings.TrimSpace(f), "@")
		ms, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || (kind != EndShutdown && kind != EndLogout) {
			continue
		}
		out = append(out, SystemEnd{At: ms, Kind: kind})
	}
	return out
}

// utmpx record types (<utmpx.h>).
const (
	utDeadProcess  = 8
	utShutdownTime = 11
)

var rawKey = regexp.MustCompile(`\[([A-Za-z_.]+) ([^\]]*)\]`)

// parseUtmpx reads the utmpx records macOS keeps in its system log, one per
// line of `syslog -F raw`: "[ut_type 11] [ut_tv.tv_sec 1796889391]
// [ut_tv.tv_usec 584309] …". A shutdown counts; a dead process counts as a
// logout only when it is the person's session on the console (a terminal's
// tty ends all the time).
func parseUtmpx(raw []byte, person string) []SystemEnd {
	var out []SystemEnd
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		kv := map[string]string{}
		for _, m := range rawKey.FindAllStringSubmatch(sc.Text(), -1) {
			kv[m[1]] = m[2]
		}
		typ, err := strconv.Atoi(kv["ut_type"])
		if err != nil {
			continue
		}
		var kind string
		switch {
		case typ == utShutdownTime:
			kind = EndShutdown
		case typ == utDeadProcess && kv["ut_line"] == "console" && person != "" && kv["ut_user"] == person:
			kind = EndLogout
		default:
			continue
		}
		sec, err := strconv.ParseInt(kv["ut_tv.tv_sec"], 10, 64)
		if err != nil || sec <= 0 {
			continue
		}
		usec, _ := strconv.ParseInt(kv["ut_tv.tv_usec"], 10, 64)
		out = append(out, SystemEnd{At: sec*1000 + usec/1000, Kind: kind})
	}
	return out
}
