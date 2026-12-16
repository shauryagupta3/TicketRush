package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/dbtest"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
)

const testJWTSecret = "test-secret-that-is-at-least-32-bytes-long"

// syncBuffer is a bytes.Buffer safe to write from the server goroutine while
// the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startAPI boots the real API on a random port with a fresh database and
// returns its base URL, its logs and a function that stops it the way
// Ctrl+C would (and checks the shutdown was clean).
func startAPI(t *testing.T) (base string, logs *syncBuffer, stop func()) {
	t.Helper()
	base, logs, stop, _ = startAPIWithDB(t)
	return base, logs, stop
}

// startAPIWithDB is startAPI that also returns the database URL, for tests
// that need to arrange data directly (see helpers_test.go).
func startAPIWithDB(t *testing.T) (base string, logs *syncBuffer, stop func(), dbURL string) {
	t.Helper()
	dbURL = dbtest.URL(t)
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":      "test",
		"HTTP_ADDR":    "127.0.0.1:0",
		"DATABASE_URL": dbURL,
		"JWT_SECRET":   testJWTSecret,
		// Go's cookie jar only returns Secure cookies over HTTPS; the test
		// server is plain HTTP.
		"AUTH_COOKIE_SECURE": "false",
	})
	require.NoError(t, err)

	logs = &syncBuffer{}
	logger := logging.New(logs, cfg.Log.Level, cfg.Log.Format)

	ctx, cancel := context.WithCancel(context.Background())
	addrCh := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, logger, func(a net.Addr) { addrCh <- a }) }()

	select {
	case a := <-addrCh:
		base = "http://" + a.String()
	case err := <-done:
		cancel()
		t.Fatalf("server did not start: %v", err)
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("server did not start in time")
	}

	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Fatal("server did not shut down")
		}
	}
	t.Cleanup(stop)
	return base, logs, stop, dbURL
}

// TestAPI calls the real API over HTTP, then shuts it down the way Ctrl+C would.
func TestAPI(t *testing.T) {
	base, logs, stop := startAPI(t)
	c := newClient(t)

	t.Run("healthz", func(t *testing.T) {
		res := c.do(t, http.MethodGet, base+"/healthz", nil)
		assert.Equal(t, http.StatusOK, res.status)
		assert.NotEmpty(t, res.header.Get(httpx.HeaderRequestID))
	})

	t.Run("readyz checks postgres", func(t *testing.T) {
		res := c.do(t, http.MethodGet, base+"/readyz", nil)
		assert.Equal(t, http.StatusOK, res.status)
		assert.JSONEq(t, `{"status":"ready","checks":{"postgres":"ok"}}`, string(res.body))
	})

	t.Run("version is served from the OpenAPI contract", func(t *testing.T) {
		res := c.do(t, http.MethodGet, base+"/api/v1/version", nil)
		require.Equal(t, http.StatusOK, res.status, string(res.body))

		var v apigen.Version
		require.NoError(t, json.Unmarshal(res.body, &v))
		assert.Equal(t, "dev", v.Version)
		assert.Equal(t, apigen.VersionEnvironment("test"), v.Environment)
		assert.WithinDuration(t, time.Now(), v.ServerTime, time.Minute)
		assert.Equal(t, time.UTC, v.ServerTime.Location())
	})

	t.Run("wrong method on a spec route is a JSON 405", func(t *testing.T) {
		res := c.do(t, http.MethodDelete, base+"/api/v1/version", nil)
		assert.Equal(t, http.StatusMethodNotAllowed, res.status)
		assert.Contains(t, res.header.Get("Allow"), "GET")
	})

	t.Run("unknown API route is a JSON 404 with the request ID", func(t *testing.T) {
		res := c.doWithID(t, http.MethodGet, base+"/api/v1/does-not-exist", nil, "req-from-test")
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "req-from-test", res.header.Get(httpx.HeaderRequestID))

		var body httpx.ErrorBody
		require.NoError(t, json.Unmarshal(res.body, &body))
		assert.Equal(t, "NOT_FOUND", body.Error.Code)
		assert.Equal(t, "req-from-test", body.Error.RequestID)
	})

	stop()

	out := logs.String()
	assert.Contains(t, out, `"msg":"api listening"`)
	assert.Contains(t, out, `"request_id":"req-from-test"`)
	assert.Contains(t, out, `"route":"unmatched"`)
	assert.Contains(t, out, `"msg":"shutdown complete"`)
}

