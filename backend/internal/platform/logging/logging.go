// Package logging builds the structured logger and carries per-request
// attributes (request_id, later user_id, hold_id, ...) in the context.
//
// Code logs through an injected *slog.Logger using the ...Context methods
// (logger.InfoContext(ctx, ...)). Attributes stored in the context with With
// are added to every such record automatically, so a request's ID appears on
// every line it produces without passing it around by hand.
package logging

import (
	"context"
	"io"
	"log/slog"
)

// Attribute keys used across the code base, so logs can be searched reliably.
const (
	KeyRequestID = "request_id"
	KeyUserID    = "user_id"
	KeyError     = "error"
)

// New returns a logger writing to w. format is "json" or "text"; anything
// other than "text" produces JSON.
func New(w io.Writer, level slog.Leveler, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if format == "text" {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	return slog.New(ContextHandler{Handler: h})
}

type attrsKey struct{}

// With returns a copy of ctx whose log records will also carry attrs.
func With(ctx context.Context, attrs ...slog.Attr) context.Context {
	existing := attrsFrom(ctx)
	merged := make([]slog.Attr, 0, len(existing)+len(attrs))
	merged = append(merged, existing...)
	merged = append(merged, attrs...)
	return context.WithValue(ctx, attrsKey{}, merged)
}

func attrsFrom(ctx context.Context) []slog.Attr {
	attrs, _ := ctx.Value(attrsKey{}).([]slog.Attr)
	return attrs
}

// ContextHandler wraps a slog.Handler and adds the attributes stored in the
// record's context by With.
type ContextHandler struct {
	slog.Handler
}

// Handle adds the context attributes, then passes the record on.
func (h ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if attrs := attrsFrom(ctx); len(attrs) > 0 {
		r = r.Clone()
		r.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs keeps the wrapper when attributes are added with logger.With.
func (h ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return ContextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

// WithGroup keeps the wrapper when a group is opened with logger.WithGroup.
func (h ContextHandler) WithGroup(name string) slog.Handler {
	return ContextHandler{Handler: h.Handler.WithGroup(name)}
}

// Discard returns a logger that drops everything; for tests.
func Discard() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
