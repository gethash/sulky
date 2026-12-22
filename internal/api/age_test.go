package api

import (
	"testing"
	"time"
)

// ParseAge is config.ParseAge; the age rule itself is tabled there.
func TestParseAge(t *testing.T) {
	t.Parallel()
	if got, err := ParseAge("14d"); err != nil || got != 14*24*time.Hour {
		t.Errorf("ParseAge(%q) = %v, %v, want %v", "14d", got, err, 14*24*time.Hour)
	}
	if _, err := ParseAge("soon"); err == nil {
		t.Error("ParseAge accepted an invalid age")
	}
}
