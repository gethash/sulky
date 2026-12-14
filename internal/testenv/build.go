package testenv

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Bins are the binaries built for a test binary run.
type Bins struct {
	Dir   string // this run's own directory, with links to the cached binaries
	Sulky string
	Fake  string
	race  string   // GORACE log directory, empty without SULKY_RACE
	cover string   // GOCOVERDIR, empty without SULKY_COVER
	flags []string // build flags for sulky (-race, -cover)
	cache string   // the build directory for flags (cacheDir)
	srcs  *sources
}

// sources are what the binaries are built from, opened by Track so that
// go test's result cache keys on them.
type sources struct {
	paths []string
	once  sync.Once
}

const (
	sulkyPkg = "github.com/gethash/sulky/cmd/sulky"
	fakePkg  = "github.com/gethash/sulky/internal/acp/acptest/fakeagent"
)

// Build builds sulky and the fake agent into a directory shared by every
// test process of this checkout and these build flags, and links them
// into a fresh temporary directory (Dir), so each test binary run still
// has paths of its own (the daemon tests find processes left behind by
// that path). go build skips a target whose build ID still matches, so
// only a change relinks.
//
// go test caches a test's result by the test binary and by the files and
// variables the test read, not by the binaries it runs: Build opens the
// binaries' sources (see Track), so that a change to cmd/sulky or the fake
// agent alone reruns the tests that use them.
func Build() (Bins, error) {
	dir, err := os.MkdirTemp("", "sulky-bin")
	if err != nil {
		return Bins{}, err
	}
	b := Bins{Dir: dir, Sulky: filepath.Join(dir, "sulky"), Fake: filepath.Join(dir, "fakeagent"), srcs: &sources{}}
	if os.Getenv("SULKY_RACE") != "" {
		b.flags = append(b.flags, "-race")
		b.race = filepath.Join(dir, "race")
		if err := os.Mkdir(b.race, 0o700); err != nil {
			return b, err
		}
	}
	if d := os.Getenv("SULKY_COVER"); d != "" {
		b.flags = append(b.flags, "-cover", "-coverpkg=github.com/gethash/sulky/...")
		if err := os.MkdirAll(d, 0o755); err != nil {
			return b, err
		}
		b.cover = d
	}
	root, err := moduleRoot()
	if err != nil {
		return b, err
	}
	// Listing the sources needs no lock: it runs while this process waits
	// for one and builds.
	var (
		list             sync.WaitGroup
		wg               sync.WaitGroup
		errS, errF, errL error
	)
	list.Go(func() { b.srcs.paths, errL = sourcePaths(root) })
	defer list.Wait()
	if b.cache, err = cacheDir(root, b.flags); err != nil {
		return b, err
	}
	unlock, err := lock(b.cache)
	if err != nil {
		return b, err
	}
	defer unlock()
	if err := os.WriteFile(filepath.Join(b.cache, rootFile), []byte(root), 0o644); err != nil {
		return b, err
	}
	wg.Go(func() { errS = build(filepath.Join(b.cache, "sulky"), sulkyPkg, b.flags) })
	wg.Go(func() { errF = build(filepath.Join(b.cache, "fakeagent"), fakePkg, nil) })
	wg.Wait()
	list.Wait()
	if err := errors.Join(errS, errF, errL); err != nil {
		return b, err
	}
	openAll(b.srcs.paths)
	if err := link(filepath.Join(b.cache, "sulky"), b.Sulky); err != nil {
		return b, err
	}
	return b, link(filepath.Join(b.cache, "fakeagent"), b.Fake)
}

// Track opens the binaries' sources and reads the variables Build reads,
// so that go test's result cache keys on them. go test records this only
// while tests run, not in TestMain: a TestMain that calls Build has its
// tests call Track. Only the first call does anything.
func (b Bins) Track() {
	if b.srcs == nil {
		return
	}
	b.srcs.once.Do(func() {
		os.Getenv("SULKY_RACE")
		os.Getenv("SULKY_COVER")
		openAll(b.srcs.paths)
	})
}

// openAll opens and closes each path: go test hashes a directory it saw
// opened by its listing (each entry's size and modification time), a file
// by its size and modification time. A listing is what makes a new file in
// a package count; it also covers the package's _test.go files, so editing
// a test in a package sulky imports reruns the tests that use the binaries
// as well (more often than needed, never too seldom).
func openAll(paths []string) {
	for _, p := range paths {
		if f, err := os.Open(p); err == nil {
			f.Close()
		}
	}
}

