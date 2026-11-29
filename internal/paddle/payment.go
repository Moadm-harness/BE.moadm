package paddle

// Payment is the marketplace payment provider: Client opens transactions and WebhookVerifier checks webhooks.
type Payment struct {
	*Client
	*WebhookVerifier
}
