package counter

import "context"

type CounterRepository interface {
	AddOneToProduct(ctx context.Context, category string) (uint8, error)
	AddOneToOrder(ctx context.Context) (uint, error)
}
