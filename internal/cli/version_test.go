package cli

import (
	"runtime/debug"
	"testing"
)

func TestTheVersionShownIsTheOneTheBuildRecords(t *testing.T) {
	t.Parallel()
	unstamped := BuildInfo{Version: "dev", Commit: "none", Date: "unknown"}
	released := BuildInfo{Version: "1.2.3", Commit: "abc1234", Date: "2026-01-01T00:00:00Z"}
	module := func(v string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: v}, Settings: settings}
	}
	for _, c := range []struct {
		name    string
		stamped BuildInfo
		built   *debug.BuildInfo
		want    BuildInfo
	}{
		{"go install of a release", unstamped, module("v0.158.7"), BuildInfo{"0.158.7", "none", "unknown"}},
		{"a checkout", unstamped, module("v0.158.8-0.20270101000000-0123456789ab+dirty",
			debug.BuildSetting{Key: "vcs.revision", Value: "0123456789abcdef"},
			debug.BuildSetting{Key: "vcs.time", Value: "2027-01-01T00:00:00Z"}),
			BuildInfo{"0.158.8-0.20270101000000-0123456789ab+dirty", "0123456", "2027-01-01T00:00:00Z"}},
		{"no version recorded", unstamped, module("(devel)"), unstamped},
		{"no build info", unstamped, nil, unstamped},
		{"a release build keeps its stamp", released, module("v9.9.9"), released},
	} {
		if got := described(c.stamped, c.built); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