// TestAuthFlow walks through a whole session the way the browser will.
func TestAuthFlow(t *testing.T) {
	base, logs, _ := startAPI(t)
	c := newClient(t)
	api := base + "/api/v1"

	// Register: logged in at once, refresh token in an HttpOnly cookie.
	res := c.do(t, http.MethodPost, api+"/auth/register", map[string]any{"email": "Ana@Example.com", "password": "correct horse battery"})
	require.Equal(t, http.StatusCreated, res.status, string(res.body))
	session := decodeSession(t, res)
	assert.Equal(t, "ana@example.com", session.User.Email)
	assert.Equal(t, apigen.Customer, session.User.Role)
	assert.Equal(t, 900, session.ExpiresIn)
	cookie := res.header.Get("Set-Cookie")
	for _, part := range []string{"tr_refresh=", "Path=/api/v1/auth", "HttpOnly", "SameSite=Strict", "Max-Age=2592000"} {
		assert.Contains(t, cookie, part)
	}
	assert.NotContains(t, string(res.body), extractCookieValue(cookie), "the refresh token never appears in JSON")

	// /me needs the access token.
	res = c.do(t, http.MethodGet, api+"/me", nil)
	assert.Equal(t, http.StatusUnauthorized, res.status)
	assert.Equal(t, `Bearer realm="ticketrush"`, res.header.Get("WWW-Authenticate"))
	assert.Equal(t, "UNAUTHENTICATED", errorCode(t, res))

	c.bearer = session.AccessToken
	res = c.do(t, http.MethodGet, api+"/me", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	var me apigen.User
	require.NoError(t, json.Unmarshal(res.body, &me))
	assert.Equal(t, session.User.Id, me.Id)

	// The access log line of an authenticated request carries the user.
	assert.Regexp(t, `"msg":"http request".*"route":"GET /api/v1/me".*"status":200.*"user_id":"`+session.User.Id.String()+`"`, logs.String())

	c.bearer = "not-a-real-token"
	res = c.do(t, http.MethodGet, api+"/me", nil)
	assert.Equal(t, http.StatusUnauthorized, res.status)
	assert.Contains(t, res.header.Get("WWW-Authenticate"), `error="invalid_token"`)
	c.bearer = ""

	// Refresh: the cookie (sent automatically by the jar) is rotated.
	res = c.do(t, http.MethodPost, api+"/auth/refresh", nil)
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	refreshed := decodeSession(t, res)
	assert.NotEqual(t, session.AccessToken, refreshed.AccessToken)
	assert.NotEqual(t, extractCookieValue(cookie), extractCookieValue(res.header.Get("Set-Cookie")))

	// Logout clears the cookie; refreshing afterwards fails.
	res = c.do(t, http.MethodPost, api+"/auth/logout", nil)
	require.Equal(t, http.StatusNoContent, res.status, string(res.body))
	assert.Contains(t, res.header.Get("Set-Cookie"), "Max-Age=0")

	res = c.do(t, http.MethodPost, api+"/auth/refresh", nil)
	assert.Equal(t, http.StatusUnauthorized, res.status)

	// Log in again.
	res = c.do(t, http.MethodPost, api+"/auth/login", map[string]any{"email": "ana@example.com", "password": "correct horse battery"})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	assert.Contains(t, res.header.Get("Set-Cookie"), "tr_refresh=")
}

func TestAuthErrors(t *testing.T) {
	base, _, _ := startAPI(t)
	api := base + "/api/v1"
	c := newClient(t)

	res := c.do(t, http.MethodPost, api+"/auth/register", map[string]any{"email": "ana@example.com", "password": "correct horse battery"})
	require.Equal(t, http.StatusCreated, res.status)

	tests := []struct {
		name       string
		path       string
		body       any
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{"short password", "/auth/register", map[string]any{"email": "bo@example.com", "password": "short"}, 400, "VALIDATION_FAILED", "password"},
		{"not an email", "/auth/register", map[string]any{"email": "bo", "password": "long enough pw"}, 400, "VALIDATION_FAILED", "email"},
		{"unknown field", "/auth/register", map[string]any{"email": "bo@example.com", "password": "long enough pw", "role": "admin"}, 400, "VALIDATION_FAILED", "role"},
		{"email taken", "/auth/register", map[string]any{"email": "ANA@example.com", "password": "long enough pw"}, 409, "EMAIL_TAKEN", ""},
		{"wrong password", "/auth/login", map[string]any{"email": "ana@example.com", "password": "wrong"}, 401, "INVALID_CREDENTIALS", ""},
		{"unknown email", "/auth/login", map[string]any{"email": "nobody@example.com", "password": "wrong"}, 401, "INVALID_CREDENTIALS", ""},
		{"no cookie", "/auth/refresh", nil, 401, "UNAUTHENTICATED", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := newClient(t).do(t, http.MethodPost, api+tt.path, tt.body)
			assert.Equal(t, tt.wantStatus, res.status, string(res.body))
			assert.Equal(t, tt.wantCode, errorCode(t, res))
			if tt.wantField != "" {
				var body struct {
					Error struct {
						Details struct {
							Fields map[string]string `json:"fields"`
						} `json:"details"`
					} `json:"error"`
				}
				require.NoError(t, json.Unmarshal(res.body, &body))
				assert.Contains(t, body.Error.Details.Fields, tt.wantField)
			}
		})
	}

	t.Run("a failed refresh deletes the cookie", func(t *testing.T) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, api+"/auth/refresh", nil)
		require.NoError(t, err)
		req.AddCookie(&http.Cookie{Name: "tr_refresh", Value: "stolen-or-expired"})
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		assert.Contains(t, resp.Header.Get("Set-Cookie"), "Max-Age=0")
	})

	t.Run("locked after five failures", func(t *testing.T) {
		for range 5 {
			c.do(t, http.MethodPost, api+"/auth/login", map[string]any{"email": "ana@example.com", "password": "wrong"})
		}
		res := c.do(t, http.MethodPost, api+"/auth/login", map[string]any{"email": "ana@example.com", "password": "correct horse battery"})
		assert.Equal(t, http.StatusForbidden, res.status)
		assert.Equal(t, "ACCOUNT_LOCKED", errorCode(t, res))
		assert.NotEmpty(t, res.header.Get("Retry-After"))
	})
}

