package api

import "github.com/gethash/sulky/internal/upload"

// Uploads: a client sends a file to a workspace on the daemon's machine in
// chunks, and prompts with the path the daemon returns (Attachment.Path).
// The file lands in <workspace>/.sulky/uploads/<short id>-<name>; git never
// sees it (info/exclude), and the agent reads it through a resource_link
// under its own permission rules. begin names the file and what it must
// hash to, put appends chunks in order, commit checks size and hash and
// moves the file into place. An upload nobody put to for 10 minutes is
// dropped. Limits are [daemon] upload_max, upload_quota and upload_keep.
const (
	MUploadBegin  = "upload.begin"  // params UploadBeginParams; result UploadBeginResult
	MUploadPut    = "upload.put"    // params UploadPutParams; result UploadPutResult
	MUploadCommit = "upload.commit" // params UploadCommitParams; result UploadCommitResult
	MUploadAbort  = "upload.abort"  // params UploadAbortParams; result {}
	MUploadDelete = "upload.delete" // params UploadDeleteParams; result {}
)

// UploadChunk is the most raw bytes one upload.put carries.
const UploadChunk = upload.ChunkSize

// UploadBeginParams starts an upload to a workspace. Name is only a
// suggestion: the daemon keeps its last path element, without control
// characters or a leading dot, at most 120 bytes. SHA256 is the file's
// hash in hex.
type UploadBeginParams struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

// UploadBeginResult: ID names the upload in the calls after; Chunk is the
// most bytes a put takes; Max is the most one file may be and Free what
// the workspace's quota still holds, both in bytes, so a client can show
// them before it reads the next file.
type UploadBeginResult struct {
	ID    string `json:"id"`
	Chunk int    `json:"chunk"`
	Max   int64  `json:"max"`
	Free  int64  `json:"free"`
}

// UploadPutParams appends Data (raw bytes; JSON carries them as base64) at
// Offset, which must be what the upload has received so far, in order.
type UploadPutParams struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset"`
	Data   []byte `json:"data"`
}

// UploadPutResult: how many bytes the upload holds now. A refused put
// (wrong offset) sends it as the error's data, so a client that lost track
// can continue from there.
type UploadPutResult struct {
	Received int64 `json:"received"`
}

type UploadCommitParams struct {
	ID string `json:"id"`
}

// UploadCommitResult: Path is where the file is on the daemon's machine,
// to send as Attachment.Path; Relative is the same under the workspace.
type UploadCommitResult struct {
	Path     string `json:"path"`
	Relative string `json:"relative"`
	Name     string `json:"name"` // the name as kept
	Size     int64  `json:"size"`
}

// UploadAbortParams drops an upload and its partial file; an upload that
// is gone already is no error.
type UploadAbortParams struct {
	ID string `json:"id"`
}

// UploadDeleteParams removes one committed upload from a workspace, for a
// client whose person took its chip away or dropped the draft. Name is the
// file as stored in .sulky/uploads: the last element of
// UploadCommitResult.Relative, with the short id before the name
// ("a1b2c3-shot.png"). UploadCommitResult.Name is that without the short
// id and does not do. The whole Relative (".sulky/uploads/a1b2c3-shot.png")
// is accepted too; anything else (another folder, "..", a part file of an
// upload in flight) is refused. A file that is gone already, or a workspace
// with no uploads folder, is no error.
type UploadDeleteParams struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
}
