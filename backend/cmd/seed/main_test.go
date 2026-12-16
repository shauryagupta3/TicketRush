package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

const testPassword = "seed-test-password"

func testConfig(t *testing.T, dbURL string) config.Config {
	t.Helper()
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":      "test",
		"DATABASE_URL": dbURL,
		"JWT_SECRET":   "test-secret-that-is-at-least-32-bytes-long",
	})
	require.NoError(t, err)
	return cfg
}

func seed(t *testing.T, dbURL string) string {
	t.Helper()
	var out bytes.Buffer
	start := time.Now()
	require.NoError(t, run(context.Background(), []string{"demo"}, testConfig(t, dbURL), testPassword, logging.Discard(), &out))
	t.Logf("seed demo took %s:\n%s", time.Since(start), out.String())
	return out.String()
}

func query[T any](t *testing.T, dbURL, sql string, args ...any) T {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	var v T
	require.NoError(t, conn.QueryRow(ctx, sql, args...).Scan(&v))
	return v
}

func TestSeedDemo_CreatesUsersVenuesAndEvents_ThenSkipsThem(t *testing.T) {
	dbURL := dbtest.URL(t)

	first := seed(t, dbURL)
	assert.Equal(t, 7, strings.Count(first, " created\n"), "seven users")
	assert.Contains(t, first, `venue "Demo Arena"`)
	assert.Contains(t, first, "created: 2000 seats in 4 sections")
	assert.Contains(t, first, "created: 20000 seats in 20 sections")

	roles := query[string](t, dbURL, `SELECT string_agg(email || '=' || role, ',' ORDER BY email) FROM users`)
	assert.Equal(t, "admin@ticketrush.test=admin,"+
		"customer1@ticketrush.test=customer,customer2@ticketrush.test=customer,customer3@ticketrush.test=customer,"+
		"customer4@ticketrush.test=customer,customer5@ticketrush.test=customer,"+
		"organizer@ticketrush.test=organizer", roles)

	// Exact seat counts, stored and counted.
	for name, seats := range map[string]int{"Demo Arena": demoArenaSeats, "Mega Stadium": megaStadiumSeats} {
		assert.Equal(t, seats, query[int](t, dbURL, "SELECT seat_count FROM venues WHERE name = $1", name), name)
		assert.Equal(t, seats, query[int](t, dbURL,
			"SELECT count(*)::int FROM venue_seats s JOIN venues v ON v.id = s.venue_id WHERE v.name = $1", name), name)
	}
	assert.Equal(t, "admin@ticketrush.test", query[string](t, dbURL,
		"SELECT DISTINCT u.email FROM venues v JOIN users u ON u.id = v.created_by"), "venues are created by the admin")

	// Four published events (three in the arena, one in the stadium) and a
	// draft, all the organizer's; publishing created every seat.
	assert.Equal(t, "City Derby Final=PUBLISHED,Founders Tech Summit=PUBLISHED,Monsoon Beats Live=PUBLISHED,"+
		"Stand-up Saturday=PUBLISHED,Winter Theatre Festival=DRAFT", query[string](t, dbURL,
		"SELECT string_agg(title || '=' || status, ',' ORDER BY title) FROM events"))
	assert.Equal(t, "organizer@ticketrush.test", query[string](t, dbURL,
		"SELECT DISTINCT u.email FROM events e JOIN users u ON u.id = e.organizer_id"), "events belong to the organizer")
	assert.Equal(t, 3*demoArenaSeats+megaStadiumSeats, query[int](t, dbURL, "SELECT count(*)::int FROM event_seats"))
	assert.Equal(t, 3*demoArenaSeats+megaStadiumSeats, query[int](t, dbURL, "SELECT sum(seat_total)::int FROM events"))
	assert.Equal(t, "City Derby Final", query[string](t, dbURL, "SELECT title FROM events WHERE high_demand"))
	assert.Equal(t, 0, query[int](t, dbURL, `SELECT count(*)::int FROM event_section_tiers est
		JOIN events e ON e.id = est.event_id
		RIGHT JOIN venue_sections vs ON vs.venue_id = e.venue_id AND vs.id = est.section_id
		WHERE est.event_id IS NULL AND vs.venue_id IN (SELECT venue_id FROM events)`), "every section of every event's venue has a tier")

	// Running again changes nothing.
	second := seed(t, dbURL)
	assert.NotContains(t, second, "created")
	assert.Equal(t, 14, strings.Count(second, "exists, skipped"), "seven users, two venues and five events")
	assert.Equal(t, 7, query[int](t, dbURL, "SELECT count(*)::int FROM users"))
	assert.Equal(t, 2, query[int](t, dbURL, "SELECT count(*)::int FROM venues"))
	assert.Equal(t, demoArenaSeats+megaStadiumSeats, query[int](t, dbURL, "SELECT count(*)::int FROM venue_seats"))
	assert.Equal(t, 5, query[int](t, dbURL, "SELECT count(*)::int FROM events"))
}

