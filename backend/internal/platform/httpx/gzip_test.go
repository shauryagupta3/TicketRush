package httpx_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
)

const testMinBytes = 256

// largeJSON is a body above testMinBytes.
var largeJSON = `{"status":"` + strings.Repeat("A", 2000) + `"}`

// serveGzip runs h behind Gzip(testMinBytes) for one request.
func serveGzip(t *testing.T, h http.Handler, method, acceptEncoding string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/", nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	rec := httptest.NewRecorder()
	httpx.Gzip(testMinBytes)(h).ServeHTTP(rec, req)
	return rec
}

func jsonHandler(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	require.NoError(t, err)
	out, err := io.ReadAll(zr)
	require.NoError(t, err)
	return string(out)
}

func TestGzip_CompressesLargeJSONForClientsThatAcceptIt(t *testing.T) {
	rec := serveGzip(t, jsonHandler(http.StatusOK, largeJSON), http.MethodGet, "gzip, deflate, br")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, "Accept-Encoding", rec.Header().Get("Vary"))
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Empty(t, rec.Header().Get("Content-Length"))
	assert.Less(t, rec.Body.Len(), len(largeJSON)/10)
	assert.Equal(t, largeJSON, gunzip(t, rec.Body.Bytes()))
}

func TestGzip_LeavesResponsesUncompressed(t *testing.T) {
	tests := []struct {
		name           string
		handler        http.Handler
		method         string
		acceptEncoding string
		wantStatus     int
		wantBody       string
	}{
		{"client does not accept gzip", jsonHandler(200, largeJSON), http.MethodGet, "", 200, largeJSON},
		{"client accepts other codings only", jsonHandler(200, largeJSON), http.MethodGet, "br, deflate", 200, largeJSON},
		{"client refuses gzip explicitly", jsonHandler(200, largeJSON), http.MethodGet, "gzip;q=0, *", 200, largeJSON},
		{"small body", jsonHandler(200, `{"ok":true}`), http.MethodGet, "gzip", 200, `{"ok":true}`},
		{"HEAD request", jsonHandler(200, largeJSON), http.MethodHead, "gzip", 200, largeJSON},
		{"no body allowed (304)", jsonHandler(http.StatusNotModified, ""), http.MethodGet, "gzip", 304, ""},
		{"no body allowed (204)", jsonHandler(http.StatusNoContent, ""), http.MethodGet, "gzip", 204, ""},
		{"already compressed content type", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, largeJSON)
		}), http.MethodGet, "gzip", 200, largeJSON},
		{"handler set its own encoding", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "br")
			_, _ = io.WriteString(w, largeJSON)
		}), http.MethodGet, "gzip", 200, largeJSON},
		{"partial content", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, largeJSON)
		}), http.MethodGet, "gzip", 206, largeJSON},
		{"declared small Content-Length", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "11")
			_, _ = io.WriteString(w, "hello world")
		}), http.MethodGet, "gzip", 200, "hello world"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveGzip(t, tt.handler, tt.method, tt.acceptEncoding)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.NotEqual(t, "gzip", rec.Header().Get("Content-Encoding"))
			assert.Equal(t, "Accept-Encoding", rec.Header().Get("Vary"), "caches must know the response depends on Accept-Encoding")
			assert.Equal(t, tt.wantBody, rec.Body.String())
		})
	}
}

func TestGzip_AcceptEncodingVariants(t *testing.T) {
	tests := map[string]bool{
		"gzip":                 true,
		"GZIP":                 true,
		"deflate, gzip;q=0.5":  true,
		"*":                    true,
		"br;q=1, *;q=0.1":      true,
		"gzip;q=0":             false,
		"gzip; q=0.0, br":      false,
		"*;q=0":                false,
		"identity":             false,
		"x-gzip-ish, compress": false,
	}
	for header, want := range tests {
		t.Run(header, func(t *testing.T) {
			rec := serveGzip(t, jsonHandler(200, largeJSON), http.MethodGet, header)
			assert.Equal(t, want, rec.Header().Get("Content-Encoding") == "gzip")
		})
	}
}

