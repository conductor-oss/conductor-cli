package cmd

import (
	"runtime/debug"
	"testing"
)

func TestResolveBuildInfo(t *testing.T) {
	metadata := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc123"},
			{Key: "vcs.time", Value: "2026-10-01T00:00:00Z"},
			{Key: "vcs.modified", Value: "false"},
		},
	}
	modified := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "abc123"},
		{Key: "vcs.modified", Value: "true"},
	}}
	for _, tc := range []struct {
		name                  string
		metadata              *debug.BuildInfo
		version, commit, date string
		want                  buildMetadata
	}{
		{name: "no metadata", want: buildMetadata{"dev", "none", "unknown"}},
		{name: "development module", metadata: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, want: buildMetadata{"dev", "none", "unknown"}},
		{name: "embedded metadata", metadata: metadata, want: buildMetadata{"v1.2.3", "abc123", "unknown"}},
		{name: "version override retains revision", metadata: metadata, version: "v2.0.0", want: buildMetadata{"v2.0.0", "abc123", "unknown"}},
		{name: "linker overrides", metadata: metadata, version: "v2.0.0", commit: "def456", date: "2026-10-12T00:00:00Z", want: buildMetadata{"v2.0.0", "def456", "2026-10-12T00:00:00Z"}},
		{name: "modified checkout", metadata: modified, want: buildMetadata{"dev", "abc123 (modified)", "unknown"}},
		{name: "modified with override", metadata: modified, commit: "def456", want: buildMetadata{"dev", "def456 (modified)", "unknown"}},
		{name: "modified without revision", metadata: &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.modified", Value: "true"}}}, want: buildMetadata{"dev", "none", "unknown"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveBuildInfo(tc.metadata, tc.version, tc.commit, tc.date)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
