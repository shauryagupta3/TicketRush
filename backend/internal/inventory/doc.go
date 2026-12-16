// Package inventory is the only package allowed to change a seat's status.
//
// It places, releases and expires holds, marks seats sold, and returns seats to sale.
// So far (step 09) it has the read side: the seat status snapshot and the
// sold-out check; holds arrive in step 11.
//
// Owns tables: holds, user_event_counters; every update of event_seats.
// Reads events (status) to decide whether an event's seats are public.
//
// Spec: docs/spec.md sections 5.1, 5.2, 6.4, 7, 8.1-8.3 and 13.2.
package inventory
