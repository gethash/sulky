package api

import (
	"time"

	"github.com/gethash/sulky/internal/config"
)

// ParseAge reads an age as the CLI and workspace.prune take it: whole
// days ("14d") or a Go duration ("36h", "90m"). Negative ages are refused.
// The rule lives in config, which validates archive_landed with it.
func ParseAge(s string) (time.Duration, error) { return config.ParseAge(s) }
