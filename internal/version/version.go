// Package version carries the build version. The Makefile (and the release
// workflow) inject it with -ldflags "-X .../internal/version.Version=<ver>";
// a plain `go build` leaves the placeholder.
package version

// Version is the build version, injected at link time.
var Version = "0.1.0"

// UserAgent is what every upstream provider sees for this gateway. It carries
// the version on purpose: provider-side support and the vendors' own usage
// dashboards key on the User-Agent string.
func UserAgent() string {
	if Version == "" {
		return "xylem-gateway"
	}
	return "xylem-gateway/" + Version
}
