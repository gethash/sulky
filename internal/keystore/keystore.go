// Package keystore is where sulky keeps secrets it must be able to read
// back without asking the person: harness API keys and forge tokens.
// Environments differ in what protects them, so there are three stores
// behind one interface: the macOS keychain, systemd-creds (a user's
// credentials encrypted by systemd 256 or later) and a plain file store
// for a headless Linux host that has neither.
//
// It is its own package, not part of harness, because forge tokens use it
// as much as harness keys do, and because the choice among stores (the
// `[daemon] key_store` setting) and its probes are no harness business.
package keystore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

// Service is the keychain service name for sulky's secrets; the other
// stores key by account only.
const Service = "sulky"

// The kinds of store, as `[daemon] key_store` names them (besides auto)
// and as the API reports them.
const (
	Auto         = "auto"
	Keychain     = "keychain"
	SystemdCreds = "systemd-creds"
	File         = "file"
)

// Settings are the valid values of `[daemon] key_store`.
var Settings = []string{Auto, Keychain, SystemdCreds, File}

// ErrNotFound is what Get and Delete answer for an account without a
// secret (go-keyring's, which the keychain returns as it is).
var ErrNotFound = keyring.ErrNotFound

// Store keeps secrets by account. The service argument exists for the
// macOS keychain; every other store ignores it.
type Store interface {
	Get(service, account string) (string, error)
	Set(service, account, secret string) error
	Delete(service, account string) error
}

// Info says which store is in use, for `sulky doctor` and the API.
type Info struct {
	// Kind is the store in use: keychain, systemd-creds or file.
	Kind string
	// Setting is `[daemon] key_store` as configured (auto when unset).
	Setting string
	// Path is the folder of the encrypted or plain files (systemd-creds,
	// file); empty for the keychain.
	Path string
	// Detail is a human sentence about the choice, e.g. why auto did not
	// take systemd-creds.
	Detail string
}

// Runner starts a command with stdin and returns its stdout, for
// systemd-creds. Tests replace it.
type Runner func(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error)

// Manager picks the store from the current setting at every call, so a
// change of `[daemon] key_store` takes effect without a restart. Callers
// keep one Manager and use it as a Store.
type Manager struct {
	// Setting returns `[daemon] key_store` ("" for auto).
	Setting func() string
	// Dir is the folder of the file and systemd-creds stores
	// ($SULKY_HOME/keys).
	Dir string
	// GOOS is runtime.GOOS; tests set another.
	GOOS string
	// System is the macOS keychain (nil: the system's, or SULKY_TEST_KEYFILE's
	// stand-in in tests).
	System Store
	// Run starts systemd-creds (nil: the real command).
	Run Runner
	// Now is time.Now; tests set another.
	Now func() time.Time
	// KeychainTimeout bounds a read of the keychain, a write four times
	// that (0: keychainTimeout).
	KeychainTimeout time.Duration

	keychainOnce  sync.Once
	keychainSlots chan struct{}

	mu      sync.Mutex
	probed  bool
	probeOK bool
	probeAt time.Time
	probeEr error
}

// probeRetry: how long a failed probe of systemd-creds is believed. A
// success is kept for the life of the process; a failure can be a user
// bus that is not up yet (the daemon starts at boot), so it is asked
// again soon, and auto reads the file store too, so a key stored there
// meanwhile stays reachable.
const probeRetry = 30 * time.Second

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) goos() string {
	if m.GOOS != "" {
		return m.GOOS
	}
	return runtimeGOOS
}

func (m *Manager) setting() string {
	s := ""
	if m.Setting != nil {
		s = strings.TrimSpace(m.Setting())
	}
	if s == "" {
		return Auto
	}
	return s
}

// Info reports the store the next call will use; an error says why the
// configured one cannot be used.
func (m *Manager) Info() (Info, error) {
	_, info, err := m.resolve()
	return info, err
}

// Get, Set and Delete go to the resolved store.
func (m *Manager) Get(service, account string) (string, error) {
	s, _, err := m.resolve()
	if err != nil {
		return "", err
	}
	return s.Get(service, account)
}

func (m *Manager) Set(service, account, secret string) error {
	s, _, err := m.resolve()
	if err != nil {
		return err
	}
	return s.Set(service, account, secret)
}

func (m *Manager) Delete(service, account string) error {
	s, _, err := m.resolve()
	if err != nil {
		return err
	}
	return s.Delete(service, account)
}

func (m *Manager) run() Runner {
	if m.Run != nil {
		return m.Run
	}
	return execRun
}

