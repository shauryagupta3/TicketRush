// Package httpx holds the HTTP plumbing shared by every module: middleware,
// the router wrapper around the standard library ServeMux, JSON reading and
// writing, the API error format, health checks and graceful shutdown.
//
// A request passes through the layers in this order (outermost first):
//
//	RequestID → AccessLog → Gzip → Recover → Router → route middleware → handler
//
// See docs/modules/platform.md for the full picture.
package httpx
