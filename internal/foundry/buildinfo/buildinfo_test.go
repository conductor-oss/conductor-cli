package buildinfo

import (
	"runtime"
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	metadata := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc123"},
			{Key: "vcs.time", Value: "2026-10-01T00:00:00Z"},
			{Key: "vcs.modified", Value: "false"},
		},
	}
	for _, tc := range []struct {
		name                       string
		metadata                   *debug.BuildInfo
		version, commit, buildTime string
		wantVersion, wantCommit    string
		wantBuildTime              string
	}{
		{name: "no metadata", wantVersion: "0.1.0", wantCommit: "", wantBuildTime: "unknown"},
		{name: "development module", metadata: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, wantVersion: "0.1.0", wantCommit: "", wantBuildTime: "unknown"},
		{name: "embedded metadata", metadata: metadata, wantVersion: "v1.2.3", wantCommit: "abc123", wantBuildTime: "unknown"},
		{name: "version override retains revision", metadata: metadata, version: "2.0.0", wantVersion: "2.0.0", wantCommit: "abc123", wantBuildTime: "unknown"},
		{name: "linker overrides", metadata: metadata, version: "2.0.0", commit: "def456", buildTime: "2026-10-12T00:00:00Z", wantVersion: "2.0.0", wantCommit: "def456", wantBuildTime: "2026-10-12T00:00:00Z"},
		{name: "modified checkout", metadata: &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}, {Key: "vcs.modified", Value: "true"}}}, wantVersion: "0.1.0", wantCommit: "abc123 (modified)", wantBuildTime: "unknown"},
		{name: "modified without revision", metadata: &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.modified", Value: "true"}}}, wantVersion: "0.1.0", wantCommit: "", wantBuildTime: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolve(tc.metadata, tc.version, tc.commit, tc.buildTime)
			want := Info{Version: tc.wantVersion, Commit: tc.wantCommit, BuildTime: tc.wantBuildTime, GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}
