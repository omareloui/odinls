package supplier

import "context"

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

type SupplierService interface {
	GetSuppliers(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Supplier, error)
	GetSupplierByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*Supplier, error)
	CreateSupplier(ctx context.Context, claims *jwtadapter.AccessClaims, supplier *Supplier) (*Supplier, error)
	UpdateSupplierByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, supplier *Supplier) (*Supplier, error)
}
