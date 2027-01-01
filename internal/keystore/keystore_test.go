package keystore

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"claude":               "claude",
		"forge:github":         "forge%3Agithub",
		"forge:gitlab:g.x.org": "forge%3Agitlab%3Ag.x.org",
		"../evil":              "%2E.%2Fevil",
		".hidden":              "%2Ehidden",
		"a b":                  "a%20b",
		"100%":                 "100%25",
		"x.cred":               "x%2Ecred",
		"é":                    "%C3%A9",
	} {
		got, err := FileName(in)
		if err != nil || got != want {
			t.Errorf("FileName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := FileName(""); err == nil {
		t.Error("an empty account must be refused")
	}
	if _, err := FileName(strings.Repeat("x", 300)); err == nil {
		t.Error("a very long account must be refused")
	}
	// Two accounts never share a file.
	seen := map[string]string{}
	for _, a := range []string{"a:b", "a%3Ab", "a_b", "a b", "a%20b", "x.cred", "x%2Ecred", "x"} {
		n, _ := FileName(a)
		if prev, ok := seen[n]; ok {
			t.Errorf("%q and %q share %q", a, prev, n)
		}
		seen[n] = a
	}
}

func mode(t *testing.T, p string) os.FileMode {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestFileStoreModesAndRoundtrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	s := FileStore(dir)
	if _, err := s.Get(Service, "claude"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no folder yet: %v", err)
	}
	if err := s.Set(Service, "forge:github", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("folder mode %o", m)
	}
	p := filepath.Join(dir, "forge%3Agithub")
	if m := mode(t, p); m != 0o600 {
		t.Errorf("file mode %o", m)
	}
	if b, _ := os.ReadFile(p); string(b) != "ghp_secret" {
		t.Errorf("file holds %q", b)
	}
	if v, err := s.Get(Service, "forge:github"); err != nil || v != "ghp_secret" {
		t.Fatalf("get: %q %v", v, err)
	}
	// Replacing is atomic: the new value, no temporary file left.
	if err := s.Set(Service, "forge:github", "ghp_new"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get(Service, "forge:github"); v != "ghp_new" {
		t.Errorf("after replace: %q", v)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Errorf("leftovers in the folder: %v", ents)
	}
	// A secret with a trailing newline written by hand reads without it.
	os.WriteFile(filepath.Join(dir, "claude"), []byte("sk-x\n"), 0o600)
	if v, _ := s.Get(Service, "claude"); v != "sk-x" {
		t.Errorf("trailing newline: %q", v)
	}
	if err := s.Delete(Service, "forge:github"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(Service, "forge:github"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, err := s.Get(Service, "forge:github"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

// TestFileStoreRefusesLooseModes: like ssh with a private key, a secret
// file or folder that others can read is refused with the fix, not used.
func TestFileStoreRefusesLooseModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	s := FileStore(dir)
	if err := s.Set(Service, "claude", "sk-x"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "claude")
	for _, m := range []os.FileMode{0o640, 0o604, 0o644, 0o660} {
		os.Chmod(p, m)
		_, err := s.Get(Service, "claude")
		if err == nil || !strings.Contains(err.Error(), "chmod 600") || strings.Contains(err.Error(), "sk-x") {
			t.Errorf("mode %o: %v", m, err)
		}
	}
	os.Chmod(p, 0o600)
	os.Chmod(dir, 0o750)
	if _, err := s.Get(Service, "claude"); err == nil || !strings.Contains(err.Error(), "chmod 700") {
		t.Errorf("loose folder: %v", err)
	}
	// Setting tightens the folder it owns, then the secret reads again.
	if err := s.Set(Service, "claude", "sk-y"); err != nil {
		t.Fatal(err)
	}
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("folder not tightened: %o", m)
	}
	if v, err := s.Get(Service, "claude"); err != nil || v != "sk-y" {
		t.Errorf("after tightening: %q %v", v, err)
	}
	// A symlink to a loose file is judged by the file it points to.
	other := filepath.Join(t.TempDir(), "x")
	os.WriteFile(other, []byte("v"), 0o644)
	os.Symlink(other, filepath.Join(dir, "linked"))
	if _, err := s.Get(Service, "linked"); err == nil {
		t.Error("a symlink to a readable file must be refused")
	}
}

// fakeCreds stands in for systemd-creds: a reversible "encryption" bound to
// the credential name, like the real one, and a record of every call.
type fakeCreds struct {
	mu    sync.Mutex
	calls [][]string
	stdin []string
	fail  error
}

func (f *fakeCreds) run(_ context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.stdin = append(f.stdin, string(stdin))
	if f.fail != nil {
		return nil, f.fail
	}
	if len(args) != 5 || args[0] != "--user" || args[3] != "-" || args[4] != "-" || !strings.HasPrefix(args[2], "--name=") {
		return nil, errors.New("unexpected argv")
	}
	cn := strings.TrimPrefix(args[2], "--name=")
	switch args[1] {
	case "encrypt":
		return []byte(base64.StdEncoding.EncodeToString([]byte(cn+"\x00"+string(stdin))) + "\n"), nil
	case "decrypt":
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(stdin)))
		if err != nil {
			return nil, errors.New("not a credential")
		}
		n, v, _ := strings.Cut(string(raw), "\x00")
		if n != cn {
			return nil, errors.New("Name in credential doesn't match expectations.")
		}
		return []byte(v), nil
	}
	return nil, errors.New("unexpected verb")
}

func TestCredsStoreArgvAndFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	fc := &fakeCreds{}
	s := credsStore{dir: dir, run: fc.run}
	if err := s.Set(Service, "forge:github", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	want := []string{"systemd-creds", "--user", "encrypt", "--name=forge%3Agithub", "-", "-"}
	if got := fc.calls[0]; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("encrypt argv %q, want %q", got, want)
	}
	// The secret goes through stdin, never an argument.
	for _, c := range fc.calls {
		if strings.Contains(strings.Join(c, " "), "ghp_secret") {
			t.Errorf("the secret is in the argv: %q", c)
		}
	}
	if fc.stdin[0] != "ghp_secret" {
		t.Errorf("stdin %q", fc.stdin[0])
	}
	p := filepath.Join(dir, "forge%3Agithub.cred")
	if m := mode(t, p); m != 0o600 {
		t.Errorf("file mode %o", m)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "ghp_secret") {
		t.Error("the file holds the plain secret")
	}
	v, err := s.Get(Service, "forge:github")
	if err != nil || v != "ghp_secret" {
		t.Fatalf("get: %q %v", v, err)
	}
	want = []string{"systemd-creds", "--user", "decrypt", "--name=forge%3Agithub", "-", "-"}
	if got := fc.calls[len(fc.calls)-1]; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("decrypt argv %q, want %q", got, want)
	}
	// A file renamed to another account does not decrypt: the name is bound.
	os.Rename(p, filepath.Join(dir, "other.cred"))
	if _, err := s.Get(Service, "other"); err == nil || !strings.Contains(err.Error(), "Name in credential") {
		t.Errorf("renamed credential: %v", err)
	}
	// A missing credential runs nothing.
	n := len(fc.calls)
	if _, err := s.Get(Service, "absent"); !errors.Is(err, ErrNotFound) || len(fc.calls) != n {
		t.Errorf("absent: %v, %d calls more", err, len(fc.calls)-n)
	}
	if err := s.Delete(Service, "other"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(Service, "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	// A failing tool stores nothing.
	fc.fail = errors.New("systemd-creds: no user manager")
	if err := s.Set(Service, "claude", "sk"); err == nil {
		t.Error("a failed encrypt must fail the set")
	}
	if _, err := os.Stat(filepath.Join(dir, "claude.cred")); err == nil {
		t.Error("a failed encrypt left a file")
	}
}

func newManager(t *testing.T, goos, setting string, fc *fakeCreds) *Manager {
	t.Helper()
	return &Manager{
		Setting: func() string { return setting },
		Dir:     filepath.Join(t.TempDir(), "keys"),
		GOOS:    goos,
		System:  memStore{},
		Run:     fc.run,
	}
}

type memStore map[string]string

func (m memStore) Get(_, u string) (string, error) {
	if v, ok := m[u]; ok {
		return v, nil
	}
	return "", ErrNotFound
}
func (m memStore) Set(_, u, p string) error { m[u] = p; return nil }
func (m memStore) Delete(_, u string) error {
	if _, ok := m[u]; !ok {
		return ErrNotFound
	}
	delete(m, u)
	return nil
}

func TestAutoSelection(t *testing.T) {
	// macOS: the keychain, never probing systemd-creds.
	fc := &fakeCreds{}
	m := newManager(t, "darwin", "", fc)
	info, err := m.Info()
	if err != nil || info.Kind != Keychain || info.Setting != Auto || info.Path != "" {
		t.Fatalf("darwin auto: %+v %v", info, err)
	}
	if len(fc.calls) != 0 {
		t.Errorf("darwin ran %v", fc.calls)
	}
	if err := m.Set(Service, "claude", "sk"); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.System.Get(Service, "claude"); v != "sk" {
		t.Error("the keychain did not get the key")
	}

	// Linux with a working systemd-creds: it, after one probe.
	fc = &fakeCreds{}
	m = newManager(t, "linux", "auto", fc)
	info, err = m.Info()
	if err != nil || info.Kind != SystemdCreds || info.Path != m.Dir {
		t.Fatalf("linux auto with creds: %+v %v", info, err)
	}
	m.Info()
	m.Info()
	probes := 0
	for _, c := range fc.calls {
		if strings.Contains(strings.Join(c, " "), "sulky-probe") && c[2] == "encrypt" {
			probes++
		}
	}
	if probes != 1 {
		t.Errorf("probed %d times, want once (cached)", probes)
	}
	if err := m.Set(Service, "claude", "sk"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, "claude.cred")); err != nil {
		t.Errorf("no credential file: %v", err)
	}

	// Linux where it does not work: the file store, with the reason.
	fc = &fakeCreds{fail: errors.New("systemd-creds: Unknown option --user")}
	m = newManager(t, "linux", "", fc)
	info, err = m.Info()
	if err != nil || info.Kind != File || !strings.Contains(info.Detail, "Unknown option") {
		t.Fatalf("linux auto without creds: %+v %v", info, err)
	}
	if err := m.Set(Service, "claude", "sk"); err != nil {
		t.Fatal(err)
	}
	if mode(t, filepath.Join(m.Dir, "claude")) != 0o600 {
		t.Error("file store mode")
	}
}

// TestAutoKeepsReadingTheOtherStore: a key in the file store stays
// readable once systemd-creds works, a new Set moves it, and a Delete
// removes every copy; a probe that failed is tried again later.
func TestAutoKeepsReadingTheOtherStore(t *testing.T) {
	fc := &fakeCreds{fail: errors.New("no user bus yet")}
	m := newManager(t, "linux", "auto", fc)
	now := time.Unix(1000, 0)
	m.Now = func() time.Time { return now }
	if err := m.Set(Service, "claude", "sk-old"); err != nil { // at boot: the file store
		t.Fatal(err)
	}
	if info, _ := m.Info(); info.Kind != File {
		t.Fatalf("first: %+v", info)
	}
	// Within probeRetry the failure stands.
	fc.fail = nil
	now = now.Add(probeRetry - time.Second)
	if info, _ := m.Info(); info.Kind != File {
		t.Fatalf("cached failure: %+v", info)
	}
	now = now.Add(2 * time.Second)
	if info, _ := m.Info(); info.Kind != SystemdCreds {
		t.Fatalf("after retry: %+v", info)
	}
	if v, err := m.Get(Service, "claude"); err != nil || v != "sk-old" {
		t.Fatalf("the file store's key is lost: %q %v", v, err)
	}
	if err := m.Set(Service, "claude", "sk-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, "claude")); err == nil {
		t.Error("the plain copy outlived the encrypted one")
	}
	if v, _ := m.Get(Service, "claude"); v != "sk-new" {
		t.Errorf("got %q", v)
	}
	if err := m.Delete(Service, "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(Service, "claude"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if err := m.Delete(Service, "claude"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete of nothing: %v", err)
	}
}

