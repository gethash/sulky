package main

import (
	"reflect"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

// TestFindAccount: the account a login or logout meant. It matches the
// forge kind exactly and the host case-insensitively ("" for any host);
// GitHub has one API for all its hosts, so it matches for any host. The
// result is nil unless exactly one account matches, and the user an
// account signed in as plays no part in it.
func TestFindAccount(t *testing.T) {
	st := api.ForgeStatusResult{Forges: []api.ForgeAccount{
		{Forge: "github", APIURL: "https://api.github.com", Hosts: []string{"github.com"}},
		{Forge: "gitlab", Host: "git.example.org", Hosts: []string{"git.example.org"}, User: "alice"},
		{Forge: "gitlab", Host: "other.example.org", Hosts: []string{"other.example.org"}},
		{Forge: "forgejo", Host: "codeberg.org", Hosts: []string{"codeberg.org"}},
	}}
	for _, tc := range []struct {
		name       string
		kind, host string
		want       *api.ForgeAccount
	}{
		{"match by host, the user plays no part", "gitlab", "git.example.org", &st.Forges[1]},
		{"host is case-insensitive", "gitlab", "GIT.Example.ORG", &st.Forges[1]},
		{"no host: the only one of its kind", "forgejo", "", &st.Forges[3]},
		{"no host: the hostless GitHub account", "github", "", &st.Forges[0]},
		{"github with a host", "github", "github.example.com", &st.Forges[0]},
		{"none found: unknown kind", "bitbucket", "", nil},
		{"none found: a host no account has", "gitlab", "nowhere.example.org", nil},
		{"several found: two GitLab hosts", "gitlab", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := findAccount(st, tc.kind, tc.host); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("findAccount(%q, %q) = %+v, want %+v", tc.kind, tc.host, got, tc.want)
			}
		})
	}
}