func TestAPI_RefusesToStartWithoutDatabase(t *testing.T) {
	cfg, err := config.LoadFrom(map[string]string{
		"APP_ENV":      "test",
		"HTTP_ADDR":    "127.0.0.1:0",
		"DATABASE_URL": "postgres://u:p@127.0.0.1:1/none?sslmode=disable&connect_timeout=2",
		"JWT_SECRET":   testJWTSecret,
	})
	require.NoError(t, err)

	started := false
	err = serve(context.Background(), cfg, logging.Discard(), func(net.Addr) { started = true })

	assert.ErrorContains(t, err, "connect to database")
	assert.False(t, started, "must not listen when the database is down")
}

// ---------- test client ----------

type client struct {
	http   *http.Client
	bearer string
}

// newClient returns a client with a cookie jar, like a browser.
func newClient(t *testing.T) *client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &client{http: &http.Client{Jar: jar}}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *client) do(t *testing.T, method, url string, body any) response {
	t.Helper()
	return c.doWithID(t, method, url, body, "")
}

// doWithID makes a request and returns the whole response, body already read
// and closed. Every response to an operation in the OpenAPI spec is checked
// against the spec, so these tests double as contract tests.
func (c *client) doWithID(t *testing.T, method, url string, body any, requestID string) response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if requestID != "" {
		req.Header.Set(httpx.HeaderRequestID, requestID)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	resp, err := c.http.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	doc, err := apigen.GetSpec()
	require.NoError(t, err)
	checked, err := oapi.ValidateResponse(context.Background(), doc, req, resp.StatusCode, resp.Header, respBody)
	require.NoError(t, err, "%s %s: response does not match backend/api/openapi.yaml", method, url)
	if strings.Contains(url, "/api/v1/") && resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		require.True(t, checked, "%s %s: an API response was not checked against the spec", method, url)
	}
	return response{status: resp.StatusCode, header: resp.Header, body: respBody}
}

func decodeSession(t *testing.T, res response) apigen.Session {
	t.Helper()
	var s apigen.Session
	require.NoError(t, json.Unmarshal(res.body, &s))
	return s
}

func errorCode(t *testing.T, res response) string {
	t.Helper()
	var b httpx.ErrorBody
	require.NoError(t, json.Unmarshal(res.body, &b), string(res.body))
	return b.Error.Code
}

func extractCookieValue(setCookie string) string {
	v, _, _ := strings.Cut(strings.TrimPrefix(setCookie, "tr_refresh="), ";")
	return v
}
