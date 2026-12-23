package httpx

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
)

// TestScheme covers the three sources of truth in priority order: a trusted
// X-Forwarded-Proto, then r.TLS, then plain http. Each case builds the request
// explicitly so "with TLS" and "with the header" can be combined on purpose.
func TestScheme(t *testing.T) {
	cases := []struct {
		name  string
		proto []string // one header value per entry, like a proxy chain appending
		tls   bool
		want  string
	}{
		{"no header, no tls", nil, false, "http"},
		{"no header, tls", nil, true, "https"},
		{"forwarded https, no tls", []string{"https"}, false, "https"},
		{"forwarded http, tls", []string{"http"}, true, "http"},
		{"forwarded chain takes the first", []string{"https, http"}, false, "https"},
		{"forwarded is trimmed and lowercased", []string{"  HTTPS  "}, false, "https"},
		{"forwarded with spaces around the chain", []string{" https , http "}, false, "https"},
		{"untrusted scheme falls back to tls", []string{"ftp"}, true, "https"},
		{"untrusted scheme falls back to http", []string{"ftp"}, false, "http"},
		{"websocket is not a page scheme", []string{"ws"}, false, "http"},
		{"empty header falls back", []string{""}, true, "https"},
		{"whitespace header falls back", []string{"   "}, false, "http"},
		{"comma only falls back", []string{",https"}, false, "http"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/auth/device", nil)
			for _, v := range c.proto {
				r.Header.Add("X-Forwarded-Proto", v)
			}
			if !c.tls {
				r.TLS = nil
			} else {
				r.TLS = &tls.ConnectionState{}
			}
			if got := Scheme(r); got != c.want {
				t.Fatalf("Scheme() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestSchemeNilRequest proves a nil request cannot panic the helper.
func TestSchemeNilRequest(t *testing.T) {
	if got := Scheme(nil); got != "http" {
		t.Fatalf("Scheme(nil) = %q, want http", got)
	}
}
