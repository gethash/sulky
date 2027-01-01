package service

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// systemEnds reads the utmpx records of the last 30 days from the system
// log (`syslog -F raw`); nothing when it cannot be read. syslog(1) is
// deprecated but the only way to these records without cgo.
func systemEnds(ctx context.Context, person string) []SystemEnd {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/syslog", "-F", "raw",
		"-k", "Facility", "com.apple.system.utmpx", "-k", "Time", "ge", fmt.Sprintf("-%dd", int(EndsSince/(24*time.Hour)))).Output()
	if err != nil {
		return nil
	}
	return parseUtmpx(out, person)
}
