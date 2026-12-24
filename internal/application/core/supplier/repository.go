package supplier

import "context"

type SupplierRepository interface {
	GetSuppliers(ctx context.Context) ([]Supplier, error)
	GetSupplierByID(ctx context.Context, id string) (*Supplier, error)
	CreateSupplier(ctx context.Context, supplier *Supplier) (*Supplier, error)
	UpdateSupplierByID(ctx context.Context, id string, supplier *Supplier) (*Supplier, error)
}
