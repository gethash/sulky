package api

import (
	"fmt"
	"strings"
	"time"
)

// ParseAge reads an age as the CLI and workspace.prune take it: whole
// days ("14d") or a Go duration ("36h", "90m"). Negative ages are refused.
func ParseAge(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		var n int
		if _, err := fmt.Sscanf(strings.TrimSuffix(s, "d"), "%d", &n); err == nil && n >= 0 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	v, err := time.ParseDuration(s)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid age %q (e.g. 14d, 36h)", s)
	}
	return v, nil
}
