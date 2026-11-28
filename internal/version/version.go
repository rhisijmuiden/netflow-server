// Package version holds build information injected at link time.
package version

// These values are overwritten with -ldflags "-X ..." during the build.
var (
	Version = "0.1.0-dev"
	Commit  = "unknown"
	Date    = "unknown"
)
