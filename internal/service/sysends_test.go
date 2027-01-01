package service

import (
	"context"
	"slices"
	"testing"
)

// Records as `syslog -F raw` printed them after a restart.
const rawUtmpx = `[ASLMessageID 24469] [Time 1796889387] [TimeNanoSec 764575000] [Level 5] [PID 45598] [UID 0] [GID 20] [ReadGID 80] [Host ws-berk] [Sender login] [Facility com.apple.system.utmpx] [Message DEAD_PROCESS: 45598 ttys014] [ut_user berk] [ut_id s014] [ut_line ttys014] [ut_pid 45598] [ut_type 8] [ut_tv.tv_sec 1796857595] [ut_tv.tv_usec 369543] [SenderMachUUID 7E109B6D-0444-3534-B1AA-259632BCC8D4] [ASLExpireTime 1828511787]
[ASLMessageID 24470] [Time 1796889391] [TimeNanoSec 319408000] [Level 5] [PID 82308] [UID 0] [GID 0] [ReadGID 80] [Host ws-berk] [Sender sessionlogoutd] [Facility com.apple.system.utmpx] [Message DEAD_PROCESS: 422 console] [ut_user berk] [ut_id 0x2f 0x00 0x01 0x01] [ut_line console] [ut_pid 422] [ut_type 8] [ut_tv.tv_sec 1796889391] [ut_tv.tv_usec 318059] [SenderMachUUID 0617B5D8-D9D5-3151-95A1-13E4D8E89D02] [ASLExpireTime 1828511791]
[ASLMessageID 24471] [Time 1796889391] [TimeNanoSec 584531000] [Level 5] [PID 82311] [UID 0] [GID 0] [ReadGID 80] [Host ws-berk] [Sender shutdown] [Facility com.apple.system.utmpx] [Message SHUTDOWN_TIME: 1796889391 584309] [ut_id 0x00 0x00 0x00 0x00] [ut_type 11] [ut_tv.tv_sec 1796889391] [ut_tv.tv_usec 584309] [SenderMachUUID 8C19D770-D013-316B-8832-D0A707AEB501] [ASLExpireTime 1828511791]
[ASLMessageID 24472] [Time 1796889413] [TimeNanoSec 369079000] [Level 5] [PID 0] [UID 0] [GID 0] [ReadGID 80] [Host ws-berk] [Sender bootlog] [Facility com.apple.system.utmpx] [Message BOOT_TIME 1796889413 369079] [ut_id 0x00 0x00 0x00 0x00] [ut_pid 1] [ut_type 2] [ut_tv.tv_sec 1796889413] [ut_tv.tv_usec 369079] [ASLExpireTime 1828511813]
not a record
`

func TestParseUtmpx(t *testing.T) {
	got := parseUtmpx([]byte(rawUtmpx), "berk")
	want := []SystemEnd{{At: 1796889391318, Kind: EndLogout}, {At: 1796889391584, Kind: EndShutdown}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Someone else's logout ends none of the person's sessions.
	if got := parseUtmpx([]byte(rawUtmpx), "other"); !slices.Equal(got, want[1:]) {
		t.Fatalf("other person: got %v", got)
	}
}

func TestSystemEndsFake(t *testing.T) {
	t.Setenv("SULKY_HOME", t.TempDir())
	t.Setenv("SULKY_TEST_SYSTEM_ENDS", "shutdown@1000, logout@2000,boot@3000,shutdown@x")
	want := []SystemEnd{{At: 1000, Kind: EndShutdown}, {At: 2000, Kind: EndLogout}}
	if got := SystemEnds(context.Background()); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	t.Setenv("SULKY_TEST_SYSTEM_ENDS", "")
	if got := SystemEnds(context.Background()); got != nil {
		t.Fatalf("empty knob: got %v", got)
	}
}

func TestEndedWith(t *testing.T) {
	const at = 1_000_000_000
	ends := []SystemEnd{{At: at, Kind: EndLogout}, {At: at + 300, Kind: EndShutdown}}
	for _, c := range []struct {
		end  int64
		ok   bool
		kind string
	}{
		{at - EndWindow.Milliseconds(), true, EndLogout},
		{at - EndWindow.Milliseconds() - 1, false, ""},
		{at - 3000, true, EndLogout},
		{at + 200, true, EndShutdown}, // nearer to the shutdown
		{at + 300 + EndSlack.Milliseconds(), true, EndShutdown},
		{at + 301 + EndSlack.Milliseconds(), false, ""},
	} {
		e, ok := EndedWith(c.end, ends)
		if ok != c.ok || e.Kind != c.kind {
			t.Errorf("end %d: got %v %v, want %v %s", c.end-at, e, ok, c.ok, c.kind)
		}
	}
	if _, ok := EndedWith(at, nil); ok {
		t.Error("no ends, no match")
	}
}
