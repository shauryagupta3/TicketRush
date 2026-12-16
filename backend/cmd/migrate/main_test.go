package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/db/migrations"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
)

func TestRun_RejectsBadArguments(t *testing.T) {
	tests := map[string]struct {
		args []string
		url  string
		want string
	}{
		"no command":       {nil, "postgres://x", "usage"},
		"unknown command":  {[]string{"sideways"}, "postgres://x", "usage"},
		"no database url":  {[]string{"up"}, "", "DATABASE_URL is not set"},
		"down not number":  {[]string{"down", "two"}, "postgres://x", `"two" is not a number`},
		"force no version": {[]string{"force"}, "postgres://x", "missing version"},
		"force not number": {[]string{"force", "v1"}, "postgres://x", `"v1" is not a number`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.ErrorContains(t, run(tt.args, tt.url), tt.want)
		})
	}
}

func TestRun_UpDownVersion(t *testing.T) {
	url := dbtest.EmptyURL(t)

	require.NoError(t, run([]string{"up"}, url))
	latest, _, err := migrations.Version(url)
	require.NoError(t, err)
	require.GreaterOrEqual(t, latest, uint(2))

	require.NoError(t, run([]string{"down"}, url))
	v, _, err := migrations.Version(url)
	require.NoError(t, err)
	assert.Equal(t, latest-1, v)

	require.NoError(t, run([]string{"version"}, url))
	require.NoError(t, run([]string{"force", "1"}, url))
}
