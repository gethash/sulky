package keystore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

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

// SystemKeychain is the macOS keychain. For tests only, SULKY_TEST_KEYFILE
// points to a JSON file {"<account>": "<secret>"} used instead, but only
// when the file lies under a temp dir (HookKeyFile), so a stray variable in
// a release environment can never move secrets out of the keychain.
func SystemKeychain(goos string) Store {
	if p, ok := HookKeyFile(os.Getenv("SULKY_TEST_KEYFILE")); ok {
		return jsonKeychain(p)
	}
	return osKeychain{goos: goos}
}

// HookKeyFile reports the key file SULKY_TEST_KEYFILE names and whether the
// hook is active. The hook exists so tests never touch the real keychain
// (docs/testing.md); a release binary must not honour it, so the file is
// used only when it lies under a temp dir: os.TempDir(), where t.TempDir()
// puts test files, or /tmp, where testenv.Home puts the test SULKY_HOMEs
// (on macOS both are symlinks, /var → /private/var and /tmp → /private/tmp,
// so both sides are resolved before comparing). A path anywhere else is
// ignored and the keychain stays the only store. The value comes in as an
// argument so the check can be tested without touching the environment.
func HookKeyFile(v string) (string, bool) {
	if v == "" {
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
	for _, r := range [2]string{os.TempDir(), "/tmp"} {
		root, rerr := filepath.EvalSymlinks(r)
		if rerr != nil {
			continue
		}
		if rel, relErr := filepath.Rel(root, p); relErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return p, true
		}
	}
	return "", false
}

// HookHas reports whether the test key file holds an entry; with
// ok false the hook is not active.
func HookHas(name string) (has, ok bool) {
	p, ok := HookKeyFile(os.Getenv("SULKY_TEST_KEYFILE"))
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
