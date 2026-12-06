package result

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Build-time variables that can be overridden via -ldflags "-X ...".
// Defaults represent a local development build so untagged builds are never confused with official releases.
var (
	// ToolVersion is the application version reported in CLI output and generated reports.
	ToolVersion = "0.2.0-dev"

	// GitCommit is the source revision SHA injected at build time or resolved from VCS build info.
	GitCommit = ""

	// BuildDate is the UTC RFC3339 build timestamp injected at build time or resolved from VCS build info.
	BuildDate = ""

	// BuildType distinguishes "development" builds from "release-candidate" or "release" builds.
	BuildType = "development"
)

// BuildMetadata holds resolved version and build provenance information.
type BuildMetadata struct {
	Version       string `json:"version"`
	GitCommit     string `json:"gitCommit"`
	GitTreeState  string `json:"gitTreeState"`
	BuildDate     string `json:"buildDate"`
	BuildType     string `json:"buildType"`
	GoVersion     string `json:"goVersion"`
	Platform      string `json:"platform"`
	SchemaVersion string `json:"schemaVersion"`
}

// GetBuildMetadata resolves version, commit, and toolchain metadata from ldflags and runtime/debug.ReadBuildInfo.
func GetBuildMetadata() BuildMetadata {
	commit := strings.TrimSpace(GitCommit)
	buildDate := strings.TrimSpace(BuildDate)
	buildType := strings.TrimSpace(BuildType)
	treeState := "clean"

	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if commit == "" {
					commit = setting.Value
				}
			case "vcs.time":
				if buildDate == "" {
					buildDate = setting.Value
				}
			case "vcs.modified":
				if setting.Value == "true" {
					treeState = "dirty"
				}
			}
		}
	}

	if commit == "" {
		commit = "unknown"
	}
	if buildDate == "" {
		buildDate = "unknown"
	}
	if buildType == "" {
		buildType = "development"
	}
	if treeState == "dirty" && buildType == "release" {
		buildType = "development-dirty"
	}

	return BuildMetadata{
		Version:       ToolVersion,
		GitCommit:     commit,
		GitTreeState:  treeState,
		BuildDate:     buildDate,
		BuildType:     buildType,
		GoVersion:     runtime.Version(),
		Platform:      fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
		SchemaVersion: SchemaVersion,
	}
}

// FormatVersionMultiline returns a human-readable multi-line representation of BuildMetadata.
func (m BuildMetadata) FormatVersionMultiline() string {
	return fmt.Sprintf(
		"llm-release-gate version %s (%s)\n  commit:         %s (%s)\n  buildDate:      %s\n  goVersion:      %s\n  platform:       %s\n  schemaVersion:  %s\n",
		m.Version,
		m.BuildType,
		m.GitCommit,
		m.GitTreeState,
		m.BuildDate,
		m.GoVersion,
		m.Platform,
		m.SchemaVersion,
	)
}
