package payment

type PaymentRepository interface {
	// CreatePayment inserts p. A ProviderRef another payment of the same
	// provider has is errs.ErrDocumentAlreadyExists.
	CreatePayment(p *Payment) (*Payment, error)
	GetPaymentByID(id string) (*Payment, error)
	// GetPaymentsByOrderID lists the order's payments, newest first.
	GetPaymentsByOrderID(orderID string) ([]Payment, error)
	// UpdatePayment saves p (errs.ErrDocumentAlreadyExists like
	// CreatePayment).
	UpdatePayment(p *Payment) (*Payment, error)
}