func TestGzip_KeepsErrorStatusesAndCompressesLargeErrors(t *testing.T) {
	logger, _ := newLogger()
	fields := map[string]string{}
	for i := range 100 {
		fields["field_"+strings.Repeat("x", i%10)+string(rune('a'+i%26))] = "is required"
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, logger, apperr.FieldErrors(fields))
	})

	rec := serveGzip(t, h, http.MethodPost, "gzip")

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Contains(t, gunzip(t, rec.Body.Bytes()), `"VALIDATION_FAILED"`)

	small := serveGzip(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, logger, apperr.ErrNotFound)
	}), http.MethodGet, "gzip")
	assert.Equal(t, http.StatusNotFound, small.Code)
	assert.Empty(t, small.Header().Get("Content-Encoding"))
	assert.Equal(t, "NOT_FOUND", decodeError(t, small).Code)
}

func TestGzip_ManySmallWritesAddUp(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		for range 100 {
			_, _ = io.WriteString(w, "0123456789")
		}
	})

	rec := serveGzip(t, h, http.MethodGet, "gzip")

	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, strings.Repeat("0123456789", 100), gunzip(t, rec.Body.Bytes()))
}

func TestGzip_SniffsContentTypeFromUncompressedBytes(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("plain text ", 100))
	})

	rec := serveGzip(t, h, http.MethodGet, "gzip")

	assert.Equal(t, "text/plain; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
}

func TestGzip_WeakensStrongETagOnlyWhenCompressing(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"abc"`)
		_, _ = io.WriteString(w, largeJSON)
	})

	assert.Equal(t, `W/"abc"`, serveGzip(t, h, http.MethodGet, "gzip").Header().Get("ETag"))
	assert.Equal(t, `"abc"`, serveGzip(t, h, http.MethodGet, "").Header().Get("ETag"))
}

func TestGzip_FlushStartsCompressionEarly(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "first chunk")
		require.NoError(t, http.NewResponseController(w).Flush())
		_, _ = io.WriteString(w, " second chunk")
	})

	rec := serveGzip(t, h, http.MethodGet, "gzip")

	assert.True(t, rec.Flushed)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	assert.Equal(t, "first chunk second chunk", gunzip(t, rec.Body.Bytes()))
}

func TestGzip_PooledWritersAreResetBetweenResponses(t *testing.T) {
	mw := httpx.Gzip(testMinBytes)
	for i := range 5 {
		body := `{"n":` + strings.Repeat(string(rune('0'+i)), 1000) + `}`
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		mw(jsonHandler(200, body)).ServeHTTP(rec, req)
		assert.Equal(t, body, gunzip(t, rec.Body.Bytes()))
	}
}

// Over a real connection: Go's client decompresses transparently, and
// http.ResponseController still reaches the connection through Unwrap.
func TestGzip_RealServerAndResponseController(t *testing.T) {
	deadlineErr := make(chan error, 1)
	srv := httptest.NewServer(httpx.Gzip(testMinBytes)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		deadlineErr <- http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, largeJSON)
	})))
	defer srv.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	require.NoError(t, <-deadlineErr)
	assert.True(t, resp.Uncompressed, "the transport asked for gzip and decompressed it")
	assert.Equal(t, largeJSON, string(body))
}

func TestGzip_EmptyHandlerWritesNothing(t *testing.T) {
	rec := serveGzip(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), http.MethodGet, "gzip")

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("Content-Encoding"))
	assert.Zero(t, rec.Body.Len())
}

func TestETagMatch(t *testing.T) {
	tests := []struct {
		ifNoneMatch, etag string
		want              bool
	}{
		{`"abc"`, `"abc"`, true},
		{`W/"abc"`, `"abc"`, true},
		{`"abc"`, `W/"abc"`, true},
		{`"x", "abc"`, `"abc"`, true},
		{`*`, `"abc"`, true},
		{`"abd"`, `"abc"`, false},
		{``, `"abc"`, false},
		{`"abc"`, ``, false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, httpx.ETagMatch(tt.ifNoneMatch, tt.etag), "If-None-Match %s vs %s", tt.ifNoneMatch, tt.etag)
	}
}
