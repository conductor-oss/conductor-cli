package cmd

import (
	"cmp"
	"fmt"
	"runtime/debug"
)

func init() {
	info, _ := debug.ReadBuildInfo()
	metadata := resolveBuildInfo(info, Version, Commit, Date)
	Version, Commit, Date = metadata.version, metadata.commit, metadata.date
	rootCmd.Version = fmt.Sprintf("%s (commit: %s, built: %s)", Version, Commit, Date)
}

type buildMetadata struct {
	version, commit, date string
}

func resolveBuildInfo(info *debug.BuildInfo, version, commit, date string) buildMetadata {
	var moduleVersion, revision string
	modified := false
	if info != nil {
		if info.Main.Version != "(devel)" {
			moduleVersion = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
	}
	result := buildMetadata{
		version: cmp.Or(version, moduleVersion, "dev"),
		commit:  cmp.Or(commit, revision, "none"),
		date:    cmp.Or(date, "unknown"),
	}
	if modified && result.commit != "none" {
		result.commit += " (modified)"
	}
	return result
}
