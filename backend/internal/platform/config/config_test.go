package config_test

import (
	"log/slog"
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
)

const (
	testDatabaseURL = "postgres://u:p@localhost:5432/db?sslmode=disable"
	testJWTSecret   = "test-secret-that-is-at-least-32-bytes-long"
)

// env returns the minimum required variables plus extra.
func env(extra map[string]string) map[string]string {
	vars := map[string]string{"DATABASE_URL": testDatabaseURL, "JWT_SECRET": testJWTSecret}
	maps.Copy(vars, extra)
	return vars
}

func TestLoadFrom_AuthDefaults(t *testing.T) {
	cfg, err := config.LoadFrom(env(nil))
	require.NoError(t, err)

	assert.Equal(t, testJWTSecret, cfg.Auth.JWTSecret)
	assert.Equal(t, 15*time.Minute, cfg.Auth.AccessTokenTTL)
	assert.Equal(t, 30*24*time.Hour, cfg.Auth.RefreshTokenTTL)
	assert.Equal(t, 30*time.Second, cfg.Auth.RefreshReuseGrace)
	assert.Equal(t, int32(5), cfg.Auth.LoginMaxFailures)
	assert.Equal(t, 15*time.Minute, cfg.Auth.LoginLockout)
	assert.True(t, cfg.Auth.CookieSecure)
}

func TestLoadFrom_AuthRules(t *testing.T) {
	tests := map[string]struct {
		vars map[string]string
		want string
	}{
		"missing secret":           {map[string]string{"JWT_SECRET": ""}, "JWT_SECRET"},
		"short secret":             {map[string]string{"JWT_SECRET": "too-short"}, "JWT_SECRET must be at least 32 bytes, got 9"},
		"dev secret in production": {map[string]string{"APP_ENV": "production", "JWT_SECRET": "dev-only-secret-0123456789-0123456789"}, "JWT_SECRET is the development example"},
		"insecure cookie in prod":  {map[string]string{"APP_ENV": "production", "AUTH_COOKIE_SECURE": "false"}, "AUTH_COOKIE_SECURE must be true in production"},
		"access longer than login": {map[string]string{"ACCESS_TOKEN_TTL": "2h", "REFRESH_TOKEN_TTL": "1h"}, "ACCESS_TOKEN_TTL (2h0m0s) must be shorter than REFRESH_TOKEN_TTL (1h0m0s)"},
		"zero failures":            {map[string]string{"LOGIN_MAX_FAILURES": "0"}, "LOGIN_MAX_FAILURES must be at least 1"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := config.LoadFrom(env(tt.vars))
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestLoadFrom_DevSecretIsFineOutsideProduction(t *testing.T) {
	_, err := config.LoadFrom(env(map[string]string{"JWT_SECRET": "dev-only-secret-0123456789-0123456789"}))
	assert.NoError(t, err)
}

func TestLoadFrom_Defaults(t *testing.T) {
	cfg, err := config.LoadFrom(env(nil))
	require.NoError(t, err)

	assert.Equal(t, config.EnvDevelopment, cfg.Env)
	assert.Equal(t, ":8080", cfg.HTTP.Addr)
	assert.Equal(t, 5*time.Second, cfg.HTTP.ReadHeaderTimeout)
	assert.Equal(t, 15*time.Second, cfg.HTTP.ReadTimeout)
	assert.Equal(t, 30*time.Second, cfg.HTTP.WriteTimeout)
	assert.Equal(t, 60*time.Second, cfg.HTTP.IdleTimeout)
	assert.Equal(t, 20*time.Second, cfg.HTTP.ShutdownTimeout)
	assert.Equal(t, int64(1<<20), cfg.HTTP.MaxBodyBytes)
	assert.Equal(t, slog.LevelInfo, cfg.Log.Level)

	assert.Equal(t, testDatabaseURL, cfg.DB.URL)
	assert.Equal(t, int32(20), cfg.DB.MaxConns)
	assert.Equal(t, int32(2), cfg.DB.MinConns)
	assert.Equal(t, time.Second, cfg.DB.AcquireTimeout)
	assert.Equal(t, 2*time.Second, cfg.DB.LockTimeout)
	assert.Equal(t, 5*time.Second, cfg.DB.StatementTimeout)
	assert.Equal(t, 10*time.Second, cfg.DB.IdleInTxTimeout)
}

func TestLoadFrom_RequiresDatabaseURL(t *testing.T) {
	_, err := config.LoadFrom(map[string]string{"JWT_SECRET": testJWTSecret})
	assert.ErrorContains(t, err, "DATABASE_URL")
}

func TestLoadFrom_LogFormatDefaultDependsOnEnvironment(t *testing.T) {
	tests := []struct {
		env  string
		want string
	}{
		{config.EnvDevelopment, config.LogFormatText},
		{config.EnvTest, config.LogFormatJSON},
		{config.EnvProduction, config.LogFormatJSON},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			cfg, err := config.LoadFrom(env(map[string]string{"APP_ENV": tt.env}))
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Log.Format)
		})
	}
}

