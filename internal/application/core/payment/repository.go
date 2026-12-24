package payment

import "context"

type PaymentRepository interface {
	// CreatePayment inserts p. A ProviderRef another payment of the same
	// provider has is errs.ErrDocumentAlreadyExists.
	CreatePayment(ctx context.Context, p *Payment) (*Payment, error)
	GetPaymentByID(ctx context.Context, id string) (*Payment, error)
	// GetPaymentsByOrderID lists the order's payments, newest first.
	GetPaymentsByOrderID(ctx context.Context, orderID string) ([]Payment, error)
	// UpdatePayment saves p (errs.ErrDocumentAlreadyExists like
	// CreatePayment).
	UpdatePayment(ctx context.Context, p *Payment) (*Payment, error)
}
