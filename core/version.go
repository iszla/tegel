package core

import "runtime/debug"

// stampedVersion is set by the build of an image, which has no VCS
// information for Go to record:
//
//	-ldflags "-X github.com/iszla/tegel/core.stampedVersion=v1.2.3"
//
// It is a package variable because the linker can only set those.
var stampedVersion string //nolint:gochecknoglobals // the linker sets it

// Version is the version of the running service: what its build was stamped
// with, else the module version that Go recorded, else "dev".
func Version() string {
	module := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		module = bi.Main.Version
	}
	return versionFrom(stampedVersion, module)
}

// versionFrom takes "(devel)", as Go calls a build without a version, for none.
func versionFrom(stamped, module string) string {
	switch {
	case stamped != "":
		return stamped
	case module != "" && module != "(devel)":
		return module
	default:
		return "dev"
	}
}
