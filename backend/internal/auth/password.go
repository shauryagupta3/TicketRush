package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// PasswordParams are the argon2id settings. Stored hashes record the settings
// they were made with, so the defaults can be raised later without breaking
// existing passwords.
type PasswordParams struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltBytes   uint32
	KeyBytes    uint32
}

// DefaultPasswordParams follow the OWASP minimum for argon2id: 19 MiB of
// memory, 2 iterations, parallelism 1 (OWASP Password Storage Cheat Sheet).
var DefaultPasswordParams = PasswordParams{
	MemoryKiB:   19 * 1024,
	Iterations:  2,
	Parallelism: 1,
	SaltBytes:   16,
	KeyBytes:    32,
}

// maxMemoryKiB caps the memory a stored hash may ask for (1 GiB), so a
// corrupted or hostile hash cannot make Verify exhaust memory.
const maxMemoryKiB = 1024 * 1024

var errMalformedHash = errors.New("malformed password hash")

// Hasher hashes and checks passwords with argon2id.
//
// argon2id is slow and memory-hungry on purpose. A burst of logins would
// otherwise run hundreds of hashes at once and exhaust the machine's memory
// (19 MiB each), so at most maxConcurrent hashes run at a time; the rest wait
// up to queueWait and then get SERVICE_BUSY.
type Hasher struct {
	params    PasswordParams
	slots     chan struct{}
	queueWait time.Duration

	dummyOnce sync.Once
	dummy     string
}

// NewHasher returns a Hasher. maxConcurrent must be at least 1.
func NewHasher(params PasswordParams, maxConcurrent int, queueWait time.Duration) *Hasher {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	return &Hasher{params: params, slots: make(chan struct{}, maxConcurrent), queueWait: queueWait}
}

// Hash returns the password's hash in the standard PHC string format:
// $argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, h.params.SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()

	key := argon2.IDKey([]byte(password), salt, h.params.Iterations, h.params.MemoryKiB, h.params.Parallelism, h.params.KeyBytes)
	return encodeHash(h.params, salt, key), nil
}

// Verify reports whether password matches encoded. The comparison takes the
// same time whether the first or the last byte differs.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	params, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()

	got := argon2.IDKey([]byte(password), salt, params.Iterations, params.MemoryKiB, params.Parallelism, uint32(len(want))) //nolint:gosec // len(want) is a decoded hash length, far below 2^32
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// VerifyDummy spends the same time as Verify without a real hash. Login calls
// it for unknown emails, so response time does not reveal whether an email
// has an account.
func (h *Hasher) VerifyDummy(ctx context.Context, password string) error {
	h.dummyOnce.Do(func() {
		salt := make([]byte, h.params.SaltBytes)
		key := argon2.IDKey([]byte("dummy"), salt, h.params.Iterations, h.params.MemoryKiB, h.params.Parallelism, h.params.KeyBytes)
		h.dummy = encodeHash(h.params, salt, key)
	})
	_, err := h.Verify(ctx, password, h.dummy)
	return err
}

func (h *Hasher) acquire(ctx context.Context) error {
	timer := time.NewTimer(h.queueWait)
	defer timer.Stop()
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-timer.C:
		return apperr.ErrServiceBusy.WithCause(errors.New("too many password hashes in progress"))
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.slots }

var b64 = base64.RawStdEncoding

func encodeHash(p PasswordParams, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.MemoryKiB, p.Iterations, p.Parallelism, b64.EncodeToString(salt), b64.EncodeToString(key))
}

func decodeHash(encoded string) (PasswordParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return PasswordParams{}, nil, nil, errMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return PasswordParams{}, nil, nil, fmt.Errorf("%w: unsupported version", errMalformedHash)
	}
	var p PasswordParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return PasswordParams{}, nil, nil, fmt.Errorf("%w: parameters", errMalformedHash)
	}
	if p.MemoryKiB == 0 || p.MemoryKiB > maxMemoryKiB || p.Iterations == 0 || p.Parallelism == 0 {
		return PasswordParams{}, nil, nil, fmt.Errorf("%w: parameters out of range", errMalformedHash)
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return PasswordParams{}, nil, nil, fmt.Errorf("%w: salt", errMalformedHash)
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) == 0 {
		return PasswordParams{}, nil, nil, fmt.Errorf("%w: key", errMalformedHash)
	}
	return p, salt, key, nil
}
