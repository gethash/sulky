package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ParseAge reads an age as the CLI, workspace.prune and archive_landed
// take it: whole days ("14d") or a Go duration ("36h", "90m"). Negative
// ages are refused.
func ParseAge(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		// A partial parse or an overflow can move a purge cutoff into the future.
		const day = 24 * time.Hour
		if n, err := strconv.ParseUint(days, 10, 64); err == nil && n <= uint64(math.MaxInt64/day) {
			return time.Duration(n) * day, nil
		}
	} else if v, err := time.ParseDuration(s); err == nil && v >= 0 {
		return v, nil
	}
	return 0, fmt.Errorf("invalid age %q (e.g. 14d, 36h)", s)
}
