package upload

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Pattern is the line that keeps git from seeing the uploads.
const Pattern = Parent + "/"

// ExcludeFile finds the info/exclude file of the repository whose working
// tree is wsPath: for a worktree, the one in the common git directory
// (what `git rev-parse --git-path info/exclude` says, read from the files
// instead of asked from git, so no process runs and no repo config is
// read). "" when wsPath is no working tree root (a folder without git, or
// the root of a workspace of several repos).
func ExcludeFile(wsPath string) string {
	dotGit := filepath.Join(wsPath, ".git")
	fi, err := os.Lstat(dotGit)
	if err != nil {
		return ""
	}
	gitDir := dotGit
	if !fi.IsDir() {
		b, err := os.ReadFile(dotGit)
		if err != nil {
			return ""
		}
		rest, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
		if !ok {
			return ""
		}
		gitDir = strings.TrimSpace(rest)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(wsPath, gitDir)
		}
	}
	if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		common := strings.TrimSpace(string(b))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitDir, common)
		}
		gitDir = common
	}
	return filepath.Join(gitDir, "info", "exclude")
}

// Exclude adds ".sulky/" to the repository's info/exclude, once: the
// uploads never show in status or a diff and no agent's `git add .` takes
// them. A tree that is not a repo root has nothing to add it to.
func Exclude(wsPath string) error {
	file := ExcludeFile(wsPath)
	if file == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l == Pattern || l == "/"+Pattern || l == Parent {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	line := Pattern + "\n"
	if len(b) > 0 && b[len(b)-1] != '\n' {
		line = "\n" + line
	}
	_, werr := f.WriteString(line)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}
