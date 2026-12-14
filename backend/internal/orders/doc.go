// Package orders turns an active hold into an order, runs checkout and customer cancellation, and owns the order state machine.
//
// Owns tables: orders, order_items.
//
// Spec: docs/spec.md sections 5.3, 6.5, 8.4 and 8.8.
package orders
