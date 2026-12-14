// Package events manages the event lifecycle (draft, published, cancelled), price tiers and publishing.
//
// Publishing inserts the event's seats; after that, only package inventory changes them.
//
// Owns tables: events, price_tiers, event_section_tiers; inserts event_seats.
//
// Spec: docs/spec.md sections 5.5, 6.3 and 8.10.
package events
