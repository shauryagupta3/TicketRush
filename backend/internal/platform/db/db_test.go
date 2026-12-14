package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
)

func setting(t *testing.T, d *db.DB, name string) string {
	t.Helper()
	var value string
	require.NoError(t, d.Pool.QueryRow(context.Background(), "SELECT current_setting($1)", name).Scan(&value))
	return value
}

func TestOpen_AppliesSessionSettings(t *testing.T) {
	cfg := dbtest.Config(t)
	cfg.LockTimeout = 1500 * time.Millisecond
	cfg.StatementTimeout = 4 * time.Second
	cfg.IdleInTxTimeout = 9 * time.Second
	d := dbtest.OpenWith(t, cfg)

	assert.Equal(t, "1500ms", setting(t, d, "lock_timeout"))
	assert.Equal(t, "4s", setting(t, d, "statement_timeout"))
	assert.Equal(t, "9s", setting(t, d, "idle_in_transaction_session_timeout"))
	assert.Equal(t, "dbtest", setting(t, d, "application_name"))
	assert.Equal(t, "UTC", setting(t, d, "TimeZone"))
	assert.Equal(t, "read committed", setting(t, d, "transaction_isolation"))
}

func TestOpen_ReturnsTimesInUTC(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()

	var now, fixed time.Time
	require.NoError(t, d.Pool.QueryRow(ctx, "SELECT now(), '2026-12-14 10:00:00+05:30'::timestamptz").Scan(&now, &fixed))

	assert.Equal(t, time.UTC, now.Location())
	assert.Equal(t, time.Date(2026, 12, 14, 4, 30, 0, 0, time.UTC), fixed)

	// Inside transactions too (same connections, same type map).
	require.NoError(t, d.WithTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT now()").Scan(&now)
	}))
	assert.Equal(t, time.UTC, now.Location())
}

func TestOpen_FailsWhenDatabaseIsUnreachable(t *testing.T) {
	cfg := config.DB{
		URL:      "postgres://u:secret-password@127.0.0.1:1/none?sslmode=disable&connect_timeout=2",
		MaxConns: 1, AcquireTimeout: time.Second,
		LockTimeout: time.Second, StatementTimeout: time.Second, IdleInTxTimeout: time.Second,
	}

	_, err := db.Open(context.Background(), cfg, "test")

	require.ErrorContains(t, err, "connect to database")
	assert.NotContains(t, err.Error(), "secret-password", "errors must not leak the password")
}

func TestOpen_RejectsMalformedURL(t *testing.T) {
	_, err := db.Open(context.Background(), config.DB{URL: "postgres://%zz", MaxConns: 1}, "test")
	assert.ErrorContains(t, err, "parse DATABASE_URL")
}

func createCounter(t *testing.T, d *db.DB) {
	t.Helper()
	_, err := d.Pool.Exec(context.Background(), `CREATE TABLE counter (id int PRIMARY KEY, n int NOT NULL); INSERT INTO counter VALUES (1, 0)`)
	require.NoError(t, err)
}

func counterValue(t *testing.T, d *db.DB) int {
	t.Helper()
	var n int
	require.NoError(t, d.Pool.QueryRow(context.Background(), "SELECT n FROM counter WHERE id = 1").Scan(&n))
	return n
}

func increment(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE counter SET n = n + 1 WHERE id = 1")
	return err
}

func TestWithTx_CommitsOnSuccess(t *testing.T) {
	d := dbtest.Open(t)
	createCounter(t, d)
	ctx := context.Background()

	err := d.WithTx(ctx, func(tx pgx.Tx) error { return increment(ctx, tx) })

	require.NoError(t, err)
	assert.Equal(t, 1, counterValue(t, d))
}

func TestWithTx_RollsBackOnError(t *testing.T) {
	d := dbtest.Open(t)
	createCounter(t, d)
	ctx := context.Background()
	errBusiness := apperr.New(apperr.Conflict, "SOMETHING_TAKEN", "taken")

	err := d.WithTx(ctx, func(tx pgx.Tx) error {
		require.NoError(t, increment(ctx, tx))
		return errBusiness
	})

	assert.ErrorIs(t, err, errBusiness, "business errors come back unchanged")
	assert.Equal(t, 0, counterValue(t, d))
}

