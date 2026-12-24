package mongo

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/supplier"
)

func (r *repository) GetSuppliers(ctx context.Context) ([]supplier.Supplier, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetAll[supplier.Supplier](ctx, r.suppliersColl)
}

func (r *repository) GetSupplierByID(ctx context.Context, id string) (*supplier.Supplier, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetByID[supplier.Supplier](ctx, r.suppliersColl, id)
}

func (r *repository) CreateSupplier(ctx context.Context, sup *supplier.Supplier) (*supplier.Supplier, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return InsertStruct(ctx, r.suppliersColl, sup)
}

func (r *repository) UpdateSupplierByID(ctx context.Context, id string, sup *supplier.Supplier) (*supplier.Supplier, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return UpdateStructByID(ctx, r.suppliersColl, id, sup)
}
