// Package version reports the version of ntw and ntwctl.
package version

import "runtime/debug"

// String returns the version the go command stamped into the binary.
// Built in a git checkout, it comes from the tags: "v0.1.0" on a tag,
// "v0.1.1-0.<date>-<commit>" after it, with "+dirty" for uncommitted
// changes (Go 1.24 and later do this on their own). Built without the
// repository, it is "(devel)".
func String() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}
