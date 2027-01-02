package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
)

func wsGetCmd() *cobra.Command {
	var q api.WorkspaceBlobParams
	var out string
	var force bool
	c := &cobra.Command{
		Use:   "get <workspace> <path>",
		Short: "Download a file of a workspace, byte for byte",
		Long: long("Copies a file from the workspace, which may be on another machine: in chunks of up to 4 MiB, the hash of the whole file checked at the end, written to a temporary file that replaces the target only once it is whole. The target is the file's name in the current directory, or -o; `-o -` writes to standard output. An existing target is not replaced without --force.",
			"A file of a repo of the workspace, as `sulky ws cat` reads it, or of the workspace's .sulky/uploads folder, which ws cat does not read; never the repo's .git folder, a link or a file with other names. With --commit, or in an archived workspace, the file comes from that tree as it is stored."),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			q.Workspace, q.Path = args[0], args[1]
			if out == "" {
				out = path.Base(filepath.ToSlash(q.Path))
			}
			cl, err := client()
			if err != nil {
				return err
			}
			defer cl.Close()
			size, sum, err := downloadBlob(func(off int64) (api.WorkspaceBlobResult, error) {
				p := q
				p.Offset = off
				var r api.WorkspaceBlobResult
				return r, callOn(cl, api.MWorkspaceBlob, p, &r)
			}, out, force, os.Stdout)
			if err != nil {
				return err
			}
			if out != "-" {
				fmt.Fprintf(os.Stderr, "%s: %s, sha256 %s\n", out, humanSize(size), sum[:12])
			}
			return nil
		},
	}
	repoFlag(c, &q.Repo)
	c.Flags().StringVarP(&out, "output", "o", "", "write to this `file` (default: the file's name here; - for standard output)")
	c.Flags().BoolVarP(&force, "force", "f", false, "replace an existing target")
	c.Flags().StringVar(&q.Commit, "commit", "", "read the file from this `commit` of the repo")
	c.Flags().Int64Var(&q.Turn, "turn", 0, "read the archived turn ending at this sequence")
	c.Flags().StringVar(&q.Session, "session", "", "session of the archived turn (default: newest for --turn)")
	return c
}

// downloadBlob reads a file through next (the chunk at an offset, as
// workspace.blob answers it) into dst, or into stdout for "-", and returns
// its size and SHA-256. It fails when a chunk comes from another state of
// the file than the first (a changed size or hash), when the answer stops
// short of the size, and when the bytes written do not hash to what the
// daemon said the whole file hashes to. A file target is written to a
// temporary file next to it and renamed only once all of that holds, so a
// failed download leaves nothing behind.
func downloadBlob(next func(off int64) (api.WorkspaceBlobResult, error), dst string, force bool, stdout io.Writer) (int64, string, error) {
	var w io.Writer = stdout
	var tmp *os.File
	if dst != "-" {
		if _, err := os.Lstat(dst); err == nil && !force {
			return 0, "", fmt.Errorf("%s exists (--force replaces it)", dst)
		}
		var err error
		if tmp, err = os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".part-*"); err != nil {
			return 0, "", err
		}
		defer func() {
			if tmp != nil {
				tmp.Close()
				os.Remove(tmp.Name())
			}
		}()
		w = tmp
	}
	h := sha256.New()
	var first api.WorkspaceBlobResult
	for off := int64(0); ; {
		r, err := next(off)
		if err != nil {
			return 0, "", err
		}
		if off == 0 {
			first = r
		} else if r.Size != first.Size || r.SHA256 != first.SHA256 {
			return 0, "", errors.New("the file changed while it was downloaded: try again")
		}
		if len(r.Data) != r.Length || r.Offset != off {
			return 0, "", errors.New("the daemon's answer does not fit the request")
		}
		if _, err := w.Write(r.Data); err != nil {
			return 0, "", err
		}
		h.Write(r.Data)
		off += int64(len(r.Data))
		if off >= first.Size {
			break
		}
		if len(r.Data) == 0 {
			return 0, "", fmt.Errorf("the file ended at %d of %d bytes", off, first.Size)
		}
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if sum != first.SHA256 {
		return 0, "", fmt.Errorf("the download's sha256 %s is not the file's %s", sum, first.SHA256)
	}
	if tmp != nil {
		if err := tmp.Chmod(0o644); err != nil {
			return 0, "", err
		}
		if err := tmp.Close(); err != nil {
			return 0, "", err
		}
		name := tmp.Name()
		tmp = nil
		if err := os.Rename(name, dst); err != nil {
			os.Remove(name)
			return 0, "", err
		}
	}
	return first.Size, sum, nil
}
