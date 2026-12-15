package buildinfo

import (
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCommitFrom(t *testing.T) {
	tests := []struct {
		name     string
		settings []debug.BuildSetting
		want     string
	}{
		{"no vcs info", nil, "unknown"},
		{"clean", []debug.BuildSetting{{Key: "vcs.revision", Value: "6e38027abcdef"}, {Key: "vcs.modified", Value: "false"}}, "6e38027"},
		{"dirty", []debug.BuildSetting{{Key: "vcs.revision", Value: "6e38027abcdef"}, {Key: "vcs.modified", Value: "true"}}, "6e38027-dirty"},
		{"short revision", []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}, "abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, commitFrom(tt.settings))
		})
	}
}

func TestDefaults(t *testing.T) {
	assert.Equal(t, "dev", Version)
	assert.NotEmpty(t, Commit())
	assert.True(t, strings.HasPrefix(GoVersion(), "go"))
}
