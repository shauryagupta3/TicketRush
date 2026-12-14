// Package waitingroom runs the lobby and queue for high-demand sales, the admitter and admission tokens.
//
// Owns Redis keys: wr:{event}:*.
//
// Spec: docs/spec.md section 11.
package waitingroom
