package interfaces

import "context"

// Message is an email to send.
type Message struct {
	To      []string
	Subject string
	// HTML is the rich body; Text is the plain-text alternative.
	HTML string
	Text string
}

// Notifier delivers messages (e.g. over SMTP).
type Notifier interface {
	Notify(ctx context.Context, m Message) error
}
