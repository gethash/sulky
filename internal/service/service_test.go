package service

import "testing"

func TestOwnerFrom(t *testing.T) {
	for in, want := range map[string]Owner{
		InstallLabel:                          OwnerInstall,
		AppLabel:                              OwnerApp,
		DevAppLabel:                           OwnerApp,
		"":                                    OwnerManual,
		"application.com.apple.Terminal.1234": OwnerManual,
		"0":                                   OwnerManual,
	} {
		if got := OwnerFrom(func(string) string { return in }, ""); got != want {
			t.Errorf("XPC_SERVICE_NAME=%q: got %s, want %s", in, got, want)
		}
	}
}

// Under systemd the daemon has INVOCATION_ID and runs in sulky.service's
// cgroup; one without the other is a shell or a child of the daemon.
func TestOwnerFromSystemd(t *testing.T) {
	const v2 = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/sulky.service\n"
	const v1 = "12:pids:/user.slice/user-1000.slice/user@1000.service\n1:name=systemd:/user.slice/user-1000.slice/user@1000.service/app.slice/sulky.service\n0::/user.slice\n"
	const shell = "0::/user.slice/user-1000.slice/session-3.scope\n"
	const other = "0::/user.slice/user-1000.slice/user@1000.service/app.slice/other.service\n"
	env := func(id string) func(string) string {
		return func(k string) string {
			if k == "INVOCATION_ID" {
				return id
			}
			return ""
		}
	}
	for _, c := range []struct {
		id, cgroup string
		want       Owner
	}{
		{"0f1e", v2, OwnerInstall},
		{"0f1e", v1, OwnerInstall},
		{"", v2, OwnerManual},
		{"0f1e", shell, OwnerManual},
		{"0f1e", other, OwnerManual},
		{"0f1e", "", OwnerManual},
	} {
		if got := OwnerFrom(env(c.id), c.cgroup); got != c.want {
			t.Errorf("INVOCATION_ID=%q cgroup %q: got %s, want %s", c.id, c.cgroup, got, c.want)
		}
	}
	if got := UnitOf(shell); got != "" {
		t.Errorf("a scope is no service: %q", got)
	}
}

func TestParseLinger(t *testing.T) {
	for in, want := range map[string]string{"yes\n": "yes", "no\n": "no", "": "", "Failed to get user\n": ""} {
		if got := ParseLinger(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	t.Setenv("SULKY_TEST_LINGER", "no")
	if Linger(t.Context()) != "no" {
		t.Error("SULKY_TEST_LINGER not honoured")
	}
}

func TestLoadedFake(t *testing.T) {
	t.Setenv("SULKY_TEST_LAUNCHD", InstallLabel+",other")
	if !Loaded(InstallLabel) || Loaded(AppLabel) {
		t.Fatal("SULKY_TEST_LAUNCHD not honoured")
	}
	t.Setenv("SULKY_TEST_LAUNCHD", DevAppLabel)
	if !AppLoaded() {
		t.Fatal("a development build's agent is the app's too")
	}
	t.Setenv("SULKY_TEST_LAUNCHD", "-")
	if Loaded(InstallLabel) || AppLoaded() {
		t.Fatal(`"-" means none`)
	}
}

func TestLoadedUnknownLabel(t *testing.T) {
	if Loaded("io.sulky.test-never-registered") {
		t.Fatal("an unknown label must not count as loaded")
	}
}
