package banner

import "runtime/debug"

func init() {
	// Release binaries get AppVersion injected via -ldflags. For other build
	// paths (`go install ...@version`, source builds), fall back to module
	// build info so the reported version still matches the tag.
	if AppVersion != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		AppVersion = versionFrom(info)
	}
}

// versionFrom returns the module version, or the revision of a source build
// without a module version.
func versionFrom(info *debug.BuildInfo) string {
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if revision == "" {
		return "dev"
	}
	version := "dev-" + revision[:min(len(revision), 12)]
	if modified == "true" {
		version += "-dirty"
	}
	return version
}
