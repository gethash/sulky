// Package ids generates short random identifiers.
package ids

import (
	"crypto/rand"
	"regexp"
)

const alphabet = "abcdefghijklmnopqrstuvwxyz234567"

// Len is the length of generated ids (short enough for socket paths).
const Len = 12

// New returns a 12 character lowercase base32 id (60 bits of entropy).
func New() string {
	b := make([]byte, Len)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[b[i]&31]
	}
	return string(b)
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// ValidSlug reports whether s is usable as a workspace, repo or session name.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

var projectIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidProjectID reports whether s is usable as a project id. Unlike
// ValidSlug it has no dot: the id is a bare key in config.toml, where
// [project.a.b] would be the table b inside the project a.
func ValidProjectID(s string) bool { return projectIDRe.MatchString(s) }