func TestWithTx_RollsBackOnPanicAndRepanics(t *testing.T) {
	d := dbtest.Open(t)
	createCounter(t, d)
	ctx := context.Background()

	assert.PanicsWithValue(t, "boom", func() {
		_ = d.WithTx(ctx, func(tx pgx.Tx) error {
			require.NoError(t, increment(ctx, tx))
			panic("boom")
		})
	})
	assert.Equal(t, 0, counterValue(t, d))

	// The connection went back to the pool in a usable state.
	require.NoError(t, d.WithTx(ctx, func(tx pgx.Tx) error { return increment(ctx, tx) }))
	assert.Equal(t, 1, counterValue(t, d))
}

func TestWithTx_LockTimeoutBecomesServiceBusy(t *testing.T) {
	cfg := dbtest.Config(t)
	cfg.LockTimeout = 100 * time.Millisecond
	d := dbtest.OpenWith(t, cfg)
	createCounter(t, d)
	ctx := context.Background()

	// Another transaction holds the row lock and keeps it.
	holder, err := d.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = holder.Rollback(ctx) }()
	_, err = holder.Exec(ctx, "SELECT n FROM counter WHERE id = 1 FOR UPDATE")
	require.NoError(t, err)

	start := time.Now()
	err = d.WithTx(ctx, func(tx pgx.Tx) error { return increment(ctx, tx) })

	assert.ErrorIs(t, err, apperr.ErrServiceBusy)
	assert.Less(t, time.Since(start), 2*time.Second, "fails fast instead of waiting for the lock")
}

func TestWithTx_StatementTimeoutBecomesServiceBusy(t *testing.T) {
	cfg := dbtest.Config(t)
	cfg.StatementTimeout = 100 * time.Millisecond
	d := dbtest.OpenWith(t, cfg)
	ctx := context.Background()

	err := d.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT pg_sleep(5)")
		return err
	})

	assert.ErrorIs(t, err, apperr.ErrServiceBusy)
}

func TestWithTx_NoFreeConnectionBecomesServiceBusy(t *testing.T) {
	cfg := dbtest.Config(t)
	cfg.MaxConns = 1
	cfg.AcquireTimeout = 100 * time.Millisecond
	d := dbtest.OpenWith(t, cfg)
	ctx := context.Background()

	conn, err := d.Pool.Acquire(ctx) // take the only connection
	require.NoError(t, err)
	defer conn.Release()

	start := time.Now()
	err = d.WithTx(ctx, func(pgx.Tx) error { return nil })

	assert.ErrorIs(t, err, apperr.ErrServiceBusy)
	assert.Less(t, time.Since(start), time.Second)
}

func TestWithTx_CallerCancellationIsNotServiceBusy(t *testing.T) {
	cfg := dbtest.Config(t)
	cfg.MaxConns = 1
	d := dbtest.OpenWith(t, cfg)

	conn, err := d.Pool.Acquire(context.Background())
	require.NoError(t, err)
	defer conn.Release()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the client went away

	err = d.WithTx(ctx, func(pgx.Tx) error { return nil })

	require.Error(t, err)
	assert.NotErrorIs(t, err, apperr.ErrServiceBusy)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestConstraintHelpers(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	insert := func(email, role string) error {
		_, err := d.Pool.Exec(ctx, "INSERT INTO users (email, password_hash, role) VALUES ($1, 'h', $2)", email, role)
		return err
	}

	require.NoError(t, insert("ana@example.com", "customer"))

	dup := insert("ANA@example.com", "customer")
	assert.True(t, db.IsUniqueViolation(dup, "users_email_lower_key"), "%v", dup)
	assert.True(t, db.IsUniqueViolation(dup, ""))
	assert.False(t, db.IsUniqueViolation(dup, "other_constraint"))
	assert.False(t, db.IsCheckViolation(dup, ""))

	badRole := insert("bo@example.com", "superuser")
	assert.True(t, db.IsCheckViolation(badRole, "users_role_check"), "%v", badRole)

	_, fkErr := d.Pool.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
		VALUES (uuidv7(), uuidv7(), decode(repeat('00', 32), 'hex'), now())`)
	assert.True(t, db.IsForeignKeyViolation(fkErr, "refresh_tokens_user_id_fkey"), "%v", fkErr)

	noRows := d.Pool.QueryRow(ctx, "SELECT id FROM users WHERE email = 'nobody'").Scan(new(any))
	assert.True(t, db.IsNoRows(noRows))

	assert.False(t, db.IsUniqueViolation(errors.New("plain"), ""))
	assert.False(t, db.IsNoRows(nil))
}
