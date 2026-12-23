package httpapi

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestVerificationURIScheme proves the device-login link carries the scheme the
// client actually used. The bug this covers: behind a TLS-terminating proxy
// r.TLS is nil, so the page used to be printed as http:// and the operator
// clicked a link the gateway never served.
func TestVerificationURIScheme(t *testing.T) {
	cases := []struct {
		name  string
		proto string
		tls   bool
		want  string
	}{
		{"forwarded https without tls", "https", false, "https"},
		{"direct tls", "", true, "https"},
		{"neither", "", false, "http"},
		{"forwarded chain takes the first", "https, http", false, "https"},
		{"uppercase header value", "HTTPS", false, "https"},
		{"untrusted value falls back to no header", "ftp", false, "http"},
		{"untrusted value falls back to tls", "ftp", true, "https"},
		{"forwarded http downgrades a tls request", "http", true, "http"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://gateway.local/api/auth/device", nil)
			r.Host = "gateway.local"
			if c.proto != "" {
				r.Header.Set("X-Forwarded-Proto", c.proto)
			}
			r.TLS = nil
			if c.tls {
				r.TLS = &tls.ConnectionState{}
			}

			got := verificationURI(r, "ABCD-EFGH")
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("verificationURI returned an unparseable URL %q: %v", got, err)
			}
			if u.Scheme != c.want {
				t.Fatalf("scheme = %q, want %q (url %q)", u.Scheme, c.want, got)
			}
			if u.Host != "gateway.local" {
				t.Fatalf("host = %q, want gateway.local", u.Host)
			}
			if u.Path != "/api/auth/device/verify" {
				t.Fatalf("path = %q, want /api/auth/device/verify", u.Path)
			}
			if code := u.Query().Get("code"); code != "ABCD-EFGH" {
				t.Fatalf("code = %q, want the user code passed in", code)
			}
		})
	}
}

// TestStartDeviceHonoursForwardedProto goes through the handler rather than the
// helper: the response body is what the CLI prints, and a random user code means
// the assertion can only be about scheme and path.
func TestStartDeviceHonoursForwardedProto(t *testing.T) {
	for _, c := range []struct {
		name  string
		proto string
		want  string
	}{
		{"forwarded https", "https", "https"},
		{"no header", "", "http"},
		{"untrusted header", "ftp", "http"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://gateway.local/api/auth/device", strings.NewReader(`{"label":"probe"}`))
			r.Host = "gateway.local"
			if c.proto != "" {
				r.Header.Set("X-Forwarded-Proto", c.proto)
			}
			w := httptest.NewRecorder()

			StartDevice(w, r)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			var resp deviceResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("invalid JSON %q: %v", w.Body.String(), err)
			}
			u, err := url.Parse(resp.VerificationURI)
			if err != nil {
				t.Fatalf("verification_uri unparseable %q: %v", resp.VerificationURI, err)
			}
			if u.Scheme != c.want {
				t.Fatalf("verification_uri scheme = %q, want %q (%q)", u.Scheme, c.want, resp.VerificationURI)
			}
			if u.Path != "/api/auth/device/verify" {
				t.Fatalf("verification_uri path = %q, want /api/auth/device/verify", u.Path)
			}
			if code := u.Query().Get("code"); len(code) != 9 || code[4] != '-' {
				t.Fatalf("user code %q does not look like XXXX-XXXX", code)
			}
		})
	}
}
