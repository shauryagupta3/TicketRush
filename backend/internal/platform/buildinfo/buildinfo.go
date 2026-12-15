// Package buildinfo reports which build of the code is running.
package buildinfo

import (
	"runtime"
	"runtime/debug"
)

// Version is the release version. Release builds set it with
// -ldflags "-X github.com/shauryagupta3/TicketRush/backend/internal/platform/buildinfo.Version=v1.2.3".
var Version = "dev"

const shortCommitLen = 7

// Commit returns the short git commit the binary was built from, with
// "-dirty" if there were uncommitted changes, or "unknown" when Go did not
// record it (go run, go test).
func Commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return commitFrom(info.Settings)
}

func commitFrom(settings []debug.BuildSetting) string {
	var revision, modified string
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if revision == "" {
		return "unknown"
	}
	if len(revision) > shortCommitLen {
		revision = revision[:shortCommitLen]
	}
	if modified == "true" {
		revision += "-dirty"
	}
	return revision
}

// GoVersion returns the Go version the binary was built with.
func GoVersion() string {
	return runtime.Version()
}
