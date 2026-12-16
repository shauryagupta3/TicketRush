// Package venues imports venue layouts (sections, rows and seats with drawing
// coordinates) and serves them. A layout is immutable after import; venues
// are a shared catalogue that any organizer may build events on.
//
// Owns tables: venues, venue_sections, venue_seats.
//
// Spec: docs/spec.md sections 6.2 and 16.2; module guide docs/modules/venues.md.
package venues
