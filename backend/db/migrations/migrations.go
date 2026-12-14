// Package migrations embeds the SQL migration files and applies them with
// golang-migrate, so every tool (cmd/migrate, the test database helper)
// applies exactly the files in this folder.
//
// File names: NNNNNN_description.up.sql and NNNNNN_description.down.sql.
// Never edit a migration that has been merged; add a new one.
package migrations

import (
	"embed"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	// Registers the "pgx5" database driver used by newMigrate.
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// FS holds every *.sql file in this folder.
//
//go:embed *.sql
var FS embed.FS

// Up applies every migration not yet applied. Already up to date is not an error.
func Up(databaseURL string) error {
	return run(databaseURL, func(m *migrate.Migrate) error { return m.Up() })
}

// Down rolls back the given number of migrations (at least 1).
func Down(databaseURL string, steps int) error {
	if steps < 1 {
		return fmt.Errorf("down steps must be at least 1, got %d", steps)
	}
	return run(databaseURL, func(m *migrate.Migrate) error { return m.Steps(-steps) })
}

// DownAll rolls back every migration. Used by tests that check every down file.
func DownAll(databaseURL string) error {
	return run(databaseURL, func(m *migrate.Migrate) error { return m.Down() })
}

// Force marks the database as being at version without running anything.
// Only for repairing a "dirty" state after a migration failed halfway.
func Force(databaseURL string, version int) error {
	return run(databaseURL, func(m *migrate.Migrate) error { return m.Force(version) })
}

// Version reports the applied version and whether the last migration failed
// halfway (dirty). Version 0 means no migration is applied.
func Version(databaseURL string) (version uint, dirty bool, err error) {
	err = run(databaseURL, func(m *migrate.Migrate) error {
		version, dirty, err = m.Version()
		if errors.Is(err, migrate.ErrNilVersion) {
			version, dirty = 0, false
			return nil
		}
		return err
	})
	return version, dirty, err
}

func run(databaseURL string, fn func(*migrate.Migrate) error) (err error) {
	src, err := iofs.New(FS, ".")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, toMigrateURL(databaseURL))
	if err != nil {
		return fmt.Errorf("connect for migrations: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if err == nil {
			err = errors.Join(srcErr, dbErr)
		}
	}()

	if err := fn(m); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

// toMigrateURL turns a normal postgres:// URL into the pgx5:// scheme that
// selects golang-migrate's pgx v5 driver.
func toMigrateURL(databaseURL string) string {
	for _, prefix := range []string{"postgres://", "postgresql://"} {
		if rest, ok := strings.CutPrefix(databaseURL, prefix); ok {
			return "pgx5://" + rest
		}
	}
	return databaseURL
}