// system is the keychain, each call bounded (boundedStore).
func (m *Manager) system() Store {
	s := m.System
	if s == nil {
		s = SystemKeychain(m.goos())
	}
	m.keychainOnce.Do(func() { m.keychainSlots = make(chan struct{}, maxKeychainCalls) })
	return boundedStore{s: s, timeout: cmp.Or(m.KeychainTimeout, keychainTimeout), slots: m.keychainSlots}
}

// resolve applies the setting: auto is the keychain on macOS, elsewhere
// systemd-creds where it works and the file store otherwise; an explicit
// setting is used or reported, never replaced by another store.
func (m *Manager) resolve() (Store, Info, error) {
	set := m.setting()
	info := Info{Setting: set}
	files := FileStore(m.Dir)
	creds := credsStore{dir: m.Dir, run: m.run()}
	switch set {
	case Auto:
		// SULKY_TEST_KEYFILE stands in for the keychain on every OS, so
		// tests on Linux never reach systemd-creds or the person's
		// $SULKY_HOME/keys (docs/testing.md).
		_, hook := HookFromEnv()
		if m.goos() == "darwin" || (hook && m.System == nil) {
			info.Kind = Keychain
			return m.system(), info, nil
		}
		if err := m.probe(creds); err != nil {
			info.Kind, info.Path = File, m.Dir
			info.Detail = "systemd-creds is not usable here (" + err.Error() + ")"
			return files, info, nil
		}
		// New keys go to systemd-creds; one stored in the file store while
		// the probe failed (or before systemd was new enough) stays
		// readable, and is dropped when the key is set again.
		info.Kind, info.Path = SystemdCreds, m.Dir
		return layered{creds, files}, info, nil
	case Keychain:
		info.Kind = Keychain
		if m.goos() != "darwin" {
			return nil, info, fmt.Errorf("key_store = %q: the macOS keychain exists only on macOS (this is %s)", Keychain, m.goos())
		}
		return m.system(), info, nil
	case SystemdCreds:
		info.Kind, info.Path = SystemdCreds, m.Dir
		if m.goos() == "darwin" {
			return nil, info, fmt.Errorf("key_store = %q: systemd-creds is a Linux tool (this is macOS)", SystemdCreds)
		}
		if err := m.probe(creds); err != nil {
			return nil, info, fmt.Errorf("key_store = %q: %w", SystemdCreds, err)
		}
		return creds, info, nil
	case File:
		info.Kind, info.Path = File, m.Dir
		return files, info, nil
	}
	return nil, info, fmt.Errorf("key_store = %q: not one of %s", set, strings.Join(Settings, ", "))
}

// probe checks that `systemd-creds --user` really encrypts and decrypts
// here, with a dummy: the version alone proves nothing (no user manager,
// a kernel without what it needs). Cached, see probeRetry.
func (m *Manager) probe(c credsStore) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.probed && (m.probeOK || m.now().Sub(m.probeAt) < probeRetry) {
		return m.probeEr
	}
	m.probeEr = c.probe()
	m.probeOK, m.probed, m.probeAt = m.probeEr == nil, true, m.now()
	return m.probeEr
}

// layered is the auto store on Linux: writes go to the first store, reads
// ask each in turn, a delete removes the secret from all. A Set drops the
// copies in the later stores, so a plain file never outlives the
// encrypted one that replaced it.
type layered []Store

func (l layered) Get(service, account string) (string, error) {
	var first error
	for _, s := range l {
		v, err := s.Get(service, account)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, ErrNotFound) && first == nil {
			first = err
		}
	}
	if first != nil {
		return "", first
	}
	return "", ErrNotFound
}

func (l layered) Set(service, account, secret string) error {
	if err := l[0].Set(service, account, secret); err != nil {
		return err
	}
	for _, s := range l[1:] {
		if err := s.Delete(service, account); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("stored, but the older copy could not be removed: %w", err)
		}
	}
	return nil
}

func (l layered) Delete(service, account string) error {
	found := false
	for _, s := range l {
		err := s.Delete(service, account)
		switch {
		case err == nil:
			found = true
		case !errors.Is(err, ErrNotFound):
			return err
		}
	}
	if !found {
		return ErrNotFound
	}
	return nil
}

// execRun starts a command with stdin; on failure the error carries the
// command's stderr (never its stdout, which can hold a secret).
func execRun(ctx context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(string(stdin))
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return nil, fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return out, nil
}

// limitedBuffer keeps the first 512 bytes written to it.
type limitedBuffer struct{ b []byte }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := 512 - len(l.b); room > 0 {
		l.b = append(l.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return string(l.b) }

// DirFor is the key folder of a sulky home.
func DirFor(home string) string { return filepath.Join(home, "keys") }

// absent reports whether err says the file is not there.
func absent(err error) bool { return errors.Is(err, os.ErrNotExist) }
