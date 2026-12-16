package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// Shared helpers for API tests of every module. Module tests live in their
// own files (venues_test.go, events_test.go, ...) and use these instead of
// editing main_test.go.

// testPassword is long enough for the registration rules.
const testPassword = "correct horse battery"

// loggedInClient registers a user through the API, gives it role (customer,
// organizer or admin) directly in the database (registration only creates
// customers), logs it in, and returns a client that sends its access token.
func loggedInClient(t *testing.T, base, dbURL, email, role string) *client {
	t.Helper()
	c := newClient(t)
	res := c.do(t, http.MethodPost, base+"/api/v1/auth/register", map[string]any{"email": email, "password": testPassword})
	require.Equal(t, http.StatusCreated, res.status, string(res.body))

	if role != "customer" {
		execSQL(t, dbURL, "UPDATE users SET role = $1 WHERE email = $2", role, email)
	}

	res = c.do(t, http.MethodPost, base+"/api/v1/auth/login", map[string]any{"email": email, "password": testPassword})
	require.Equal(t, http.StatusOK, res.status, string(res.body))
	var s apigen.Session
	require.NoError(t, json.Unmarshal(res.body, &s))
	c.bearer = s.AccessToken
	return c
}

func TestLoggedInClient_HasTheRequestedRole(t *testing.T) {
	base, _, _, dbURL := startAPIWithDB(t)

	c := loggedInClient(t, base, dbURL, "org@example.com", "organizer")
	res := c.do(t, http.MethodGet, base+"/api/v1/me", nil)

	require.Equal(t, http.StatusOK, res.status, string(res.body))
	var me apigen.User
	require.NoError(t, json.Unmarshal(res.body, &me))
	require.Equal(t, apigen.Organizer, me.Role)
}

// execSQL runs one statement against the test database, for arranging data
// that has no API yet.
func execSQL(t *testing.T, dbURL, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql, args...)
	require.NoError(t, err)
}

// errorFields checks that res is a VALIDATION_FAILED error and returns its
// error.details.fields.
func errorFields(t *testing.T, res response) map[string]string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Fields map[string]string `json:"fields"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.body, &body), string(res.body))
	require.Equal(t, "VALIDATION_FAILED", body.Error.Code)
	return body.Error.Details.Fields
}
