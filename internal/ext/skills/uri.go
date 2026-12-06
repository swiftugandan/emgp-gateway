package skills

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
)

const maxResourceURIBytes = 2048

// CheckResourceURI rejects URIs that could traverse out of a skill or
// resource tree. It returns *gwerr.Error with reason unsafe_resource_uri.
//
// Rejected: URIs longer than 2048 bytes, NUL and control characters
// (raw or percent-encoded), backslashes, encoded / or \, and `.` / `..`
// path segments including percent-encoded forms.
func CheckResourceURI(uri string) error {
	if len(uri) > maxResourceURIBytes {
		return gwerr.UnsafeResourceURI()
	}
	if hasUnsafeBytes(uri) {
		return gwerr.UnsafeResourceURI()
	}
	if hasEncodedSlashOrBackslash(uri) {
		return gwerr.UnsafeResourceURI()
	}
	if hasDotSegment(uri) {
		return gwerr.UnsafeResourceURI()
	}
	return nil
}

func hasUnsafeBytes(uri string) bool {
	if !utf8.ValidString(uri) {
		return true
	}
	for i := 0; i < len(uri); i++ {
		c := uri[i]
		if c < 0x20 || c == 0x7F || c == '\\' {
			return true
		}
	}
	return false
}

func hasEncodedSlashOrBackslash(uri string) bool {
	lower := strings.ToLower(uri)
	return strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c")
}

func hasDotSegment(uri string) bool {
	rest := uri
	if i := strings.Index(uri, "://"); i >= 0 {
		rest = uri[i+3:]
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" {
			continue
		}
		if i := strings.IndexAny(seg, "?#"); i >= 0 {
			seg = seg[:i]
			if seg == "" {
				break
			}
		}
		decoded, ok := decodeSegment(seg)
		if !ok || hasUnsafeBytes(decoded) {
			return true
		}
		if decoded == "." || decoded == ".." {
			return true
		}
	}
	return false
}

func decodeSegment(seg string) (string, bool) {
	cur := seg
	for n := 0; n < 5; n++ {
		next, err := url.PathUnescape(cur)
		if err != nil {
			return "", false
		}
		if next == cur {
			return cur, true
		}
		cur = next
	}
	return "", false
}
