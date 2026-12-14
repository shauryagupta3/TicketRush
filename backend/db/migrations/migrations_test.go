package migrations_test

import (
	"context"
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

// TestMigrations_UpDownUp proves every up file and every down file works, and
// that down really undoes up (applying up again succeeds).
func TestMigrations_UpDownUp(t *testing.T) {
	url := dbtest.EmptyURL(t)

	version, dirty, err := migrations.Version(url)
	require.NoError(t, err)
	assert.Zero(t, version)
	assert.False(t, dirty)

	require.NoError(t, migrations.Up(url))
	assert.Equal(t, []string{"refresh_tokens", "users"}, tables(t, url))
	version, dirty, err = migrations.Version(url)
	require.NoError(t, err)
	assert.Equal(t, uint(2), version)
	assert.False(t, dirty)

	require.NoError(t, migrations.Up(url), "running up again when up to date is not an error")

	require.NoError(t, migrations.Down(url, 1))
	assert.Equal(t, []string{"users"}, tables(t, url))

	require.NoError(t, migrations.DownAll(url))
	assert.Empty(t, tables(t, url))

	require.NoError(t, migrations.Up(url))
	assert.Equal(t, []string{"refresh_tokens", "users"}, tables(t, url))
}

func TestDown_RejectsZeroSteps(t *testing.T) {
	assert.ErrorContains(t, migrations.Down("postgres://unused", 0), "at least 1")
}
