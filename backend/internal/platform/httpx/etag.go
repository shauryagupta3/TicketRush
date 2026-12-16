package httpx

import "strings"

// ETagMatch reports whether an If-None-Match header value names etag, so
// the client's copy is current and the server may answer 304 Not Modified.
//
// It uses the weak comparison RFC 9110 (13.1.2) requires for If-None-Match:
// W/"x" and "x" match. That matters here because the Gzip middleware turns a
// strong ETag into a weak one on compressed responses, and the browser sends
// back whichever form it received. "*" matches any current representation.
// The list is split at commas, which assumes ETags without commas (the
// grammar allows them; ours are hex).
func ETagMatch(ifNoneMatch, etag string) bool {
	want := strings.TrimPrefix(etag, "W/")
	if want == "" {
		return false
	}
	for candidate := range strings.SplitSeq(ifNoneMatch, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == want {
			return true
		}
	}
	return false
}
