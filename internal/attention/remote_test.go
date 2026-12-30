package attention

import (
	"bytes"
	"strings"
	"testing"
)

// TestRemoteContentAttachment: what --attach sends as content to a daemon
// on another machine: the images providers accept within the size limit,
// text within its limit, and nothing else.
func TestRemoteContentAttachment(t *testing.T) {
	pngHeader := []byte("\x89PNG\r\n\x1a\n")
	smallPNG := append(append([]byte{}, pngHeader...), []byte("IHDR")...)
	// 3,932,160 bytes base64-encode to exactly 5 MiB; one byte more goes over.
	exact := append(append([]byte{}, pngHeader...), make([]byte, 3932160-len(pngHeader))...)
	over := append(append([]byte{}, pngHeader...), make([]byte, 3932161-len(pngHeader))...)

	for _, c := range []struct {
		name     string
		data     []byte
		wantMime string
		wantErr  string
	}{
		{"small png", smallPNG, "image/png", ""},
		{"png at 5 MiB as sent", exact, "image/png", ""},
		{"png over 5 MiB as sent", over, "", "image is over 5 MB as sent"},
		{"bmp", []byte("BM........................"), "", "only PNG, JPEG, GIF and WebP images can be sent"},
		{"text", []byte("hello\n"), "text/plain", ""},
		{"text over 1 MiB", bytes.Repeat([]byte("a"), (1<<20)+1), "", "text is over 1 MB"},
		{"nul byte", []byte("ab\x00cd"), "", "takes only images and text files"},
		{"invalid utf-8", []byte{0xff, 0xfe, 0x00, 0x41}, "", "takes only images and text files"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, err := ContentAttachment("file", c.data)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if a.MimeType != c.wantMime || !bytes.Equal(a.Data, c.data) || a.Name != "file" || a.Path != "" {
				t.Errorf("got mime %q, name %q, %d bytes, path %q", a.MimeType, a.Name, len(a.Data), a.Path)
			}
		})
	}
}

// TestRemoteContentCost: the cost is the attachment's JSON length, what
// the daemon measures.
func TestRemoteContentCost(t *testing.T) {
	a := Attachment{Data: []byte("hello\n"), MimeType: "text/plain", Name: "file"}
	if got, want := ContentCost(a), len(`{"data":"aGVsbG8K","mime_type":"text/plain","name":"file"}`); got != want {
		t.Errorf("ContentCost = %d, want %d", got, want)
	}
}
