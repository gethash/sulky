package attention

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Limits for attachments sent as content to a daemon on another machine.
// They mirror internal/supervisor/attach.go (a test there checks they stay
// equal): the daemon measures a size as sent (base64, JSON escapes), and
// the margin leaves room for the prompt's own text and the frame's JSON.
const (
	RemoteMaxImage    = 5 << 20
	RemoteMaxText     = 1 << 20
	RemoteMaxTotal    = 20 << 20
	RemoteTotalMargin = 512 << 10
)

// ContentAttachment builds an attachment from a file's content: a daemon
// on another machine cannot read this machine's files, so what --attach
// names goes as content instead of a path. Only the images providers
// accept and text files are sent; anything else fails here, before the
// prompt goes out.
func ContentAttachment(name string, data []byte) (Attachment, error) {
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "image/") {
		switch mime {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			if base64.StdEncoding.EncodedLen(len(data)) > RemoteMaxImage {
				return Attachment{}, &ContentRefusal{TooLarge: true, msg: fmt.Sprintf("%s: image is over %d MB as sent; a daemon on another machine gets files as content (uploads come later)", name, RemoteMaxImage>>20)}
			}
			return Attachment{Data: data, MimeType: mime, Name: name}, nil
		default:
			return Attachment{}, &ContentRefusal{Image: true, msg: fmt.Sprintf("%s: only PNG, JPEG, GIF and WebP images can be sent", name)}
		}
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return Attachment{}, &ContentRefusal{msg: fmt.Sprintf("%s: a daemon on another machine takes only images and text files for now (uploads come later)", name)}
	}
	if len(data) > RemoteMaxText {
		return Attachment{}, &ContentRefusal{TooLarge: true, msg: fmt.Sprintf("%s: text is over %d MB", name, RemoteMaxText>>20)}
	}
	return Attachment{Data: data, MimeType: "text/plain", Name: name}, nil
}

// ContentRefusal is why ContentAttachment refused a file. Its Error is the
// CLI's sentence; the fields let a UI say it in a few words.
type ContentRefusal struct {
	// TooLarge: an image or text over its limit; otherwise the kind of
	// file cannot be sent (Image: an image other than PNG, JPEG, GIF or
	// WebP, else neither an image nor text).
	TooLarge, Image bool
	msg             string
}

func (r *ContentRefusal) Error() string { return r.msg }

// ContentCost is what an attachment costs as the daemon measures it: an
// image as its base64, a text as its JSON-escaped string (encoding/json
// writes < > & as 6 bytes each), plus the block's other fields.
func ContentCost(a Attachment) int {
	const overhead = 128 // type, uri, mime type and the JSON around them
	if strings.HasPrefix(a.MimeType, "image/") {
		return base64.StdEncoding.EncodedLen(len(a.Data)) + len(a.Name) + overhead
	}
	b, _ := json.Marshal(string(a.Data)) // a string cannot fail to marshal
	return len(b) + len(a.Name) + overhead
}
