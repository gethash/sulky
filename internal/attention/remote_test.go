package attention

import (
	"bytes"
	"errors"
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

// TestRemoteContentCostEscapes: a text costs what the daemon measures,
// its JSON-escaped string (not the attachment's base64); an image its
// base64.
func TestRemoteContentCostEscapes(t *testing.T) {
	text := Attachment{Data: []byte("<<<>>>&&&"), MimeType: "text/plain", Name: "x"}
	if got, want := ContentCost(text), 9*6+2+1+128; got != want {
		t.Errorf("text cost = %d, want %d (escaped, not base64)", got, want)
	}
	img := Attachment{Data: make([]byte, 3), MimeType: "image/png", Name: "p.png"}
	if got, want := ContentCost(img), 4+5+128; got != want {
		t.Errorf("image cost = %d, want %d", got, want)
	}
}

// TestPlanRemote: a picture or text that fits goes as content, anything
// else is uploaded, and a file over the picture limit is not even read.
func TestPlanRemote(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("IHDR")...)
	reads := 0
	read := func(b []byte) func() ([]byte, error) {
		return func() ([]byte, error) { reads++; return b, nil }
	}
	for _, c := range []struct {
		name    string
		data    []byte
		size    int64
		upload  bool
		wantMim string
	}{
		{"small png", png, int64(len(png)), false, "image/png"},
		{"text", []byte("hello\n"), 6, false, "text/plain"},
		{"pdf", []byte("%PDF-1.7\x00\x01"), 10, true, ""},
		{"text over 1 MB", bytes.Repeat([]byte("a"), RemoteMaxText+1), RemoteMaxText + 1, true, ""},
		{"bmp", []byte("BM........................"), 26, true, ""},
		{"png over 5 MB as sent", append(append([]byte{}, png[:8]...), make([]byte, 3932161)...), 3932169, true, ""},
	} {
		p, err := PlanRemote("f", c.size, read(c.data))
		if err != nil || p.Upload != c.upload || p.Attachment.MimeType != c.wantMim {
			t.Errorf("%s: %+v, %v", c.name, p, err)
		}
	}
	reads = 0
	if p, err := PlanRemote("big.bin", RemoteMaxImage+1, read(nil)); err != nil || !p.Upload || reads != 0 {
		t.Errorf("a big file: %+v %v, read %d times", p, err, reads)
	}
	if _, err := PlanRemote("f", 3, func() ([]byte, error) { return nil, errors.New("disk on fire") }); err == nil {
		t.Error("a failed read was not reported")
	}
}
