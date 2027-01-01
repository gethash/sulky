package daemon_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/attention"
	"github.com/gethash/sulky/internal/store"
)

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// binaryBytes is n bytes that are no text: every byte value, repeated.
func binaryBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

// TestWorkspaceBlob: workspace.blob gives a file's bytes in chunks with
// the hash of the whole file, under the rules of workspace.file (a repo of
// the workspace or its uploads, never git's directory, a link or a file
// with other names), and from a commit's tree as git stores it.
func TestWorkspaceBlob(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "feat"}, &w)
	root := w.Repos[0].Path
	outside := t.TempDir()

	data := binaryBytes(10_000)
	os.WriteFile(filepath.Join(root, "bin.dat"), data, 0o644)
	os.MkdirAll(filepath.Join(root, ".sulky", "uploads"), 0o755)
	os.WriteFile(filepath.Join(root, ".sulky", "uploads", "up.bin"), data[:100], 0o644)

	blob := func(p api.WorkspaceBlobParams) (api.WorkspaceBlobResult, error) {
		var r api.WorkspaceBlobResult
		p.Workspace = "web/feat"
		return r, e.call(api.MWorkspaceBlob, p, &r)
	}

	// Chunks with offsets reassemble to the file; every chunk carries the
	// hash of the whole file.
	var got []byte
	for off := int64(0); ; {
		r, err := blob(api.WorkspaceBlobParams{Path: "bin.dat", Offset: off, Length: 3000})
		if err != nil {
			t.Fatal(err)
		}
		if r.Size != int64(len(data)) || r.SHA256 != sum(data) || r.Offset != off || r.Length != len(r.Data) || r.Path != "bin.dat" || r.Repo != "site" || r.MTime == 0 {
			t.Fatalf("chunk at %d: %+v", off, r)
		}
		if len(r.Data) == 0 {
			break
		}
		got = append(got, r.Data...)
		off += int64(r.Length)
	}
	if !bytes.Equal(got, data) {
		t.Fatalf("reassembled %d bytes differ from the file's %d", len(got), len(data))
	}
	// The default length is the whole file here; an absolute path works.
	if r, err := blob(api.WorkspaceBlobParams{Path: filepath.Join(root, "bin.dat")}); err != nil || !bytes.Equal(r.Data, data) {
		t.Fatalf("absolute path: %v", err)
	}
	if _, err := blob(api.WorkspaceBlobParams{Path: "bin.dat", Offset: int64(len(data)) + 1}); err == nil {
		t.Error("an offset past the end was served")
	}
	if _, err := blob(api.WorkspaceBlobParams{Path: "bin.dat", Offset: -1}); err == nil {
		t.Error("a negative offset was served")
	}

	// A file changed in place is a new state: new size, new hash.
	os.WriteFile(filepath.Join(root, "bin.dat"), data[:5000], 0o644)
	if r, err := blob(api.WorkspaceBlobParams{Path: "bin.dat"}); err != nil || r.Size != 5000 || r.SHA256 != sum(data[:5000]) {
		t.Fatalf("after a change: %+v %v", r, err)
	}

	// A chunk is at most api.MaxBlobChunk, however much is asked for.
	big := binaryBytes(api.MaxBlobChunk + 10)
	os.WriteFile(filepath.Join(root, "big.dat"), big, 0o644)
	for _, length := range []int{0, 100 << 20} {
		r, err := blob(api.WorkspaceBlobParams{Path: "big.dat", Length: length})
		if err != nil || r.Length != api.MaxBlobChunk || !bytes.Equal(r.Data, big[:api.MaxBlobChunk]) || r.Size != int64(len(big)) || r.SHA256 != sum(big) {
			t.Fatalf("length %d: got %d bytes (%v)", length, r.Length, err)
		}
	}
	if r, err := blob(api.WorkspaceBlobParams{Path: "big.dat", Offset: api.MaxBlobChunk}); err != nil || !bytes.Equal(r.Data, big[api.MaxBlobChunk:]) {
		t.Fatalf("the rest: %v", err)
	}

	// Uploads are allowed.
	if r, err := blob(api.WorkspaceBlobParams{Path: ".sulky/uploads/up.bin"}); err != nil || !bytes.Equal(r.Data, data[:100]) || r.Path != ".sulky/uploads/up.bin" {
		t.Fatalf("upload: %+v %v", r, err)
	}

	// Refused: outside the roots, git's directory (any case), a link, a
	// directory on the way that links out, a hard link, a directory.
	os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600)
	os.Symlink("/etc/hosts", filepath.Join(root, "hosts"))
	os.Symlink(filepath.Join(root, "bin.dat"), filepath.Join(root, "alias"))
	os.Symlink(outside, filepath.Join(root, "esc"))
	if err := os.Link(filepath.Join(outside, "secret"), filepath.Join(root, "hard")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../x", "/etc/hosts", filepath.Join(outside, "secret"), ".git/HEAD", ".GIT/config", "hosts", "alias", "esc/secret", "hard", ".sulky", "."} {
		if r, err := blob(api.WorkspaceBlobParams{Path: p}); err == nil {
			t.Errorf("%s: served %d bytes", p, r.Length)
		}
	}

	// A commit's tree: the bytes as committed, not as the file is now.
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	committed := binaryBytes(7000)
	os.WriteFile(filepath.Join(root, "bin.dat"), committed, 0o644)
	git("add", "bin.dat")
	git("commit", "-q", "-m", "binary")
	commit := git("rev-parse", "HEAD")
	os.WriteFile(filepath.Join(root, "bin.dat"), []byte("later"), 0o644)
	got = nil
	for off := int64(0); off < int64(len(committed)); {
		r, err := blob(api.WorkspaceBlobParams{Path: "bin.dat", Commit: commit, Offset: off, Length: 2500})
		if err != nil || r.Size != int64(len(committed)) || r.SHA256 != sum(committed) || r.Length == 0 {
			t.Fatalf("commit chunk at %d: %+v %v", off, r, err)
		}
		got = append(got, r.Data...)
		off += int64(r.Length)
	}
	if !bytes.Equal(got, committed) {
		t.Fatalf("commit: %d bytes differ from what was committed", len(got))
	}
	for _, p := range []api.WorkspaceBlobParams{
		{Path: "bin.dat", Commit: "HEAD"},                  // a revision, not a commit id
		{Path: "bin.dat", Commit: "main~1"},                // likewise
		{Path: "missing.dat", Commit: commit},              // not in the tree
		{Path: ".git/HEAD", Commit: commit},                // git's directory is no file of the tree
		{Path: "../bin.dat", Commit: commit},               // leaves the repo
		{Path: "bin.dat", Commit: strings.Repeat("0", 40)}, // no such commit
	} {
		if r, err := blob(p); err == nil {
			t.Errorf("%+v: served %d bytes", p, r.Length)
		}
	}
}

