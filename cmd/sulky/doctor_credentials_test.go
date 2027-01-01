package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gethash/sulky/internal/api"
)

func TestPrintCredentials(t *testing.T) {
	var b bytes.Buffer
	printCredentials(&b, api.SystemCheckResult{CredentialsChecked: true})
	if !strings.Contains(b.String(), "no git repository") {
		t.Errorf("none:\n%s", b.String())
	}
	b.Reset()
	printCredentials(&b, api.SystemCheckResult{CredentialsChecked: true, Credentials: []api.CredentialCheck{
		{Project: "shop", Repo: "app", Remote: "git@github.com:o/r.git", State: api.CredentialOK},
		{Project: "shop", Repo: "docs", Remote: "git@github.com:o/d.git", State: api.CredentialPassphrase, Detail: "Permission denied (publickey)"},
		{Project: "lab", Repo: "x", Remote: "https://git.example.org/x.git", State: api.CredentialMissing, Detail: "could not read Username"},
		{Project: "lab", Repo: "y", Remote: "https://gone.example.org/y.git", State: api.CredentialUnreachable, Detail: "Could not resolve host"},
		{Project: "lab", Repo: "z", State: api.CredentialNoOrigin},
	}})
	out := b.String()
	for _, want := range []string{
		"✓  shop/app  ok  git@github.com:o/r.git",
		"✗  shop/docs  passphrase  git@github.com:o/d.git",
		"Permission denied (publickey)",
		"ssh-add",
		"✗  lab/x  missing",
		"✗  lab/y  unreachable",
		"·  lab/z  no_origin",
	} {
		if !strings.Contains(strings.Join(strings.Fields(out), " "), strings.Join(strings.Fields(want), " ")) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// A daemon from before system.check's credentials param ignores it and
// answers without credentials: that is no all-clear.
func TestPrintCredentialsOlderDaemon(t *testing.T) {
	var b bytes.Buffer
	printCredentials(&b, api.SystemCheckResult{})
	if out := b.String(); strings.Contains(out, "no git repository") || !strings.Contains(out, "cannot check") {
		t.Errorf("older daemon:\n%s", out)
	}
}
