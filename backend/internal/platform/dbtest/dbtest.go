// Package dbtest gives integration tests a real, migrated PostgreSQL database.
//
// The first test in a test binary starts one Postgres container
// (testcontainers-go) and migrates a template database once. Every test then
// gets its own database copied from that template (CREATE DATABASE ...
// TEMPLATE), which takes tens of milliseconds, so tests are isolated from each
// other and can run in parallel. The test's database is dropped when it ends;
// the container is removed when the test binary exits.
//
// Tests that use this package are skipped with `go test -short`.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/shauryagupta3/TicketRush/backend/db/migrations"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
)

// Image is the Postgres image tests run against; it matches deploy/compose.yaml.
const Image = "postgres:19-alpine"

const templateName = "ticketrush_template"

var (
	once     sync.Once
	adminURL string // connection string to the "postgres" maintenance database
	startErr error
)

// URL returns the connection string of a fresh database with every migration
// applied. It is dropped when the test ends.
func URL(t testing.TB) string {
	t.Helper()
	return newDatabase(t, templateName)
}

// EmptyURL returns the connection string of a fresh database with no
// migrations applied, for tests of the migrations themselves.
func EmptyURL(t testing.TB) string {
	t.Helper()
	return newDatabase(t, "template0")
}

// Config returns database settings pointing at a fresh migrated database,
// with the same defaults as production. Tests change fields (for example a
// shorter LockTimeout) before calling db.Open.
func Config(t testing.TB) config.DB {
	t.Helper()
	return config.DB{
		URL:              URL(t),
		MaxConns:         10,
		MinConns:         0,
		AcquireTimeout:   time.Second,
		LockTimeout:      2 * time.Second,
		StatementTimeout: 5 * time.Second,
		IdleInTxTimeout:  10 * time.Second,
	}
}

// Open returns a *db.DB on a fresh migrated database, closed when the test ends.
func Open(t testing.TB) *db.DB {
	t.Helper()
	return OpenWith(t, Config(t))
}

// OpenWith opens cfg (usually from Config, adjusted) and closes it when the test ends.
func OpenWith(t testing.TB, cfg config.DB) *db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), cfg, "dbtest")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(d.Close)
	return d
}

func newDatabase(t testing.TB, template string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker (skipped with -short)")
	}
	once.Do(func() { adminURL, startErr = start() })
	if startErr != nil {
		t.Fatalf("start test Postgres: %v", startErr)
	}

	name := "test_" + randomHex(8)
	ctx := context.Background()
	if err := adminExec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, template)); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if err := adminExec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name)); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})
	return withDatabase(adminURL, name)
}

// start runs the container and prepares the migrated template database.
func start() (string, error) {
	ctx := context.Background()
	ctr, err := postgres.Run(ctx, Image,
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		postgres.BasicWaitStrategies(),
		// Durability is pointless for throwaway test data; this makes tests faster.
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off"),
	)
	if err != nil {
		return "", fmt.Errorf("run container: %w", err)
	}
	admin, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", fmt.Errorf("connection string: %w", err)
	}
	adminURL = admin

	if err := adminExec(ctx, "CREATE DATABASE "+templateName); err != nil {
		return "", fmt.Errorf("create template database: %w", err)
	}
	if err := migrations.Up(withDatabase(admin, templateName)); err != nil {
		return "", fmt.Errorf("migrate template database: %w", err)
	}
	return admin, nil
}

func adminExec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

// withDatabase replaces the database name in a connection URL.
func withDatabase(connURL, name string) string {
	u, err := url.Parse(connURL)
	if err != nil {
		panic(fmt.Sprintf("dbtest: bad connection URL: %v", err))
	}
	u.Path = "/" + name
	return u.String()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails on supported platforms
	return hex.EncodeToString(b)
}
