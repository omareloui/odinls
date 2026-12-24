package order

type OrderRepository interface {
	// GetOrders lists orders, newest first, filtered by the opts' filters.
	GetOrders(opts ...RetrieveOptsFunc) ([]Order, error)
	GetOrderByID(id string, opts ...RetrieveOptsFunc) (*Order, error)
	GetOrderByRef(ref string, opts ...RetrieveOptsFunc) (*Order, error)
	// GetOrderByCheckoutToken finds the client's order placed with token.
	GetOrderByCheckoutToken(clientID, token string) (*Order, error)
	// GetOrdersByClientID lists the client's orders, newest first.
	GetOrdersByClientID(clientID string) ([]Order, error)
	// GetOrdersByCraftsmanID lists orders with items assigned to the
	// craftsman, newest first.
	GetOrdersByCraftsmanID(craftsmanID string) ([]Order, error)
	CreateOrder(ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
	UpdateOrderByID(id string, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
}
