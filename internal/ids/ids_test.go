package ids

import (
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := New()
		if len(id) != Len || strings.Trim(id, alphabet) != "" {
			t.Fatalf("id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestValidSlug(t *testing.T) {
	for s, want := range map[string]bool{
		"shop": true, "feat-1": true, "a.b_c": true, "0x": true,
		"": false, "-x": false, ".x": false, "..": false, "a/b": false, "Shop": false,
		"a b": false, strings.Repeat("a", 64): false, strings.Repeat("a", 63): true,
	} {
		if got := ValidSlug(s); got != want {
			t.Errorf("ValidSlug(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestValidProjectID(t *testing.T) {
	for s, want := range map[string]bool{
		"shop": true, "feat-1": true, "a_b": true, "0x": true, strings.Repeat("a", 63): true,
		"a.b": false, "site-nws.netways.de": false, "": false, "-x": false, "Shop": false, "a b": false,
		strings.Repeat("a", 64): false,
	} {
		if got := ValidProjectID(s); got != want {
			t.Errorf("ValidProjectID(%q) = %v, want %v", s, got, want)
		}
	}
}
