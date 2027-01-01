package cli

import (
	"runtime/debug"
	"strings"
)

// described is what `whisker version` prints of a build. A release build
// stamps all three. `go install` stamps nothing, but Go records in the binary
// the version of the module it was built from, and in a build from a checkout
// the commit too, so what was not stamped is read from there.
//
// This is for printing alone: compiler.Version keeps the stamped value, since
// the compiler reads the build's record itself and requires only a released
// version of the runtime.
func described(stamped BuildInfo, built *debug.BuildInfo) BuildInfo {
	if built == nil || stamped.Version != "dev" {
		return stamped
	}
	out := stamped
	// "(devel)" and "" are a build that records no version.
	if v, ok := strings.CutPrefix(built.Main.Version, "v"); ok {
		// Written as a release writes it, without the v.
		out.Version = v
	}
	for _, s := range built.Settings {
		switch s.Key {
		case "vcs.revision":
			out.Commit = s.Value[:min(len(s.Value), 7)]
		case "vcs.time":
			out.Date = s.Value
		}
	}
	return out
}
