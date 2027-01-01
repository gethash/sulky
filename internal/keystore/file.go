package keystore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxSecret bounds what a store file may hold; no key or token comes
// near it.
const maxSecret = 64 << 10

// FileName turns an account ("forge:github") into a file name: letters,
// digits, "-", "_" and a "." that is not the first character stay, every
// other byte becomes %XX. The escape keeps two accounts from sharing a
// file, and keeps ".", "..", a path separator or a hidden file out of the
// folder. A name ending in ".cred" has that dot escaped as well, so a
// plain file never collides with a systemd-creds file ("<name>.cred").
func FileName(account string) (string, error) {
	if account == "" {
		return "", fmt.Errorf("an empty account name")
	}
	var b strings.Builder
	for i := 0; i < len(account); i++ {
		switch c := account[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.' && i > 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	name := b.String()
	if len(name) > 200 {
		return "", fmt.Errorf("account name %q is too long", account)
	}
	if strings.HasSuffix(name, ".cred") {
		name = strings.TrimSuffix(name, ".cred") + "%2Ecred"
	}
	return name, nil
}

// FileStore keeps each secret in its own file in dir: the folder 0700, the
// file 0600, written atomically. What it protects against is Unix
// permissions only: another user of the machine cannot read it, a process
// of the same user can. That is all the macOS keychain gives against
// processes of the same user, too.
func FileStore(dir string) Store { return fileStore{dir: dir} }

type fileStore struct{ dir string }

func (s fileStore) path(account string) (string, error) {
	n, err := FileName(account)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dir, n), nil
}

func (s fileStore) Get(_, account string) (string, error) {
	p, err := s.path(account)
	if err != nil {
		return "", err
	}
	b, err := readPrivate(s.dir, p)
	if err != nil {
		return "", err
	}
	v := strings.TrimRight(string(b), "\r\n")
	if v == "" {
		return "", ErrNotFound
	}
	return v, nil
}

func (s fileStore) Set(_, account, secret string) error {
	p, err := s.path(account)
	if err != nil {
		return err
	}
	return writePrivate(s.dir, p, []byte(secret))
}

func (s fileStore) Delete(_, account string) error {
	p, err := s.path(account)
	if err != nil {
		return err
	}
	return removePrivate(p)
}

// checkDir refuses a store folder that others can enter or list, as ssh
// refuses a private key that others can read. A missing folder is not an
// error here: nothing is stored yet.
func checkDir(dir string) error {
	st, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s has mode %04o, so other users could read what is in it – refusing; run: chmod 700 %s", dir, st.Mode().Perm(), dir)
	}
	return nil
}

// readPrivate reads a secret file after checking that neither it nor its
// folder is open to group or others. A missing file is ErrNotFound.
func readPrivate(dir, path string) ([]byte, error) {
	if err := checkDir(dir); err != nil {
		if absent(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		if absent(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s has mode %04o, so other users could read it – refusing; run: chmod 600 %s", path, st.Mode().Perm(), path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSecret+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSecret {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxSecret)
	}
	return b, nil
}

// writePrivate replaces path with data atomically: a temporary file made
// 0600 in the same folder, synced, then renamed over the target, and the
// folder synced, so a crash leaves the old secret or the new one, never
// half of one. The folder is created 0700 and tightened if it is looser
// (sulky owns it).
func writePrivate(dir, path string, data []byte) error {
	if len(data) > maxSecret {
		return fmt.Errorf("a secret larger than %d bytes", maxSecret)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if st, err := os.Stat(dir); err == nil && st.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*") // 0600
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

func removePrivate(path string) error {
	if err := os.Remove(path); err != nil {
		if absent(err) {
			return ErrNotFound
		}
		return err
	}
	return nil
}
