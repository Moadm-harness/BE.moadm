package mail

import "context"

// Message is one outgoing mail.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender sends mail.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}
