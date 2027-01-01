package domain

import (
	"bytes"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Attachment limits. Images are checked strictly by magic bytes; the server
// never decodes or resizes untrusted image payloads.
const (
	MaxAttachmentBytes    = 5 << 20
	MaxAttachmentsPerCard = 20
	MaxAttachmentNameLen  = 200
)

// Attachment is an image or screenshot attached to a card.
type Attachment struct {
	ID        ID
	OrgID     ID
	ProjectID ID
	CardID    ID
	CreatedBy ActorRef
	FileName  string
	MimeType  string
	ByteSize  int
	Data      []byte
	CreatedAt time.Time
}

// DetectAllowedImageMIME checks the leading magic bytes of data and returns
// its verified MIME type. Only PNG, JPEG, WebP and GIF are allowed; SVG and
// arbitrary files are rejected.
func DetectAllowedImageMIME(data []byte) (string, error) {
	if len(data) == 0 {
		return "", invalid("data", "attachment is empty")
	}
	if len(data) > MaxAttachmentBytes {
		return "", invalid("data", "attachment exceeds the 5 MiB limit")
	}
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png", nil
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg", nil
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp", nil
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "image/gif", nil
	default:
		return "", invalid("data", "only PNG, JPEG, WebP and GIF images are supported")
	}
}

// CleanAttachmentName normalises a filename to a safe single-segment basename.
func CleanAttachmentName(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	name := path.Base(strings.TrimSpace(raw))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "image"
	}
	for len(name) > MaxAttachmentNameLen {
		_, size := utf8.DecodeLastRuneInString(name)
		if size <= 0 {
			break
		}
		name = name[:len(name)-size]
	}
	return name
}
