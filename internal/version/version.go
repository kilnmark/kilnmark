// Package version holds the build version, set via -ldflags at build time.
package version

// Version is overridden at build time:
//
//	-X kilnmark.dev/kilnmark/internal/version.Version=v0.1.0
var Version = "0.0.0-dev"
