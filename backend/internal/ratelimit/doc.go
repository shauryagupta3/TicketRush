// Package ratelimit implements the token-bucket rate limiter as an atomic Redis Lua script and HTTP middleware.
//
// Owns Redis keys: rl:{scope}:{id}.
//
// Spec: docs/spec.md section 12.
package ratelimit
