package httpx

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// gzipLevel trades CPU for size. On our largest response, a 20,000-seat
// status snapshot in the middle of a sale (63 KB), level 1 (BestSpeed)
// gives 19.8 KB in 0.30 ms and the default level 6 gives 17.4 KB in
// 0.72 ms: 13% more bytes for less than half the CPU, on an endpoint that
// every buyer hits when a sale opens (docs/steps/09-publish-seatmap.md).
const gzipLevel = gzip.BestSpeed

// Gzip compresses response bodies for clients that accept gzip.
//
// A response is compressed when all of these hold:
//   - the request's Accept-Encoding allows gzip, and it is not a HEAD or an
//     upgrade (WebSocket) request;
//   - the status allows a body and is not 206 (byte ranges refer to the
//     uncompressed body);
//   - the handler did not set Content-Encoding itself (no double compression);
//   - the Content-Type is text or JSON (sniffed from the uncompressed bytes
//     when the handler did not set it);
//   - the body reaches minBytes, or the handler flushes: below that size
//     gzip's framing (about 20 bytes) and CPU are not worth it.
//
// The first minBytes are held back until that decision is made, so headers
// (Content-Encoding, Content-Length) can still be changed. Every response
// gets "Vary: Accept-Encoding", compressed or not, so a shared cache never
// serves a compressed copy to a client that cannot read it.
//
// A strong ETag on a compressed response is made weak (W/"..."): the
// compressed bytes differ from the uncompressed ones, and a strong validator
// promises identical bytes. If-None-Match uses weak comparison, so
// conditional requests keep working (see ETagMatch).
//
// gzip writers are pooled; each holds about 1 MB of compression state,
// which would otherwise be allocated per response. The wrapper's Unwrap lets
// http.ResponseController reach the connection (deadlines, Hijack); Flush
// flushes the compressor first.
func Gzip(minBytes int) Middleware {
	pool := &sync.Pool{New: func() any {
		gz, err := gzip.NewWriterLevel(io.Discard, gzipLevel)
		if err != nil {
			// Only possible with an invalid level, which is a constant.
			panic(err)
		}
		return gz
	}}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("Vary", "Accept-Encoding")
			if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" || !acceptsGzip(r.Header.Values("Accept-Encoding")) {
				next.ServeHTTP(w, r)
				return
			}
			gw := &gzipWriter{ResponseWriter: w, pool: pool, minBytes: minBytes}
			// Not deferred: after a panic (which Recover, further in, turns
			// into a response before it gets here) nothing more should be
			// written; the pooled writer is then simply not reused.
			next.ServeHTTP(gw, r)
			gw.finish()
		})
	}
}

// gzipWriter holds back the start of a response until it knows whether to
// compress it.
type gzipWriter struct {
	http.ResponseWriter
	pool     *sync.Pool
	minBytes int

	status  int          // final status from the handler; 0 until known
	buf     []byte       // body held back while undecided
	decided bool         // headers sent, compressing or passing through
	gz      *gzip.Writer // non-nil while compressing
}

func (w *gzipWriter) WriteHeader(status int) {
	switch {
	case w.decided:
		w.ResponseWriter.WriteHeader(status) // net/http reports the superfluous call
	case w.status != 0:
		// A second WriteHeader before any body: ignored, as net/http would.
	case status >= 100 && status < 200 && status != http.StatusSwitchingProtocols:
		// Informational (103 Early Hints): sent at once; the final status follows.
		w.ResponseWriter.WriteHeader(status)
	default:
		w.status = status
		if !w.mayCompress() {
			w.passThrough()
		}
	}
}

