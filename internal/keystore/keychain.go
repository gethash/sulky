package keystore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

var runtimeGOOS = runtime.GOOS

// osKeychain is the macOS keychain; on any other goos it refuses.
type osKeychain struct{ goos string }

var errNoKeychain = errors.New("the macOS keychain is not available here")

func (k osKeychain) Get(s, u string) (string, error) {
	if k.goos != "darwin" {
		return "", errNoKeychain
	}
	return keyring.Get(s, u)
}

func (k osKeychain) Set(s, u, p string) error {
	if k.goos != "darwin" {
		return errNoKeychain
	}
	return keyring.Set(s, u, p)
}

func (k osKeychain) Delete(s, u string) error {
	if k.goos != "darwin" {
		return errNoKeychain
	}
	return keyring.Delete(s, u)
}

// keychainTimeout bounds one read of the macOS keychain; a write gets four
// times as long (a person may be reading the dialog it brought up).
// go-keyring runs /usr/bin/security without a context, and a call can wait
// on an access dialog (after an update re-signed the binary, or a locked
// keychain under launchd) for as long as nobody answers it: the daemon
// must not wait with it.
const keychainTimeout = 10 * time.Second

// maxKeychainCalls bounds the keychain calls of one Manager that run at
// once, the ones that timed out but whose `security` has not ended
// included. A call that timed out is left to finish on its own goroutine
// (go-keyring cannot cancel it); the bound keeps a dialog nobody answers
// from leaving one more goroutine and process behind with every call.
// When all are taken, a call waits for one within its timeout and then
// fails like a call that timed out.
const maxKeychainCalls = 4

// ErrKeychainTimeout is what a keychain call answers that did not end in
// time.
var ErrKeychainTimeout = errors.New("the keychain did not answer in time (is a keychain dialog waiting?)")

// boundedStore runs each call of s with a timeout, on a goroutine that
// holds one of slots until the call really ends.
type boundedStore struct {
	s       Store
	timeout time.Duration
	slots   chan struct{}
}

type keychainResult struct {
	v   string
	err error
}

func (b boundedStore) call(timeout time.Duration, f func() (string, error)) (string, error) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case b.slots <- struct{}{}:
	case <-t.C:
		return "", ErrKeychainTimeout
	}
	done := make(chan keychainResult, 1) // buffered: a late answer never blocks
	go func() {
		defer func() { <-b.slots }()
		v, err := f()
		done <- keychainResult{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-t.C:
		return "", ErrKeychainTimeout
	}
}

func (b boundedStore) Get(s, u string) (string, error) {
	return b.call(b.timeout, func() (string, error) { return b.s.Get(s, u) })
}

func (b boundedStore) Set(s, u, p string) error {
	_, err := b.call(4*b.timeout, func() (string, error) { return "", b.s.Set(s, u, p) })
	return err
}

func (b boundedStore) Delete(s, u string) error {
	_, err := b.call(4*b.timeout, func() (string, error) { return "", b.s.Delete(s, u) })
	return err
}

// SystemKeychain is the macOS keychain. For tests only, SULKY_TEST_KEYFILE
// points to a JSON file {"<account>": "<secret>"} used instead, but only
// inside a throwaway SULKY_HOME (HookKeyFile), so a stray variable in a
// release environment can never move secrets out of the keychain.
func SystemKeychain(goos string) Store {
	if p, ok := HookFromEnv(); ok {
		return jsonKeychain(p)
	}
	return osKeychain{goos: goos}
}

// HookFromEnv is HookKeyFile for this process: SULKY_TEST_KEYFILE inside
// SULKY_HOME.
func HookFromEnv() (string, bool) {
	return HookKeyFile(os.Getenv("SULKY_TEST_KEYFILE"), os.Getenv("SULKY_HOME"))
}

// HookKeyFile reports the key file SULKY_TEST_KEYFILE (v) names and whether
// the hook is active. The hook exists so tests never touch the real
// keychain (docs/testing.md); a release binary must not honour it, so it is
// active only for a throwaway home: SULKY_HOME (home) lies under a temp dir
// (os.TempDir(), or /tmp, where testenv.Home and the app's DaemonFixture put
// the test homes) and the key file lies inside that home. A person's own
// home (~/.sulky) never passes, and neither does a key file anywhere else
// in a /tmp that other users share. On macOS both temp dirs are symlinks
// (/var → /private/var, /tmp → /private/tmp), so every side is resolved
// before comparing. The values come in as arguments so the check can be
// tested without touching the environment.
func HookKeyFile(v, home string) (string, bool) {
	if v == "" || home == "" {
		return "", false
	}
	h, err := filepath.EvalSymlinks(filepath.Clean(home))
	if err != nil {
		return "", false
	}
	v = filepath.Clean(v)
	// The file usually does not exist yet (the first `key set` creates it),
	// so EvalSymlinks falls back to its directory; a key file that is itself
	// a symlink is resolved to where it points, which is what the gate must
	// judge.
	p, err := filepath.EvalSymlinks(v)
	if err != nil {
		d, derr := filepath.EvalSymlinks(filepath.Dir(v))
		if derr != nil {
			return "", false
		}
		p = filepath.Join(d, filepath.Base(v))
	}
	if !within(h, p) {
		return "", false
	}
	for _, r := range [2]string{os.TempDir(), "/tmp"} {
		if root, rerr := filepath.EvalSymlinks(r); rerr == nil && within(root, h) {
			return p, true
		}
	}
	return "", false
}

// within reports whether p lies strictly inside dir; both are resolved.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// HookHas reports whether the test key file holds an entry; with
// ok false the hook is not active.
func HookHas(name string) (has, ok bool) {
	p, ok := HookFromEnv()
	if !ok {
		return false, false
	}
	m, err := jsonKeychain(p).load()
	if err != nil {
		return false, true // a broken file proves no login; the key commands report the error
	}
	_, has = m[name]
	return has, true
}

type jsonKeychain string

// load reads the key file. A missing file is empty (the first Set creates
// it); a file that exists but cannot be read or parsed is an error, never
// an empty keychain: silently dropping keys would hide corruption.
func (f jsonKeychain) load() (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(string(f))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("key file %s: %w", string(f), err)
	}
	return m, nil
}

func (f jsonKeychain) Get(_, u string) (string, error) {
	m, err := f.load()
	if err != nil {
		return "", err
	}
	if k, ok := m[u]; ok {
		return k, nil
	}
	return "", ErrNotFound
}

func (f jsonKeychain) Set(_, u, p string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	m[u] = p
	return f.save(m)
}

func (f jsonKeychain) Delete(_, u string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	delete(m, u)
	return f.save(m)
}

func (f jsonKeychain) save(m map[string]string) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(string(f), b, 0o600)
}
