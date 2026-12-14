package httpx

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// Recover turns a panic in a handler into a logged error and a 500 INTERNAL
// response, instead of a dropped connection.
//
// http.ErrAbortHandler is re-panicked: it is the standard way for a handler to
// abort a response on purpose, and net/http handles it silently.
func Recover(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw := &trackingWriter{ResponseWriter: w}
			defer recoverPanic(tw, r, logger)
			next.ServeHTTP(tw, r)
		})
	}
}

// recoverPanic must be called directly by defer: recover only stops a panic
// when called from the deferred function itself.
func recoverPanic(tw *trackingWriter, r *http.Request, logger *slog.Logger) {
	v := recover()
	if v == nil {
		return
	}
	if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(v)
	}
	logger.ErrorContext(r.Context(), "panic in handler",
		slog.String("panic", fmt.Sprint(v)),
		slog.String("stack", string(debug.Stack())))
	if tw.wroteHeader {
		// Part of the response is already on its way; the status cannot
		// change. The client sees a truncated response.
		return
	}
	WriteError(tw, r, logger, apperr.ErrInternal)
}
