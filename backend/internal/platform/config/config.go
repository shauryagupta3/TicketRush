// Package config loads the settings shared by the TicketRush binaries from
// environment variables. There are no config files: every setting is listed in
// .env.example with its default.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Accepted values of APP_ENV.
const (
	EnvDevelopment = "development"
	EnvTest        = "test"
	EnvProduction  = "production"
)

// Accepted values of LOG_FORMAT.
const (
	LogFormatJSON = "json"
	LogFormatText = "text"
)

// Config holds every setting. Each binary reads the parts it needs.
type Config struct {
	// Env is the deployment environment: development, test or production.
	Env  string `env:"APP_ENV" envDefault:"development"`
	HTTP HTTP
	Log  Log
	DB   DB
	Auth Auth
}

// devJWTSecretMarker appears in the example secret in .env.example. A
// production configuration containing it is rejected.
const devJWTSecretMarker = "dev-only"

// minJWTSecretBytes is the shortest accepted signing secret: HS256 needs at
// least 256 bits of key material to be as strong as its hash.
const minJWTSecretBytes = 32

// Auth configures accounts, tokens and login protection (docs/spec.md 16.1).
type Auth struct {
	// JWTSecret signs access tokens (HS256). At least 32 bytes; never logged.
	JWTSecret string `env:"JWT_SECRET,required"`
	// AccessTokenTTL is how long an access token is valid.
	AccessTokenTTL time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"15m"`
	// RefreshTokenTTL is how long a refresh token (and so a login) lasts.
	RefreshTokenTTL time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"720h"`
	// RefreshReuseGrace is how long an already used refresh token is still
	// accepted (two tabs refreshing at once). Later reuse revokes the login.
	RefreshReuseGrace time.Duration `env:"REFRESH_REUSE_GRACE" envDefault:"30s"`
	// LoginMaxFailures consecutive failed logins lock the account.
	LoginMaxFailures int32 `env:"LOGIN_MAX_FAILURES" envDefault:"5"`
	// LoginLockout is how long a locked account stays locked.
	LoginLockout time.Duration `env:"LOGIN_LOCKOUT" envDefault:"15m"`
	// CookieSecure sets the Secure flag on the refresh cookie. Browsers accept
	// Secure cookies from http://localhost, so it stays on in development.
	CookieSecure bool `env:"AUTH_COOKIE_SECURE" envDefault:"true"`
}

// DB configures the PostgreSQL connection pool (docs/spec.md section 7.3).
type DB struct {
	// URL is the connection string, e.g.
	// postgres://user:password@localhost:5432/ticketrush?sslmode=disable.
	// It contains a password: never log it.
	URL string `env:"DATABASE_URL,required"`
	// MaxConns is the most connections the pool opens.
	MaxConns int32 `env:"DB_MAX_CONNS" envDefault:"20"`
	// MinConns is how many connections the pool keeps open when idle.
	MinConns int32 `env:"DB_MIN_CONNS" envDefault:"2"`
	// AcquireTimeout bounds the wait for a free connection before a
	// transaction gives up with SERVICE_BUSY.
	AcquireTimeout time.Duration `env:"DB_ACQUIRE_TIMEOUT" envDefault:"1s"`
	// LockTimeout bounds the wait for a row lock (Postgres lock_timeout).
	LockTimeout time.Duration `env:"DB_LOCK_TIMEOUT" envDefault:"2s"`
	// StatementTimeout bounds any single statement (Postgres statement_timeout).
	StatementTimeout time.Duration `env:"DB_STATEMENT_TIMEOUT" envDefault:"5s"`
	// IdleInTxTimeout ends sessions that sit inside an open transaction doing
	// nothing (Postgres idle_in_transaction_session_timeout).
	IdleInTxTimeout time.Duration `env:"DB_IDLE_IN_TX_TIMEOUT" envDefault:"10s"`
}

// HTTP configures the HTTP server.
type HTTP struct {
	// Addr is the listen address, e.g. ":8080" or "127.0.0.1:8080".
	Addr string `env:"HTTP_ADDR" envDefault:":8080"`
	// ReadHeaderTimeout limits how long a client may take to send headers (slowloris protection).
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT" envDefault:"5s"`
	// ReadTimeout limits reading the whole request, body included.
	ReadTimeout time.Duration `env:"HTTP_READ_TIMEOUT" envDefault:"15s"`
	// WriteTimeout limits writing the response.
	WriteTimeout time.Duration `env:"HTTP_WRITE_TIMEOUT" envDefault:"30s"`
	// IdleTimeout limits how long a keep-alive connection may sit unused.
	IdleTimeout time.Duration `env:"HTTP_IDLE_TIMEOUT" envDefault:"60s"`
	// ShutdownTimeout is how long in-flight requests get to finish on shutdown.
	ShutdownTimeout time.Duration `env:"HTTP_SHUTDOWN_TIMEOUT" envDefault:"20s"`
	// MaxBodyBytes caps JSON request bodies.
	MaxBodyBytes int64 `env:"HTTP_MAX_BODY_BYTES" envDefault:"1048576"`
}