// TestExplicitSettings: an explicit store is used or reported, never
// replaced by another.
func TestExplicitSettings(t *testing.T) {
	fc := &fakeCreds{fail: errors.New("boom")}
	for _, c := range []struct {
		goos, setting, wantKind, wantErr string
	}{
		{"linux", "keychain", Keychain, "macOS keychain exists only on macOS"},
		{"darwin", "systemd-creds", SystemdCreds, "Linux tool"},
		{"linux", "systemd-creds", SystemdCreds, "boom"},
		{"linux", "nonsense", "", "not one of"},
		{"linux", "file", File, ""},
		{"darwin", "file", File, ""},
		{"darwin", "keychain", Keychain, ""},
	} {
		m := newManager(t, c.goos, c.setting, fc)
		info, err := m.Info()
		if c.wantErr == "" {
			if err != nil || info.Kind != c.wantKind {
				t.Errorf("%s/%s: %+v %v", c.goos, c.setting, info, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) || info.Kind != c.wantKind {
			t.Errorf("%s/%s: %+v %v, want an error with %q", c.goos, c.setting, info, err, c.wantErr)
		}
		// The store's methods report it too.
		if err := m.Set(Service, "x", "y"); err == nil {
			t.Errorf("%s/%s: Set did not fail", c.goos, c.setting)
		}
	}
	// A setting change takes effect at the next call.
	set := File
	m := newManager(t, "linux", "", &fakeCreds{})
	m.Setting = func() string { return set }
	if info, _ := m.Info(); info.Kind != File {
		t.Fatal(info)
	}
	set = SystemdCreds
	if info, _ := m.Info(); info.Kind != SystemdCreds {
		t.Fatal(info)
	}
}

func TestProbeRejectsAWrongAnswer(t *testing.T) {
	m := newManager(t, "linux", "systemd-creds", &fakeCreds{})
	m.Run = func(_ context.Context, stdin []byte, _ string, args ...string) ([]byte, error) {
		return []byte("something else"), nil // "encrypts" and "decrypts" to a constant
	}
	if _, err := m.Info(); err == nil || !strings.Contains(err.Error(), "another value") {
		t.Fatalf("probe: %v", err)
	}
}

// blockingStore is a keychain whose calls hang until release is closed,
// like a `security` waiting on a dialog.
type blockingStore struct {
	release chan struct{}
	running atomic.Int32
}

func (b *blockingStore) Get(_, _ string) (string, error) {
	b.running.Add(1)
	defer b.running.Add(-1)
	<-b.release
	return "late", nil
}
func (b *blockingStore) Set(_, _, _ string) error { _, err := b.Get("", ""); return err }
func (b *blockingStore) Delete(_, _ string) error { _, err := b.Get("", ""); return err }

// TestManagerKeychainTimeout: a keychain call that hangs fails with
// ErrKeychainTimeout after the bound, and the calls left running stay
// within maxKeychainCalls however many more are made.
func TestManagerKeychainTimeout(t *testing.T) {
	bs := &blockingStore{release: make(chan struct{})}
	m := &Manager{GOOS: "darwin", System: bs, KeychainTimeout: 20 * time.Millisecond}
	for range maxKeychainCalls + 3 {
		start := time.Now()
		if _, err := m.Get(Service, "x"); !errors.Is(err, ErrKeychainTimeout) {
			t.Fatalf("Get: %v", err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("Get took %v", d)
		}
	}
	if err := m.Set(Service, "x", "v"); !errors.Is(err, ErrKeychainTimeout) {
		t.Fatalf("Set: %v", err)
	}
	if n := bs.running.Load(); n > maxKeychainCalls {
		t.Fatalf("%d keychain calls left running, want at most %d", n, maxKeychainCalls)
	}
	// Once the dialog is answered the slots come free again.
	close(bs.release)
	m.KeychainTimeout = 5 * time.Second
	if v, err := m.Get(Service, "x"); err != nil || v != "late" {
		t.Fatalf("after release: %q %v", v, err)
	}
}
