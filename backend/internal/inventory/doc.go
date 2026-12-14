// Package inventory is the only package allowed to change a seat's status.
//
// It places, releases and expires holds, marks seats sold, and returns seats to sale.
//
// Owns tables: holds, user_event_counters; every update of event_seats.
//
// Spec: docs/spec.md sections 5.1, 5.2, 6.4, 7 and 8.1-8.3.
package inventory
