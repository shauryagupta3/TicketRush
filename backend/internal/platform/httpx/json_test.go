package httpx_test

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

type holdRequest struct {
	Seats []int  `json:"seats"`
	Note  string `json:"note"`
}

func decode(contentType, body string, maxBytes int64) (holdRequest, error) {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	var dst holdRequest
	err := httpx.DecodeJSON(httptest.NewRecorder(), req, maxBytes, &dst)
	return dst, err
}

func TestDecodeJSON_Valid(t *testing.T) {
	got, err := decode("application/json; charset=utf-8", `{"seats":[1,2],"note":"hi"}`, 1024)

	require.NoError(t, err)
	assert.Equal(t, holdRequest{Seats: []int{1, 2}, Note: "hi"}, got)
}

func TestDecodeJSON_Rejections(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		maxBytes    int64
		wantCode    string
		wantDetails map[string]any
		wantMessage string
	}{
		{name: "missing content type", body: `{}`, maxBytes: 1024, wantCode: "UNSUPPORTED_MEDIA_TYPE"},
		{name: "form content type", contentType: "application/x-www-form-urlencoded", body: `{}`, maxBytes: 1024, wantCode: "UNSUPPORTED_MEDIA_TYPE"},
		{name: "empty body", contentType: "application/json", body: ``, maxBytes: 1024, wantCode: "VALIDATION_FAILED", wantMessage: "The request body is empty."},
		{name: "syntax error", contentType: "application/json", body: `{"seats":}`, maxBytes: 1024, wantCode: "VALIDATION_FAILED"},
		{name: "truncated", contentType: "application/json", body: `{"seats":[1,`, maxBytes: 1024, wantCode: "VALIDATION_FAILED"},
		{
			name: "wrong type", contentType: "application/json", body: `{"seats":"A1"}`, maxBytes: 1024,
			wantCode: "VALIDATION_FAILED", wantDetails: map[string]any{"fields": map[string]string{"seats": "must be an array"}},
		},
		{
			name: "unknown field", contentType: "application/json", body: `{"seatz":[1]}`, maxBytes: 1024,
			wantCode: "VALIDATION_FAILED", wantDetails: map[string]any{"fields": map[string]string{"seatz": "is not a known field"}},
		},
		{name: "two values", contentType: "application/json", body: `{"seats":[1]}{"seats":[2]}`, maxBytes: 1024, wantCode: "VALIDATION_FAILED"},
		{name: "too large", contentType: "application/json", body: `{"note":"` + strings.Repeat("x", 100) + `"}`, maxBytes: 50, wantCode: "REQUEST_TOO_LARGE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decode(tt.contentType, tt.body, tt.maxBytes)

			ae, ok := apperr.As(err)
			require.True(t, ok, "want *apperr.Error, got %v", err)
			assert.Equal(t, tt.wantCode, ae.Code)
			if tt.wantDetails != nil {
				assert.Equal(t, tt.wantDetails, ae.Details)
			}
			if tt.wantMessage != "" {
				assert.Equal(t, tt.wantMessage, ae.Message)
			}
		})
	}
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()

	err := httpx.WriteJSON(rec, http.StatusCreated, map[string]int{"n": 1})

	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"n":1}`, rec.Body.String())
}

func TestWriteJSON_EncodingFailureWritesNothing(t *testing.T) {
	rec := httptest.NewRecorder()

	err := httpx.WriteJSON(rec, http.StatusOK, map[string]float64{"bad": math.Inf(1)})

	require.Error(t, err)
	assert.Empty(t, rec.Body.String())
	assert.Empty(t, rec.Header().Get("Content-Type"))
}