func TestLoadFrom_ExplicitValues(t *testing.T) {
	cfg, err := config.LoadFrom(env(map[string]string{
		"APP_ENV":               "production",
		"HTTP_ADDR":             "127.0.0.1:9000",
		"HTTP_SHUTDOWN_TIMEOUT": "3s",
		"HTTP_MAX_BODY_BYTES":   "2048",
		"LOG_LEVEL":             "debug",
		"LOG_FORMAT":            "text",
		"DB_MAX_CONNS":          "50",
		"DB_MIN_CONNS":          "0",
		"DB_LOCK_TIMEOUT":       "250ms",
	}))
	require.NoError(t, err)

	assert.Equal(t, "127.0.0.1:9000", cfg.HTTP.Addr)
	assert.Equal(t, 3*time.Second, cfg.HTTP.ShutdownTimeout)
	assert.Equal(t, int64(2048), cfg.HTTP.MaxBodyBytes)
	assert.Equal(t, slog.LevelDebug, cfg.Log.Level)
	assert.Equal(t, config.LogFormatText, cfg.Log.Format)
	assert.Equal(t, int32(50), cfg.DB.MaxConns)
	assert.Equal(t, int32(0), cfg.DB.MinConns)
	assert.Equal(t, 250*time.Millisecond, cfg.DB.LockTimeout)
}

func TestLoadFrom_RejectsUnparsableValues(t *testing.T) {
	tests := map[string]map[string]string{
		"duration":  {"HTTP_READ_TIMEOUT": "fast"},
		"integer":   {"HTTP_MAX_BODY_BYTES": "lots"},
		"log level": {"LOG_LEVEL": "loud"},
		"int32":     {"DB_MAX_CONNS": "99999999999"},
	}
	for name, vars := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := config.LoadFrom(env(vars))
			assert.Error(t, err)
		})
	}
}

func TestLoadFrom_ReportsEveryInvalidSettingAtOnce(t *testing.T) {
	_, err := config.LoadFrom(env(map[string]string{
		"APP_ENV":             "staging",
		"HTTP_IDLE_TIMEOUT":   "0s",
		"HTTP_MAX_BODY_BYTES": "-1",
		"LOG_FORMAT":          "xml",
		"DB_MAX_CONNS":        "5",
		"DB_MIN_CONNS":        "6",
		"DB_LOCK_TIMEOUT":     "0s",
	}))
	require.Error(t, err)

	msg := err.Error()
	assert.Contains(t, msg, "APP_ENV must be development, test or production")
	assert.Contains(t, msg, "HTTP_IDLE_TIMEOUT must be positive")
	assert.Contains(t, msg, "HTTP_MAX_BODY_BYTES must be positive")
	assert.Contains(t, msg, "LOG_FORMAT must be json or text")
	assert.Contains(t, msg, "DB_MIN_CONNS must be between 0 and DB_MAX_CONNS (5), got 6")
	assert.Contains(t, msg, "DB_LOCK_TIMEOUT must be positive")
}

// An empty variable counts as unset, so the default applies. This matches a
// line like "HTTP_ADDR=" left blank in .env.
func TestLoadFrom_EmptyVariableMeansDefault(t *testing.T) {
	cfg, err := config.LoadFrom(env(map[string]string{"HTTP_ADDR": ""}))
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTP.Addr)
}

// Validate also guards configurations built in code (tests, tools), where
// empty values are possible.
func TestValidate_RejectsEmptyValuesSetInCode(t *testing.T) {
	cfg, err := config.LoadFrom(env(nil))
	require.NoError(t, err)

	cfg.HTTP.Addr = ""
	cfg.DB.URL = ""
	err = cfg.Validate()
	assert.ErrorContains(t, err, "HTTP_ADDR must not be empty")
	assert.ErrorContains(t, err, "DATABASE_URL must not be empty")
}
