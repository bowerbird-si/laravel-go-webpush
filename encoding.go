package webpush

import (
	"encoding/base64"
	"strings"
)

// ContentEncoding selects a payload encryption format, as in minishlink/web-push ContentEncoding.
type ContentEncoding string

const (
	// EncodingAES128GCM is the RFC 8291 format in minishlink/web-push ContentEncoding::aes128gcm.
	EncodingAES128GCM ContentEncoding = "aes128gcm"
	// EncodingAESGCM is the legacy format in minishlink/web-push ContentEncoding::aesgcm.
	EncodingAESGCM ContentEncoding = "aesgcm"
)

// ParseContentEncoding parses a wire name, as in minishlink/web-push ContentEncoding::from.
func ParseContentEncoding(s string) (ContentEncoding, error) {
	encoding := ContentEncoding(s)
	if !encoding.IsValid() {
		return "", ErrUnsupportedContentEncoding
	}
	return encoding, nil
}

// IsValid reports whether the encoding is a member of minishlink/web-push ContentEncoding.
func (e ContentEncoding) IsValid() bool {
	return e == EncodingAES128GCM || e == EncodingAESGCM
}

// String returns the wire value of the minishlink/web-push ContentEncoding.
func (e ContentEncoding) String() string { return string(e) }

var base64URL = base64.RawURLEncoding.Strict()

func decodeBase64Flex(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, base64.CorruptInputError(0)
	}
	first, second := base64URL, base64.RawStdEncoding.Strict()
	if strings.HasSuffix(s, "=") {
		first, second = base64.URLEncoding.Strict(), base64.StdEncoding.Strict()
	}
	b, err := first.DecodeString(s)
	if err == nil {
		return b, nil
	}
	clear(b)
	b, err = second.DecodeString(s)
	if err != nil {
		clear(b)
		return nil, err
	}
	return b, nil
}
