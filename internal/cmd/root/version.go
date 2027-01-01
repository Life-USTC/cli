package root

import (
	"runtime/debug"
	"strings"
)

// Explicit release ldflags win; go install embeds its tagged module version.
func executableVersion(injected string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if injected != "" && injected != "dev" {
		return injected
	}
	if info, ok := readBuildInfo(); ok {
		return developmentVersion(info)
	}
	return "dev"
}

func buildRevision(info *debug.BuildInfo) (revision string, dirty, checkout bool) {
	if info == nil {
		return "", false, false
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs":
			checkout = setting.Value != ""
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	return revision, dirty, checkout
}

func developmentVersion(info *debug.BuildInfo) string {
	revision, dirty, checkout := buildRevision(info)
	if revision != "" {
		v := "dev-" + revision[:min(len(revision), 9)]
		if dirty {
			v += "-dirty"
		}
		return v
	}
	if !checkout && info != nil && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
