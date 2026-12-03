// Package version reports the build version.
package version

import "runtime/debug"

// Version is set at build time by release builds:
//
//	-X kilnmark.dev/kilnmark/internal/version.Version=v0.1.0
//
// When it isn't (e.g. `go install kilnmark.dev/kilnmark/cmd/kilnmark@v0.1.0`),
// the module version recorded by the Go toolchain is used instead.
var Version = "0.0.0-dev"

func init() {
	if Version != "0.0.0-dev" {
		return
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		Version = bi.Main.Version
	}
}
