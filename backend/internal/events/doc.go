// Package events manages the event lifecycle (draft, published, cancelled), price tiers and publishing.
//
// Publishing inserts the event's seats; after that, only package inventory changes them.
//
// Owns tables: events, price_tiers, event_section_tiers; inserts event_seats.
//
// Reads, never writes: venues and venue_sections (venue name and city in
// listings, section names, which sections belong to a venue). This is a
// documented read-only exception to the module boundary, see
// docs/modules/events.md.
//
// Spec: docs/spec.md sections 5.5, 6.3 and 8.10.
package events
