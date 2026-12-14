// Package db opens the PostgreSQL connection pool and runs transactions with
// the project's rules (docs/spec.md section 7):
//
//   - every session gets lock_timeout, statement_timeout and
//     idle_in_transaction_session_timeout, so a stuck lock or query fails fast
//     instead of piling up requests;
//   - waiting too long for a free connection, a lock or a statement becomes
//     SERVICE_BUSY (503), never a hung request;
//   - transactions run at READ COMMITTED (ADR-0003); correctness comes from
//     conditional updates, row locks and constraints.
package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
)

// connectTimeout bounds the first connection check in Open.
const connectTimeout = 5 * time.Second

// DB is the connection pool plus the transaction rules every module shares.
type DB struct {
	// Pool runs single statements outside a transaction (sqlc queries accept it directly).
	Pool *pgxpool.Pool

	acquireTimeout time.Duration
}

// Open creates the pool, applies the session timeouts and checks that the
// database answers. appName shows up in pg_stat_activity, so you can tell
// the api's connections from the worker's.
func Open(ctx context.Context, cfg config.DB, appName string) (*DB, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pcfg.MaxConns = cfg.MaxConns
	pcfg.MinConns = cfg.MinConns

	// Startup parameters apply to every connection the pool opens.
	params := pcfg.ConnConfig.RuntimeParams
	params["application_name"] = appName
	params["TimeZone"] = "UTC"
	params["lock_timeout"] = milliseconds(cfg.LockTimeout)
	params["statement_timeout"] = milliseconds(cfg.StatementTimeout)
	params["idle_in_transaction_session_timeout"] = milliseconds(cfg.IdleInTxTimeout)

	// pgx returns timestamptz values in the machine's local zone by default.
	// The project works in UTC (docs/conventions.md), so decode as UTC.
	pcfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{
			Name:  "timestamptz",
			OID:   pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		})
		return nil
	}

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	return &DB{Pool: pool, acquireTimeout: cfg.AcquireTimeout}, nil
}

// Close closes every connection. Call it after the HTTP server has stopped.
func (d *DB) Close() {
	d.Pool.Close()
}

// Ping checks that the database answers; used by the /readyz check.
func (d *DB) Ping(ctx context.Context) error {
	return d.Pool.Ping(ctx)
}

// WithTx runs fn inside a READ COMMITTED transaction. It commits if fn returns
// nil and rolls back otherwise (also if fn panics; the panic continues).
//
// Waiting longer than DB_ACQUIRE_TIMEOUT for a connection, hitting
// lock_timeout or statement_timeout, or a deadlock all come back as
// apperr.ErrServiceBusy wrapping the original error, so the caller answers
// 503 and the client retries. Other errors from fn are returned unchanged.
func (d *DB) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	acquireCtx, cancel := context.WithTimeout(ctx, d.acquireTimeout)
	conn, err := d.Pool.Acquire(acquireCtx)
	cancel()
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return apperr.ErrServiceBusy.WithCause(fmt.Errorf("no free database connection within %s: %w", d.acquireTimeout, err))
		}
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Release()

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return translate(fmt.Errorf("begin transaction: %w", err))
	}
	defer func() {
		// No-op after a successful commit. Uses a context that is not
		// cancelled, so a request that was cancelled still rolls back cleanly.
		rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectTimeout)
		defer cancel()
		_ = tx.Rollback(rbCtx)
	}()

	if err := fn(tx); err != nil {
		return translate(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return translate(fmt.Errorf("commit: %w", err))
	}
	return nil
}

// Postgres error codes (https://www.postgresql.org/docs/current/errcodes-appendix.html).
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
	codeCheckViolation      = "23514"
	codeLockNotAvailable    = "55P03" // lock_timeout expired
	codeQueryCanceled       = "57014" // statement_timeout expired, or the query was cancelled
	codeDeadlockDetected    = "40P01"
	codeTooManyConnections  = "53300"
)

// translate turns "the database is overloaded or stuck" errors into
// SERVICE_BUSY and passes everything else through unchanged.
func translate(err error) error {
	if _, ok := apperr.As(err); ok {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case codeLockNotAvailable, codeQueryCanceled, codeDeadlockDetected, codeTooManyConnections:
			return apperr.ErrServiceBusy.WithCause(err)
		}
	}
	return err
}

// IsUniqueViolation reports whether err is a unique-constraint violation. If
// constraint is not empty, it must also be the violated constraint or index,
// e.g. "users_email_lower_key".
func IsUniqueViolation(err error, constraint string) bool {
	return isViolation(err, codeUniqueViolation, constraint)
}

// IsCheckViolation reports whether err is a CHECK-constraint violation,
// optionally of the named constraint.
func IsCheckViolation(err error, constraint string) bool {
	return isViolation(err, codeCheckViolation, constraint)
}

// IsForeignKeyViolation reports whether err is a foreign-key violation,
// optionally of the named constraint.
func IsForeignKeyViolation(err error, constraint string) bool {
	return isViolation(err, codeForeignKeyViolation, constraint)
}

// IsNoRows reports whether a query that expects one row found none.
func IsNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

func isViolation(err error, code, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}

// milliseconds formats d for a Postgres setting such as lock_timeout.
func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%dms", d.Milliseconds())
}
