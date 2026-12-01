// Package buildinfo reports metadata embedded in the executable.
package buildinfo

import (
	"cmp"
	"runtime"
	"runtime/debug"
)

// Conductor supplies resolved executable metadata at command registration.
var (
	version   string
	commit    string
	buildTime string
)

type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
	GoVersion string `json:"goVersion"`
	Platform  string `json:"platform"`
}

// SetOverrides shares the executable metadata supplied by Conductor.
func SetOverrides(v, c, date string) { version, commit, buildTime = v, c, date }

func Current() Info {
	if version != "" {
		return Info{Version: version, Commit: commit, BuildTime: buildTime, GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	}
	info, _ := debug.ReadBuildInfo()
	return resolve(info, version, commit, buildTime)
}

func resolve(info *debug.BuildInfo, version, commit, buildTime string) Info {
	result := Info{BuildTime: cmp.Or(buildTime, "unknown"), GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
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
	result.Version = cmp.Or(version, moduleVersion, "0.1.0")
	result.Commit = cmp.Or(commit, revision, "unknown")
	if modified && result.Commit != "unknown" {
		result.Commit += " (modified)"
	}
	return result
}
