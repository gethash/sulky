package api

import (
	"testing"
	"time"
)

func TestParseAge(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	for in, want := range map[string]time.Duration{
		"0d": 0, "1d": day, "14d": 14 * day, "090d": 90 * day, "106751d": 106751 * day,
		"36h": 36 * time.Hour, "90m": 90 * time.Minute, "1.5h": 90 * time.Minute,
	} {
		if got, err := ParseAge(in); err != nil || got != want {
			t.Errorf("ParseAge(%q) = %v, %v, want %v", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "d", "-1d", "-12h", "+1d", " 1d", "1 d", "0.5d", "1.5d", "0oopsd", "1weekd", "1d2d",
		"106752d", "213504d", "18446744073709551616d",
	} {
		if got, err := ParseAge(in); err == nil {
			t.Errorf("accepted %q as %v", in, got)
		}
	}
}