// BuildSulky builds sulky to out with the same instrumentation as
// b.Sulky; a non-empty version is set as with `make build` (an update to a
// newer binary). Each version has its own cached binary.
func (b Bins) BuildSulky(out, version string) error {
	flags := b.flags
	name := "sulky"
	if version != "" {
		flags = append(slices.Clip(flags), "-ldflags", "-X main.version="+version)
		name += "-" + strings.ReplaceAll(version, "/", "_")
	}
	unlock, err := lock(b.cache)
	if err != nil {
		return err
	}
	defer unlock()
	cached := filepath.Join(b.cache, name)
	if err := build(cached, sulkyPkg, flags); err != nil {
		return err
	}
	return link(cached, out)
}

func build(out, pkg string, flags []string) error {
	args := append(append([]string{"build"}, flags...), "-o", out, pkg)
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("build %s: %v\n%s", pkg, err, out)
	}
	return nil
}

// Remove deletes this run's links; the cached binaries stay.
func (b Bins) Remove() { os.RemoveAll(b.Dir) }

// moduleRoot is the directory of the go.mod above the working directory
// (a test runs in its package's directory).
func moduleRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for d := wd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no go.mod above %s", wd)
		}
	}
}

// cacheDir is the build directory for this checkout and these build
// flags under the user's cache directory: race and coverage builds, and
// other checkouts (worktrees), never replace each other's binaries.
// It also prunes the directories of others (prune).
func cacheDir(root string, flags []string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	base = filepath.Join(base, "sulky-testbins")
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s", root, strings.Join(flags, " "), runtime.Version())
	for _, k := range []string{"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOEXPERIMENT"} {
		fmt.Fprintf(h, "\x00%s=%s", k, os.Getenv(k))
	}
	dir := filepath.Join(base, hex.EncodeToString(h.Sum(nil))[:16])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	prune(base, dir, now.Add(-7*24*time.Hour))
	return dir, nil
}

// rootFile names the checkout a build directory belongs to; Build writes
// it under the directory's lock.
const rootFile = "root"

// prune removes the build directories under base that no test process
// holds and that belong to a checkout that is gone (a removed worktree)
// or were last used before cutoff.
func prune(base, keep string, cutoff time.Time) {
	gone := func(dir string) bool {
		root, err := os.ReadFile(filepath.Join(dir, rootFile))
		if err != nil || len(root) == 0 {
			return false // unknown: only the age counts
		}
		_, err = os.Stat(filepath.Join(string(root), "go.mod"))
		return errors.Is(err, fs.ErrNotExist)
	}
	stale := func(dir string) bool {
		info, err := os.Stat(dir)
		return err == nil && info.ModTime().Before(cutoff)
	}
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		dir := filepath.Join(base, e.Name())
		if dir == keep || !e.IsDir() || !gone(dir) && !stale(dir) {
			continue
		}
		// The lock is on the directory itself: a lock file created here
		// would make the directory look used.
		f, err := os.Open(dir)
		if err != nil {
			continue
		}
		// Asked again under the lock: a test process may have taken the
		// directory up since (cacheDir touches it before locking).
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil && (gone(dir) || stale(dir)) {
			os.RemoveAll(dir)
		}
		f.Close()
	}
}

// lock locks dir (flock on the directory): the test processes of several
// packages build into the same directory at once. A lock on a directory
// that prune removed meanwhile protects nothing, so then it starts over.
func lock(dir string) (unlock func(), err error) {
	for {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		f, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			f.Close()
			return nil, err
		}
		held, err1 := f.Stat()
		now, err2 := os.Stat(dir)
		if err1 == nil && err2 == nil && os.SameFile(held, now) {
			return func() { f.Close() }, nil
		}
		f.Close()
	}
}

// link puts the cached binary src at dst, replacing what is there. A hard
// link is safe: go build replaces a stale target with a new file instead
// of writing into it, so a link keeps the binary it was made from. Across
// file systems it copies.
func link(src, dst string) error {
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if os.Link(src, dst) == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// sourcePaths lists what sulky and the fake agent are built from inside
// the module: every package's directory, embedded files, go.mod and
// go.sum. Code outside the module is covered by the test binary's own
// cache key or by go.sum.
func sourcePaths(root string) ([]string, error) {
	cmd := exec.Command("go", "list", "-deps", "-f",
		"{{if and .Module .Module.Main}}{{.Dir}}{{range .EmbedFiles}}\n{{$.Dir}}/{{.}}{{end}}{{end}}",
		sulkyPkg, fakePkg)
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v\n%s", err, stderr.String())
	}
	paths := []string{filepath.Join(root, "go.mod"), filepath.Join(root, "go.sum")}
	for l := range strings.Lines(string(out)) {
		if l = strings.TrimSpace(l); l != "" {
			paths = append(paths, l)
		}
	}
	return paths, nil
}
