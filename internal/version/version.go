// Package version carries build metadata injected at link time.
package version

import (
	"fmt"
	"runtime"
)

// Overridable at build time via -ldflags "-X .../version.Version=x".
var (
	// Version is the semantic version of this build ("dev" for local builds).
	Version = "dev"
	// Commit is the short git commit this binary was built from.
	Commit = "none"
	// Date is the build timestamp.
	Date = "unknown"
)

// String returns a compact, machine-friendly version line.
func String() string {
	return fmt.Sprintf("codesage %s (commit %s, built %s, %s/%s)", Version, Commit, Date, runtime.GOOS, runtime.GOARCH)
}

// VersionNumber returns just the semantic version.
func VersionNumber() string { return Version }
