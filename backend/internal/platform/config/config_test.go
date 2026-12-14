package config_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
)

func TestLoadFrom_Defaults(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{})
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
			cfg, err := config.LoadFrom(map[string]string{"APP_ENV": tt.env})
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Log.Format)
		})
	}
}

func TestLoadFrom_ExplicitValues(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":               "production",
		"HTTP_ADDR":             "127.0.0.1:9000",
		"HTTP_SHUTDOWN_TIMEOUT": "3s",
		"HTTP_MAX_BODY_BYTES":   "2048",
		"LOG_LEVEL":             "debug",
		"LOG_FORMAT":            "text",
	})
	require.NoError(t, err)

	assert.Equal(t, "127.0.0.1:9000", cfg.HTTP.Addr)
	assert.Equal(t, 3*time.Second, cfg.HTTP.ShutdownTimeout)
	assert.Equal(t, int64(2048), cfg.HTTP.MaxBodyBytes)
	assert.Equal(t, slog.LevelDebug, cfg.Log.Level)
	assert.Equal(t, config.LogFormatText, cfg.Log.Format)
}

func TestLoadFrom_RejectsUnparsableValues(t *testing.T) {
	tests := map[string]map[string]string{
		"duration":  {"HTTP_READ_TIMEOUT": "fast"},
		"integer":   {"HTTP_MAX_BODY_BYTES": "lots"},
		"log level": {"LOG_LEVEL": "loud"},
	}
	for name, vars := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := config.LoadFrom(vars)
			assert.Error(t, err)
		})
	}
}

func TestLoadFrom_ReportsEveryInvalidSettingAtOnce(t *testing.T) {
	_, err := config.LoadFrom(map[string]string{
		"APP_ENV":             "staging",
		"HTTP_IDLE_TIMEOUT":   "0s",
		"HTTP_MAX_BODY_BYTES": "-1",
		"LOG_FORMAT":          "xml",
	})
	require.Error(t, err)

	msg := err.Error()
	assert.Contains(t, msg, "APP_ENV must be development, test or production")
	assert.Contains(t, msg, "HTTP_IDLE_TIMEOUT must be positive")
	assert.Contains(t, msg, "HTTP_MAX_BODY_BYTES must be positive")
	assert.Contains(t, msg, "LOG_FORMAT must be json or text")
}

// An empty variable counts as unset, so the default applies. This matches a
// line like "HTTP_ADDR=" left blank in .env.
func TestLoadFrom_EmptyVariableMeansDefault(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{"HTTP_ADDR": ""})
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTP.Addr)
}

// Validate also guards configurations built in code (tests, tools), where an
// empty address is possible.
func TestValidate_RejectsEmptyAddress(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{})
	require.NoError(t, err)

	cfg.HTTP.Addr = ""
	assert.ErrorContains(t, cfg.Validate(), "HTTP_ADDR must not be empty")
}
