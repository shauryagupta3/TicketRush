// Package realtime serves the WebSocket endpoint and fans seat changes and personal notifications out through Redis pub/sub.
//
// Owns Redis channels: ch:event:{event}:seats, ch:user:{user}.
//
// Spec: docs/spec.md section 13.
package realtime
