// Package httpx holds the HTTP request helpers shared by the gateway's handlers
// and the install handlers. Each one is a decision that two call sites must make
// the same way; having one copy is the point, not convenience.
package httpx

import (
	"net/http"
	"strings"
)

// Scheme returns the scheme the client used to reach the gateway: "http" or
// "https".
//
// When the gateway runs behind a TLS-terminating reverse proxy, r.TLS is always
// nil on the request that reaches Go — the proxy already spoke https to the
// browser. X-Forwarded-Proto is then the only evidence of that, so it wins when
// it is present. Only its first comma-separated value counts (a proxy chain
// appends to the header, and the leftmost entry is the client's own scheme) and
// only "http" / "https" are accepted: any other value (empty, "ftp", "ws") is
// ignored and the decision falls back to r.TLS, never pasted into a URL.
func Scheme(r *http.Request) string {
	if r == nil {
		return "http"
	}
	if proto := forwardedProto(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		return proto
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// forwardedProto reduces one X-Forwarded-Proto header to a usable scheme, or ""
// when it carries nothing we trust.
func forwardedProto(header string) string {
	first, _, _ := strings.Cut(header, ",")
	switch proto := strings.ToLower(strings.TrimSpace(first)); proto {
	case "http", "https":
		return proto
	}
	return ""
}
