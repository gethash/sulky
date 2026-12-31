package keystore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// credsTimeout bounds each systemd-creds call.
const credsTimeout = 10 * time.Second

// credsStore keeps each secret as a systemd credential, encrypted for the
// user (`systemd-creds --user`, systemd 256 or later) in
// <dir>/<account>.cred. The secret goes to the command through stdin and
// comes back through stdout, never as an argument. A credential is bound
// to its name (--name=<file name>), so a file renamed to another account
// does not decrypt.
//
// What it adds over the file store: the file alone is useless without the
// host's credential key, so a copy of the folder (a backup, a stolen
// disk) does not give the secrets away. Against a process of the same
// user on the same machine it protects no more than the file store: that
// process can run systemd-creds too.
type credsStore struct {
	dir string
	run Runner
}

func (s credsStore) path(account string) (name, path string, err error) {
	name, err = FileName(account)
	if err != nil {
		return "", "", err
	}
	return name, filepath.Join(s.dir, name+".cred"), nil
}

// credArgs is the argv after `systemd-creds` for one verb; both read
// stdin ("-") and write stdout ("-"), so the store does its own atomic
// file write.
func credArgs(verb, name string) []string {
	return []string{"--user", verb, "--name=" + name, "-", "-"}
}

func (s credsStore) call(verb, name string, stdin []byte) ([]byte, error) {
	if _, err := exec.LookPath("systemd-creds"); err != nil && s.run == nil {
		return nil, errors.New("systemd-creds is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), credsTimeout)
	defer cancel()
	run := s.run
	if run == nil {
		run = execRun
	}
	return run(ctx, stdin, "systemd-creds", credArgs(verb, name)...)
}

func (s credsStore) Get(_, account string) (string, error) {
	name, p, err := s.path(account)
	if err != nil {
		return "", err
	}
	enc, err := readPrivate(s.dir, p)
	if err != nil {
		return "", err
	}
	out, err := s.call("decrypt", name, enc)
	if err != nil {
		return "", fmt.Errorf("decrypt %s: %w", p, err)
	}
	v := strings.TrimRight(string(out), "\r\n")
	if v == "" {
		return "", ErrNotFound
	}
	return v, nil
}

func (s credsStore) Set(_, account, secret string) error {
	name, p, err := s.path(account)
	if err != nil {
		return err
	}
	out, err := s.call("encrypt", name, []byte(secret))
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return errors.New("systemd-creds encrypted to nothing")
	}
	return writePrivate(s.dir, p, out)
}

func (s credsStore) Delete(_, account string) error {
	_, p, err := s.path(account)
	if err != nil {
		return err
	}
	return removePrivate(p)
}

// probe encrypts and decrypts a dummy, so "systemd-creds --user works" is
// something observed, not read off a version string.
func (s credsStore) probe() error {
	const name, dummy = "sulky-probe", "sulky-probe-value"
	enc, err := s.call("encrypt", name, []byte(dummy))
	if err != nil {
		return err
	}
	dec, err := s.call("decrypt", name, enc)
	if err != nil {
		return err
	}
	if strings.TrimRight(string(dec), "\r\n") != dummy {
		return errors.New("systemd-creds returned another value than it was given")
	}
	return nil
}