// TestWorkspaceBlobArchived: the files of an archived workspace come from
// its snapshot, as workspace.file reads them.
func TestWorkspaceBlobArchived(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "old", Prompt: "WRITE:first.txt"}, &w)
	e.waitSummary(w.Ref(), "wrote first.txt")
	e.must(api.MSessionStop, api.Target{Workspace: w.Ref()}, nil)
	e.waitEnded(w.Ref())
	e.must(api.MWorkspaceArchive, api.WorkspaceArchiveParams{Workspace: w.Ref(), Force: true}, nil)
	e.eventually(10*time.Second, "the snapshot holds the file", func() bool {
		var r api.WorkspaceBlobResult
		return e.call(api.MWorkspaceBlob, api.WorkspaceBlobParams{Workspace: w.ID, Path: "first.txt"}, &r) == nil && string(r.Data) == "written 1\n"
	})
	var r api.WorkspaceBlobResult
	e.must(api.MWorkspaceBlob, api.WorkspaceBlobParams{Workspace: w.ID, Path: "first.txt", Offset: 3, Length: 4}, &r)
	if string(r.Data) != "tten" || r.Size != 10 || r.SHA256 != sum([]byte("written 1\n")) || r.Path != "first.txt" {
		t.Fatalf("a chunk of the snapshot: %+v", r)
	}
	for _, p := range []string{".git/HEAD", "nope.txt", "../x"} {
		if err := e.call(api.MWorkspaceBlob, api.WorkspaceBlobParams{Workspace: w.ID, Path: p}, nil); err == nil {
			t.Errorf("%s: served from the snapshot", p)
		}
	}
}