// Log configures logging.
type Log struct {
	// Level is debug, info, warn or error.
	Level slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	// Format is json or text. Empty means text in development and json elsewhere.
	Format string `env:"LOG_FORMAT"`
}

// Load reads the configuration from the process environment and validates it.
func Load() (Config, error) {
	return LoadFrom(nil)
}

// LoadFrom reads the configuration from vars instead of the process
// environment; nil means the process environment. Tests use it to avoid
// touching real environment variables.
func LoadFrom(vars map[string]string) (Config, error) {
	var cfg Config
	if err := env.ParseWithOptions(&cfg, env.Options{Environment: vars}); err != nil {
		return Config{}, fmt.Errorf("read environment: %w", err)
	}
	if cfg.Log.Format == "" {
		cfg.Log.Format = LogFormatJSON
		if cfg.Env == EnvDevelopment {
			cfg.Log.Format = LogFormatText
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate reports every invalid setting at once, so a misconfigured
// deployment shows all its problems in one run.
func (c Config) Validate() error {
	var errs []error

	switch c.Env {
	case EnvDevelopment, EnvTest, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be development, test or production, got %q", c.Env))
	}

	if c.HTTP.Addr == "" {
		errs = append(errs, errors.New("HTTP_ADDR must not be empty"))
	}
	durations := []struct {
		name  string
		value time.Duration
	}{
		{"HTTP_READ_HEADER_TIMEOUT", c.HTTP.ReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", c.HTTP.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", c.HTTP.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", c.HTTP.IdleTimeout},
		{"HTTP_SHUTDOWN_TIMEOUT", c.HTTP.ShutdownTimeout},
	}
	for _, d := range durations {
		if d.value <= 0 {
			errs = append(errs, fmt.Errorf("%s must be positive, got %s", d.name, d.value))
		}
	}
	if c.HTTP.MaxBodyBytes <= 0 {
		errs = append(errs, fmt.Errorf("HTTP_MAX_BODY_BYTES must be positive, got %d", c.HTTP.MaxBodyBytes))
	}

	switch c.Log.Format {
	case LogFormatJSON, LogFormatText:
	default:
		errs = append(errs, fmt.Errorf("LOG_FORMAT must be json or text, got %q", c.Log.Format))
	}

	errs = append(errs, c.DB.validate()...)
	errs = append(errs, c.Auth.validate(c.Env)...)

	return errors.Join(errs...)
}

func (a Auth) validate(environment string) []error {
	var errs []error
	if len(a.JWTSecret) < minJWTSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d bytes, got %d", minJWTSecretBytes, len(a.JWTSecret)))
	}
	if environment == EnvProduction && strings.Contains(a.JWTSecret, devJWTSecretMarker) {
		errs = append(errs, errors.New("JWT_SECRET is the development example; set a real secret in production"))
	}
	if environment == EnvProduction && !a.CookieSecure {
		errs = append(errs, errors.New("AUTH_COOKIE_SECURE must be true in production"))
	}
	durations := []struct {
		name  string
		value time.Duration
	}{
		{"ACCESS_TOKEN_TTL", a.AccessTokenTTL},
		{"REFRESH_TOKEN_TTL", a.RefreshTokenTTL},
		{"REFRESH_REUSE_GRACE", a.RefreshReuseGrace},
		{"LOGIN_LOCKOUT", a.LoginLockout},
	}
	for _, d := range durations {
		if d.value <= 0 {
			errs = append(errs, fmt.Errorf("%s must be positive, got %s", d.name, d.value))
		}
	}
	if a.AccessTokenTTL >= a.RefreshTokenTTL {
		errs = append(errs, fmt.Errorf("ACCESS_TOKEN_TTL (%s) must be shorter than REFRESH_TOKEN_TTL (%s)", a.AccessTokenTTL, a.RefreshTokenTTL))
	}
	if a.LoginMaxFailures < 1 {
		errs = append(errs, fmt.Errorf("LOGIN_MAX_FAILURES must be at least 1, got %d", a.LoginMaxFailures))
	}
	return errs
}

func (d DB) validate() []error {
	var errs []error
	if d.URL == "" {
		errs = append(errs, errors.New("DATABASE_URL must not be empty"))
	}
	if d.MaxConns <= 0 {
		errs = append(errs, fmt.Errorf("DB_MAX_CONNS must be positive, got %d", d.MaxConns))
	}
	if d.MinConns < 0 || d.MinConns > d.MaxConns {
		errs = append(errs, fmt.Errorf("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS (%d), got %d", d.MaxConns, d.MinConns))
	}
	durations := []struct {
		name  string
		value time.Duration
	}{
		{"DB_ACQUIRE_TIMEOUT", d.AcquireTimeout},
		{"DB_LOCK_TIMEOUT", d.LockTimeout},
		{"DB_STATEMENT_TIMEOUT", d.StatementTimeout},
		{"DB_IDLE_IN_TX_TIMEOUT", d.IdleInTxTimeout},
	}
	for _, dur := range durations {
		if dur.value <= 0 {
			errs = append(errs, fmt.Errorf("%s must be positive, got %s", dur.name, dur.value))
		}
	}
	return errs
}