func TestSeedDemo_CreatesOnlyWhatIsMissing(t *testing.T) {
	dbURL := dbtest.URL(t)
	seed(t, dbURL)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	require.NoError(t, err)
	// Events reference their venue, so the arena's events go first.
	_, err = conn.Exec(ctx, "DELETE FROM events WHERE venue_id = (SELECT id FROM venues WHERE name = 'Demo Arena')")
	require.NoError(t, err)
	_, err = conn.Exec(ctx, "DELETE FROM venues WHERE name = 'Demo Arena'")
	require.NoError(t, err)
	_, err = conn.Exec(ctx, "DELETE FROM users WHERE email = 'customer3@ticketrush.test'")
	require.NoError(t, err)
	require.NoError(t, conn.Close(ctx))

	out := seed(t, dbURL)
	// One user, one venue and the venue's four events.
	assert.Equal(t, 6, strings.Count(out, "created"), out)
	assert.Contains(t, out, "customer3@ticketrush.test")
	assert.Equal(t, 2, query[int](t, dbURL, "SELECT count(*)::int FROM venues"))
	assert.Equal(t, 5, query[int](t, dbURL, "SELECT count(*)::int FROM events"))
}

func TestSeedDemo_RefusesAnAdminAccountThatIsNotAdmin(t *testing.T) {
	dbURL := dbtest.URL(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	require.NoError(t, err)
	_, err = conn.Exec(ctx, "INSERT INTO users (email, password_hash, role) VALUES ('admin@ticketrush.test', 'x', 'customer')")
	require.NoError(t, err)
	require.NoError(t, conn.Close(ctx))

	var out bytes.Buffer
	err = run(ctx, []string{"demo"}, testConfig(t, dbURL), testPassword, logging.Discard(), &out)
	require.ErrorContains(t, err, "admin@ticketrush.test has role customer, not admin")
	assert.Equal(t, 0, query[int](t, dbURL, "SELECT count(*)::int FROM venues"), "nothing imported as a fake admin")
}

func TestSeed_SeededUsersCanLogInWithTheSeedPassword(t *testing.T) {
	dbURL := dbtest.URL(t)
	seed(t, dbURL)

	cfg := testConfig(t, dbURL)
	database, err := db.Open(context.Background(), cfg.DB, "seed-test")
	require.NoError(t, err)
	t.Cleanup(database.Close)
	svc := auth.NewService(database, auth.NewHasher(auth.DefaultPasswordParams, 2, time.Minute),
		auth.NewTokenIssuer(cfg.Auth.JWTSecret, cfg.Auth.AccessTokenTTL, time.Now), cfg.Auth, logging.Discard())

	s, err := svc.Login(context.Background(), "organizer@ticketrush.test", testPassword)
	require.NoError(t, err)
	assert.Equal(t, identity.RoleOrganizer, s.User.Role)

	_, err = svc.Login(context.Background(), "admin@ticketrush.test", defaultPassword)
	assert.ErrorIs(t, err, auth.ErrInvalidCredentials, "SEED_PASSWORD replaced the default")
}

func TestRun_RejectsUnknownCommands(t *testing.T) {
	cfg := config.Config{}
	for _, args := range [][]string{nil, {"prod"}, {"demo", "extra"}} {
		err := run(context.Background(), args, cfg, testPassword, logging.Discard(), &bytes.Buffer{})
		assert.EqualError(t, err, usage, "%v", args)
	}
}