// TestSessionImage: session.image sends an image that a message names, from
// anywhere, and nothing else.
func TestSessionImage(t *testing.T) {
	e := factsEnv(t)
	var w store.Workspace
	e.must(api.MWorkspaceCreate, api.WorkspaceCreateParams{Project: "web", Name: "shots"}, &w)
	root := w.Repos[0].Path
	dir := t.TempDir() // outside the workspace, as /tmp is

	var pic bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 2)))
	write := func(path string, b []byte) string {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	shot := write(filepath.Join(dir, "shot.png"), pic.Bytes())
	write(filepath.Join(dir, "other.png"), pic.Bytes()) // exists, but nobody names it
	fake := write(filepath.Join(dir, "fake.png"), []byte("<html>not a picture</html>"))
	vector := write(filepath.Join(dir, "logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	huge := write(filepath.Join(dir, "huge.png"), append(append([]byte{}, pic.Bytes()...), make([]byte, api.MaxSessionImage)...))
	write(filepath.Join(root, "rel.png"), pic.Bytes())
	link := filepath.Join(dir, "link.png")
	os.Symlink(shot, link)
	// A message that names these, each the way an agent writes it.
	text := fmt.Sprintf("see ![shot](%s) and ![f](%s) and ![v](%s) and ![h](%s) and ![l](%s) and ![r](rel.png) and file://%s.", shot, fake, vector, huge, link, shot)
	var s store.Session
	e.must(api.MSessionStart, api.SessionStartParams{Workspace: "web/shots", Prompt: text}, &s)
	var msg, prompt int64
	e.eventually(10*time.Second, "the agent's echo in the transcript", func() bool {
		var tr api.SessionTranscriptResult
		e.must(api.MSessionTranscript, api.SessionTranscriptParams{Target: api.Target{Session: s.ID}}, &tr)
		msg, prompt = 0, 0
		for _, en := range tr.Entries {
			switch en.Kind {
			case attention.KindMessage:
				if strings.HasSuffix(en.Text, text) {
					msg = en.Seq
				}
			case attention.KindPrompt:
				prompt = en.Seq
			}
		}
		return msg != 0 && prompt != 0
	})
	image := func(seq int64, src string) (api.SessionImageResult, error) {
		var r api.SessionImageResult
		return r, e.call(api.MSessionImage, api.SessionImageParams{Target: api.Target{Session: s.ID}, Seq: seq, Src: src}, &r)
	}

	// A src the message names: an absolute path, a path relative to the
	// session's directory, a file:// URL.
	for _, src := range []string{shot, "rel.png", "file://" + shot} {
		r, err := image(msg, src)
		if err != nil || !bytes.Equal(r.Data, pic.Bytes()) || r.Mime != "image/png" || r.Size != int64(pic.Len()) || r.SHA256 != sum(pic.Bytes()) {
			t.Errorf("%s: %+v %v", src, r.Mime, err)
		}
	}
	// By workspace instead of session, too.
	var viaWS api.SessionImageResult
	e.must(api.MSessionImage, api.SessionImageParams{Target: api.Target{Workspace: "web/shots"}, Seq: msg, Src: shot}, &viaWS)
	if viaWS.SHA256 != sum(pic.Bytes()) {
		t.Errorf("by workspace: %+v", viaWS.Mime)
	}

	// Refused: not named by the message, not named at that seq, no message
	// there, not an image by its bytes, an SVG, over the limit, a link.
	for name, c := range map[string]struct {
		seq int64
		src string
	}{
		"not named":               {msg, filepath.Join(dir, "other.png")},
		"part of a longer name":   {msg, shot[:len(shot)-len(".png")]},
		"a tail of a path":        {msg, shot[1:]},
		"a prompt, not a message": {prompt, shot},
		"no message at that seq":  {msg + 1000, shot},
		"fake image":              {msg, fake},
		"svg":                     {msg, vector},
		"over the limit":          {msg, huge},
		"a link":                  {msg, link},
		"a web address":           {msg, "https://example.com/a.png"},
		"empty":                   {msg, ""},
	} {
		if r, err := image(c.seq, c.src); err == nil {
			t.Errorf("%s: sent %d bytes", name, r.Size)
		}
	}
}
