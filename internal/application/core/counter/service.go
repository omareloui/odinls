package counter

import "context"

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

type CounterService interface {
	AddOneToProduct(ctx context.Context, claims *jwtadapter.AccessClaims, category string) (uint8, error)
	AddOneToOrder(ctx context.Context, claims *jwtadapter.AccessClaims) (uint, error)
	// NextOrderNumber is AddOneToOrder without authorization, for orders
	// customers place themselves (system-level: the order service checks
	// who's placing the order).
	NextOrderNumber(ctx context.Context) (uint, error)
}
