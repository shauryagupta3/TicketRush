package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

func decodeLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var line map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &line), "log output: %s", buf.String())
	return line
}

func TestNew_AddsContextAttributesToEveryRecord(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.New(&buf, slog.LevelInfo, "json")

	ctx := logging.With(context.Background(), slog.String(logging.KeyRequestID, "req-1"))
	ctx = logging.With(ctx, slog.String("user_id", "u-1"))
	logger.InfoContext(ctx, "hello", "n", 1)

	line := decodeLine(t, &buf)
	assert.Equal(t, "hello", line["msg"])
	assert.Equal(t, "req-1", line[logging.KeyRequestID])
	assert.Equal(t, "u-1", line["user_id"])
	assert.InDelta(t, 1, line["n"], 0)
}

func TestWith_DoesNotChangeTheParentContext(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.New(&buf, slog.LevelInfo, "json")

	parent := logging.With(context.Background(), slog.String("a", "1"))
	_ = logging.With(parent, slog.String("b", "2"))
	logger.InfoContext(parent, "parent only")

	line := decodeLine(t, &buf)
	assert.Equal(t, "1", line["a"])
	assert.NotContains(t, line, "b")
}

func TestNew_KeepsContextAttributesAfterLoggerWith(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.New(&buf, slog.LevelInfo, "json").With("component", "test")

	ctx := logging.With(context.Background(), slog.String(logging.KeyRequestID, "req-2"))
	logger.InfoContext(ctx, "x")

	line := decodeLine(t, &buf)
	assert.Equal(t, "test", line["component"])
	assert.Equal(t, "req-2", line[logging.KeyRequestID])
}

func TestNew_RespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.New(&buf, slog.LevelWarn, "json")

	logger.Info("dropped")
	assert.Empty(t, buf.String())

	logger.Warn("kept")
	assert.Contains(t, buf.String(), "kept")
}

func TestNew_TextFormat(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.New(&buf, slog.LevelInfo, "text")

	logger.Info("hello", "k", "v")

	out := buf.String()
	assert.True(t, strings.Contains(out, "msg=hello") && strings.Contains(out, "k=v"), out)
}