func (w *gzipWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	switch {
	case w.gz != nil:
		return w.gz.Write(b)
	case w.decided:
		return w.ResponseWriter.Write(b)
	}
	if len(w.buf) == 0 && len(b) >= w.minBytes {
		// The usual case: the whole body in one Write. No copy.
		if err := w.decide(b); err != nil {
			return 0, err
		}
		return w.Write(b)
	}
	if w.buf == nil {
		w.buf = make([]byte, 0, w.minBytes)
	}
	w.buf = append(w.buf, b...)
	if len(w.buf) >= w.minBytes {
		if err := w.decide(w.buf); err != nil {
			return 0, err
		}
		if err := w.writeHeldBack(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// Flush sends what is buffered so far. A response flushed before reaching
// minBytes is compressed anyway when it qualifies: a handler that flushes
// is streaming, and its total size is unknown.
func (w *gzipWriter) Flush() { _ = w.FlushError() }

// FlushError is Flush reporting failures; http.ResponseController uses it.
func (w *gzipWriter) FlushError() error {
	if !w.decided {
		if w.status == 0 {
			w.WriteHeader(http.StatusOK)
		}
		if !w.decided {
			if err := w.decide(w.buf); err != nil {
				return err
			}
			if err := w.writeHeldBack(); err != nil {
				return err
			}
		}
	}
	if w.gz != nil {
		if err := w.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *gzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// finish completes the response after the handler returned.
func (w *gzipWriter) finish() {
	if !w.decided {
		if w.status == 0 {
			return // the handler wrote nothing; net/http sends an empty 200
		}
		w.passThrough()
		_ = w.writeHeldBack() // a write error means the client left; nothing to do
		return
	}
	if w.gz != nil {
		_ = w.gz.Close() // as above
		w.gz.Reset(io.Discard)
		w.pool.Put(w.gz)
		w.gz = nil
	}
}

// mayCompress reports whether the status and the headers set so far allow
// compression. The body size and a missing Content-Type are checked later.
func (w *gzipWriter) mayCompress() bool {
	h := w.Header()
	if w.status < 200 || w.status == http.StatusNoContent || w.status == http.StatusNotModified ||
		w.status == http.StatusPartialContent || h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" {
		return false
	}
	if ct := h.Get("Content-Type"); ct != "" && !compressibleType(ct) {
		return false
	}
	if cl := h.Get("Content-Length"); cl != "" {
		if n, err := strconv.Atoi(cl); err == nil && n < w.minBytes {
			return false
		}
	}
	return true
}

// decide starts compressing or passes the response through. sample is the
// start of the body, for sniffing a missing Content-Type.
func (w *gzipWriter) decide(sample []byte) error {
	h := w.Header()
	if h.Get("Content-Type") == "" && len(sample) > 0 {
		// Sniff here, from the uncompressed bytes; net/http would
		// otherwise sniff the compressed ones.
		h.Set("Content-Type", http.DetectContentType(sample))
	}
	if !w.mayCompress() {
		w.passThrough()
		return nil
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	if etag := h.Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
		h.Set("ETag", "W/"+etag)
	}
	w.ResponseWriter.WriteHeader(w.status)
	w.decided = true
	gz, ok := w.pool.Get().(*gzip.Writer)
	if !ok {
		panic("httpx: gzip pool holds a foreign type")
	}
	gz.Reset(w.ResponseWriter)
	w.gz = gz
	return nil
}

func (w *gzipWriter) passThrough() {
	w.decided = true
	w.ResponseWriter.WriteHeader(w.status)
}

// writeHeldBack writes the buffered start of the body to wherever the
// response now goes.
func (w *gzipWriter) writeHeldBack() error {
	if len(w.buf) == 0 {
		return nil
	}
	buf := w.buf
	w.buf = nil
	var err error
	if w.gz != nil {
		_, err = w.gz.Write(buf)
	} else {
		_, err = w.ResponseWriter.Write(buf)
	}
	return err
}

// compressibleType reports whether a Content-Type is worth compressing:
// text and JSON (our API) and the other textual formats. Images, archives
// and fonts are already compressed.
func compressibleType(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch {
	case strings.HasPrefix(mt, "text/"),
		mt == "application/json", strings.HasSuffix(mt, "+json"),
		mt == "application/javascript", mt == "application/xml", strings.HasSuffix(mt, "+xml"),
		mt == "image/svg+xml":
		return true
	}
	return false
}

// acceptsGzip reports whether Accept-Encoding values allow gzip
// (RFC 9110 12.5.3): "gzip" or "*" with a quality above zero, and no
// explicit "gzip;q=0".
func acceptsGzip(values []string) bool {
	star := false
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
			coding = strings.ToLower(strings.TrimSpace(coding))
			if coding != "gzip" && coding != "*" {
				continue
			}
			ok := qualityAboveZero(params)
			if coding == "gzip" {
				return ok
			}
			star = ok
		}
	}
	return star
}

// qualityAboveZero parses the parameters of one Accept-Encoding element and
// reports whether its q value (default 1) is above zero.
func qualityAboveZero(params string) bool {
	for p := range strings.SplitSeq(params, ";") {
		name, value, found := strings.Cut(strings.TrimSpace(p), "=")
		if !found || !strings.EqualFold(strings.TrimSpace(name), "q") {
			continue
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return err == nil && q > 0
	}
	return true
}
