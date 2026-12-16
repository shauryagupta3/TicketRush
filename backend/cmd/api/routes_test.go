package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

func TestParameterError(t *testing.T) {
	cause := errors.New("parse failed")
	pathReq := httptest.NewRequest(http.MethodGet, "/api/v1/venues/x/layout", nil)
	pathReq.SetPathValue("venueId", "x")
	cookieReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	cookieReq.AddCookie(&http.Cookie{Name: "tr_refresh", Value: "bad"})
	queryReq := httptest.NewRequest(http.MethodGet, "/api/v1/events?limit=x", nil)

	tests := []struct {
		name   string
		req    *http.Request
		err    error
		fields map[string]string
	}{
		{"path", pathReq, &apigen.InvalidParamFormatError{ParamName: "venueId", Err: cause}, map[string]string{"path.venueId": "has an invalid format"}},
		{"cookie", cookieReq, &apigen.InvalidParamFormatError{ParamName: "tr_refresh", Err: cause}, map[string]string{"cookie.tr_refresh": "has an invalid format"}},
		{"query", queryReq, &apigen.UnmarshalingParamError{ParamName: "limit", Err: cause}, map[string]string{"query.limit": "has an invalid format"}},
		{"required", queryReq, &apigen.RequiredParamError{ParamName: "q"}, map[string]string{"query.q": "is required"}},
		{"repeated", queryReq, &apigen.TooManyValuesForParamError{ParamName: "limit", Count: 2}, map[string]string{"query.limit": "must be given once"}},
		{"header", queryReq, &apigen.RequiredHeaderError{ParamName: "Idempotency-Key", Err: cause}, map[string]string{"header.Idempotency-Key": "is required"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parameterError(tt.req, tt.err)
			ae, ok := apperr.As(err)
			if assert.True(t, ok) {
				assert.Equal(t, "VALIDATION_FAILED", ae.Code)
				assert.Equal(t, map[string]any{"fields": tt.fields}, ae.Details)
			}
			assert.ErrorIs(t, err, tt.err, "the original error is kept for the log")
		})
	}

	other := errors.New("something else")
	assert.Equal(t, other, parameterError(queryReq, other), "unknown errors pass through")
}
