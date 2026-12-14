// Package payments talks to the payment gateway: intents, webhooks, confirmation, refunds and reconciliation.
//
// Owns tables: payment_attempts, payments, webhook_events.
//
// Spec: docs/spec.md sections 5.4, 6.6, 8.5-8.7 and 10.
package payments
