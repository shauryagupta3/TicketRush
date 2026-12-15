package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// fastParams keep tests quick; production uses DefaultPasswordParams.
var fastParams = PasswordParams{MemoryKiB: 64, Iterations: 1, Parallelism: 1, SaltBytes: 16, KeyBytes: 32}

func TestHasher_HashAndVerify(t *testing.T) {
	h := NewHasher(fastParams, 2, time.Second)
	ctx := context.Background()

	encoded, err := h.Hash(ctx, "correct horse battery staple")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(encoded, "$argon2id$v=19$m=64,t=1,p=1$"), encoded)

	ok, err := h.Verify(ctx, "correct horse battery staple", encoded)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = h.Verify(ctx, "correct horse battery stapl", encoded)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestHasher_SamePasswordGetsDifferentHashes(t *testing.T) {
	h := NewHasher(fastParams, 2, time.Second)
	a, err := h.Hash(context.Background(), "same password")
	require.NoError(t, err)
	b, err := h.Hash(context.Background(), "same password")
	require.NoError(t, err)
	assert.NotEqual(t, a, b, "random salt")
}

func TestHasher_VerifiesHashesMadeWithOtherParameters(t *testing.T) {
	old := NewHasher(fastParams, 1, time.Second)
	encoded, err := old.Hash(context.Background(), "password-123")
	require.NoError(t, err)

	stronger := fastParams
	stronger.Iterations = 3
	ok, err := NewHasher(stronger, 1, time.Second).Verify(context.Background(), "password-123", encoded)
	require.NoError(t, err)
	assert.True(t, ok, "parameters are read from the stored hash")
}

func TestHasher_DefaultParamsProduceOWASPHash(t *testing.T) {
	encoded, err := NewHasher(DefaultPasswordParams, 1, time.Second).Hash(context.Background(), "password-123")
	require.NoError(t, err)
	assert.Contains(t, encoded, "$m=19456,t=2,p=1$")
}

func TestHasher_RejectsMalformedHashes(t *testing.T) {
	h := NewHasher(fastParams, 1, time.Second)
	good, err := h.Hash(context.Background(), "x")
	require.NoError(t, err)
	parts := strings.Split(good, "$")

	tests := map[string]string{
		"empty":          "",
		"bcrypt":         "$2a$10$abcdefghijklmnopqrstuv",
		"argon2i":        strings.Replace(good, "argon2id", "argon2i", 1),
		"bad version":    strings.Replace(good, "v=19", "v=16", 1),
		"bad params":     strings.Replace(good, "m=64,t=1,p=1", "m=x", 1),
		"huge memory":    strings.Replace(good, "m=64", "m=99999999", 1),
		"zero time":      strings.Replace(good, "t=1", "t=0", 1),
		"bad salt":       strings.Join([]string{"", parts[1], parts[2], parts[3], "!!!", parts[5]}, "$"),
		"empty key":      strings.Join([]string{"", parts[1], parts[2], parts[3], parts[4], ""}, "$"),
		"too many parts": good + "$extra",
	}
	for name, encoded := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := h.Verify(context.Background(), "x", encoded)
			assert.ErrorIs(t, err, errMalformedHash)
		})
	}
}

func TestHasher_BusyWhenAllSlotsAreTaken(t *testing.T) {
	h := NewHasher(fastParams, 1, 50*time.Millisecond)
	require.NoError(t, h.acquire(context.Background())) // occupy the only slot
	defer h.release()

	start := time.Now()
	_, err := h.Hash(context.Background(), "x")

	assert.ErrorIs(t, err, apperr.ErrServiceBusy)
	assert.Less(t, time.Since(start), time.Second)
}

func TestHasher_StopsWaitingWhenTheCallerGivesUp(t *testing.T) {
	h := NewHasher(fastParams, 1, time.Minute)
	require.NoError(t, h.acquire(context.Background()))
	defer h.release()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := h.Hash(ctx, "x")

	assert.ErrorIs(t, err, context.Canceled)
}

func TestHasher_VerifyDummy(t *testing.T) {
	h := NewHasher(fastParams, 1, time.Second)
	require.NoError(t, h.VerifyDummy(context.Background(), "anything"))
	require.NoError(t, h.VerifyDummy(context.Background(), "again"), "dummy hash is reused")
}
