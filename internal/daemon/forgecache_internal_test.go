package daemon

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/config"
)

// countingKeychain is a harness.Keychain that counts its reads and never
// touches the real keychain.
type countingKeychain struct {
	mu    sync.Mutex
	reads int
	token string
}

func (k *countingKeychain) Get(service, user string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.reads++
	if k.token == "" {
		return "", errors.New("not found")
	}
	return k.token, nil
}

func (k *countingKeychain) Set(service, user, secret string) error { return nil }
func (k *countingKeychain) Delete(service, user string) error      { return nil }

// TestForgeTokenCache: a resolved token is kept for the TTL, each forge
// account has its own answer, a drop resolves again at once, an error is
// cached like a token, and a burst of callers resolves once.
func TestForgeTokenCache(t *testing.T) {
	c := &forgeTokenCache{ttl: time.Hour, m: map[string]forgeTokenAnswer{}}
	calls := 0
	resolve := func() (string, string, error) {
		calls++
		return "tok", "keychain", nil
	}
	for i := 0; i < 3; i++ {
		if tok, src, err := c.resolve("acct", resolve); err != nil || tok != "tok" || src != "keychain" {
			t.Fatalf("resolve: %q %q %v", tok, src, err)
		}
	}
	if calls != 1 {
		t.Fatalf("resolved %d times, want 1", calls)
	}
	// Each account has its own answer.
	if _, _, err := c.resolve("other", resolve); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("resolved %d times for two accounts, want 2", calls)
	}
	// A drop resolves again at once.
	c.drop("acct")
	if _, _, err := c.resolve("acct", resolve); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("resolved %d times after the drop, want 3", calls)
	}
	// An answer older than the TTL is resolved again.
	tc := &forgeTokenCache{ttl: 20 * time.Millisecond, m: map[string]forgeTokenAnswer{}}
	tcalls := 0
	tick := func() (string, string, error) { tcalls++; return "tok", "keychain", nil }
	tc.resolve("acct", tick)
	tc.resolve("acct", tick)
	if tcalls != 1 {
		t.Fatalf("resolved %d times within the TTL, want 1", tcalls)
	}
	time.Sleep(40 * time.Millisecond) // past the TTL: time.Sleep never sleeps less
	tc.resolve("acct", tick)
	if tcalls != 2 {
		t.Fatalf("resolved %d times after the TTL, want 2", tcalls)
	}
	// An error is cached like a token.
	ec := &forgeTokenCache{ttl: time.Hour, m: map[string]forgeTokenAnswer{}}
	ecalls := 0
	errResolve := func() (string, string, error) {
		ecalls++
		return "", "", errors.New("no token")
	}
	_, _, e1 := ec.resolve("acct", errResolve)
	_, _, e2 := ec.resolve("acct", errResolve)
	if ecalls != 1 || e1 == nil || e2 == nil || e1.Error() != e2.Error() {
		t.Fatalf("error not cached: %d %v %v", ecalls, e1, e2)
	}
	// Concurrent callers resolve once: the first holds the lock while it
	// resolves, the others wait and then read the answer.
	cc := &forgeTokenCache{ttl: time.Hour, m: map[string]forgeTokenAnswer{}}
	var wg sync.WaitGroup
	var ccalls atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cc.resolve("acct", func() (string, string, error) {
				ccalls.Add(1)
				return "tok", "keychain", nil
			})
		}()
	}
	wg.Wait()
	if ccalls.Load() != 1 {
		t.Fatalf("resolved %d times concurrently, want 1", ccalls.Load())
	}
}

// TestForgeAccountTokenCached: forgeAccount.token goes through the cache,
// so a burst of forge calls reads the keychain once, and a drop (sulky
// forge login/logout) resolves again at once.
func TestForgeAccountTokenCached(t *testing.T) {
	kc := &countingKeychain{token: "tok-1"}
	oldCache := forgeTokens
	forgeTokens = &forgeTokenCache{ttl: forgeTokenTTL, m: map[string]forgeTokenAnswer{}}
	t.Cleanup(func() {
		forgeTokens = oldCache
	})

	a := forgeAccount{kind: config.ForgeGitHub, api: "https://api.github.com", hosts: []string{"github.com"}, env: tokenEnv[config.ForgeGitHub], keys: kc}
	for i := 0; i < 5; i++ {
		if tok, src, err := a.token(); err != nil || tok != "tok-1" || src != "keychain" {
			t.Fatalf("token: %q %q %v", tok, src, err)
		}
	}
	if kc.reads != 1 {
		t.Fatalf("keychain read %d times, want 1", kc.reads)
	}
	forgeTokens.drop(a.tokenKey())
	if _, _, err := a.token(); err != nil {
		t.Fatal(err)
	}
	if kc.reads != 2 {
		t.Fatalf("keychain read %d times after the drop, want 2", kc.reads)
	}
}

// TestAccountTokenEnv: an environment token goes only to the instance it
// was made for.
func TestAccountTokenEnv(t *testing.T) {
	for _, c := range []struct {
		kind, api string
		hosts     int
		want      string
	}{
		{config.ForgeGitHub, "https://api.github.com", 1, "GH_TOKEN,GITHUB_TOKEN"},
		{config.ForgeGitHub, "https://API.github.com/", 2, "GH_TOKEN,GITHUB_TOKEN"},
		{config.ForgeGitHub, "https://ghe.example/api/v3", 1, "GH_ENTERPRISE_TOKEN,GITHUB_ENTERPRISE_TOKEN"},
		{config.ForgeGitLab, "", 1, "GITLAB_TOKEN"},
		{config.ForgeGitLab, "", 2, ""},
		{config.ForgeForgejo, "", 1, "FORGEJO_TOKEN"},
	} {
		if got := strings.Join(accountTokenEnv(c.kind, c.api, c.hosts), ","); got != c.want {
			t.Errorf("accountTokenEnv(%s, %q, %d) = %q, want %q", c.kind, c.api, c.hosts, got, c.want)
		}
	}
}

// TestPrSeenFresh: the pull request poll's answer is trusted for
// prSeenTTL and asked again after it.
func TestPrSeenFresh(t *testing.T) {
	d := &Daemon{}
	key := "ws/repo#1"
	if _, ok := d.prSeenFresh(key); ok {
		t.Fatal("an absent answer is fresh")
	}
	d.prSeen.Store(key, prSeenEntry{state: "open", at: time.Now()})
	if state, ok := d.prSeenFresh(key); !ok || state != "open" {
		t.Fatalf("fresh answer: %q %v", state, ok)
	}
	d.prSeen.Store(key, prSeenEntry{state: "open", at: time.Now().Add(-time.Minute)})
	if _, ok := d.prSeenFresh(key); ok {
		t.Fatal("an answer older than prSeenTTL is fresh")
	}
}
