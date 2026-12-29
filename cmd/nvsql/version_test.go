package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionOf(t *testing.T) {
	built := func(version string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}}
	}
	for _, test := range []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"a release", built("v0.1.0"), true, "v0.1.0"},
		{"between releases", built("v0.1.1-0.20261229120000-c2c29b0c2c29+dirty"), true, "v0.1.1-0.20261229120000-c2c29b0c2c29+dirty"},
		{"go run", built("(devel)"), true, "dev"},
		{"without git", built(""), true, "dev"},
		{"without modules", nil, false, "dev"},
	} {
		if got := versionOf(test.info, test.ok); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}
