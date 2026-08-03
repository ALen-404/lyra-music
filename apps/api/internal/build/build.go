// Package build carries what this binary is.
//
// Six months in, an operator hitting a bug could not tell which build they were
// running short of guessing at `docker image inspect`, and a bug report could
// not name one. The "copy for a bug report" button bundled provider, model, job
// id and seed — everything except the version of Lyra that produced them.
package build

import "runtime/debug"

// Version is set at link time by the Dockerfile and the release workflow:
//
//	-ldflags "-X .../internal/build.Version=v0.3.0"
//
// "dev" means a local `go build`, which is the honest answer for one.
var Version = "dev"

// Commit is the revision this was built from. Read from the module's own build
// info when the linker did not set it, which covers `go install` and a plain
// `go build` inside a git checkout.
var Commit = ""

func init() {
	if Commit != "" {
		return
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 7 {
			Commit = s.Value[:7]
		}
	}
}

// String is what a human should see: "v0.3.0 (a1b2c3d)", or just "dev".
func String() string {
	if Commit == "" {
		return Version
	}
	return Version + " (" + Commit + ")"
}
