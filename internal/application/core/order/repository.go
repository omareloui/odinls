package order

import "context"

type OrderRepository interface {
	// GetOrders lists orders, newest first, filtered by the opts' filters.
	GetOrders(ctx context.Context, opts ...RetrieveOptsFunc) ([]Order, error)
	GetOrderByID(ctx context.Context, id string, opts ...RetrieveOptsFunc) (*Order, error)
	GetOrderByRef(ctx context.Context, ref string, opts ...RetrieveOptsFunc) (*Order, error)
	// GetOrderByCheckoutToken finds the client's order placed with token.
	GetOrderByCheckoutToken(ctx context.Context, clientID, token string) (*Order, error)
	// GetOrdersByClientID lists the client's orders, newest first.
	GetOrdersByClientID(ctx context.Context, clientID string) ([]Order, error)
	// GetOrdersByCraftsmanID lists orders with items assigned to the
	// craftsman, newest first.
	GetOrdersByCraftsmanID(ctx context.Context, craftsmanID string) ([]Order, error)
	CreateOrder(ctx context.Context, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
	UpdateOrderByID(ctx context.Context, id string, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
}
