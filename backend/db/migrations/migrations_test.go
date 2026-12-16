package migrations_test

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/db/migrations"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
)

// tables lists the public tables, excluding golang-migrate's bookkeeping table.
func tables(t *testing.T, url string) []string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, `
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name <> 'schema_migrations'
		ORDER BY table_name`)
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

// latestVersion is the number of up migrations embedded in the binary.
func latestVersion(t *testing.T) uint {
	t.Helper()
	ups, err := fs.Glob(migrations.FS, "*.up.sql")
	require.NoError(t, err)
	require.NotEmpty(t, ups)
	return uint(len(ups))
}

func TestMigrations_FilesComeInPairs(t *testing.T) {
	ups, err := fs.Glob(migrations.FS, "*.up.sql")
	require.NoError(t, err)
	for _, up := range ups {
		down := strings.TrimSuffix(up, ".up.sql") + ".down.sql"
		_, err := fs.Stat(migrations.FS, down)
		assert.NoError(t, err, "%s has no matching %s", up, down)
	}
}

// TestMigrations_UpDownUp proves every up file and every down file works, and
// that down really undoes up: each single down step removes something, down
// to nothing, and applying everything again gives the same tables.
func TestMigrations_UpDownUp(t *testing.T) {
	url := dbtest.EmptyURL(t)
	latest := latestVersion(t)

	version, dirty, err := migrations.Version(url)
	require.NoError(t, err)
	assert.Zero(t, version)
	assert.False(t, dirty)

	require.NoError(t, migrations.Up(url))
	full := tables(t, url)
	assert.Contains(t, full, "users")
	assert.Contains(t, full, "refresh_tokens")
	version, dirty, err = migrations.Version(url)
	require.NoError(t, err)
	assert.Equal(t, latest, version)
	assert.False(t, dirty)

	require.NoError(t, migrations.Up(url), "running up again when up to date is not an error")

	// Step down one migration at a time; each step must change the schema.
	previous := full
	for v := latest; v > 0; v-- {
		require.NoError(t, migrations.Down(url, 1), "down from version %d", v)
		now := tables(t, url)
		assert.NotEqual(t, previous, now, "down from version %d removed nothing", v)
		previous = now
	}
	assert.Empty(t, previous)

	require.NoError(t, migrations.Up(url))
	assert.Equal(t, full, tables(t, url))
}

func TestDown_RejectsZeroSteps(t *testing.T) {
	assert.ErrorContains(t, migrations.Down("postgres://unused", 0), "at least 1")
}
