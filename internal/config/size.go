package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseSize reads a size in bytes: plain digits, or a number with a unit
// (KB, MB, GB, TB; also K, M, G, T or KiB…, all powers of 1024, any case),
// such as "512KB" or "1GB". A size is at least 1 byte.
func ParseSize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	unit := int64(1)
	for _, u := range []struct {
		suffix string
		mult   int64
	}{{"TIB", 1 << 40}, {"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10}, {"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10},
		{"T", 1 << 40}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}} {
		if v, ok := strings.CutSuffix(t, u.suffix); ok {
			t, unit = strings.TrimSpace(v), u.mult
			break
		}
	}
	n, err := strconv.ParseUint(t, 10, 63)
	if err != nil || n == 0 || n > uint64(math.MaxInt64/unit) {
		return 0, fmt.Errorf("invalid size %q (e.g. 512KB, 200MB, 1GB)", s)
	}
	return int64(n) * unit, nil
}

// validateUploads reports the upload limits that do not parse.
func (d Daemon) validateUploads() []string {
	var errs []string
	for _, k := range []struct{ key, val string }{{"upload_max", d.UploadMax}, {"upload_quota", d.UploadQuota}} {
		if k.val == "" {
			continue
		}
		if _, err := ParseSize(k.val); err != nil {
			errs = append(errs, fmt.Sprintf("daemon.%s: %v", k.key, err))
		}
	}
	if d.UploadKeep != "" {
		if _, err := ParseAge(d.UploadKeep); err != nil {
			errs = append(errs, fmt.Sprintf("daemon.upload_keep: %v", err))
		}
	}
	return errs
}
