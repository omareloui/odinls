package mongo

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/material"
)

func (r *repository) GetMaterials(ctx context.Context, options ...material.RetrieveOptsFunc) ([]material.Material, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	mats, err := GetAll[material.Material](ctx, r.materialsColl)
	if err != nil {
		return nil, err
	}

	opts := material.ParseRetrieveOpts(options...)
	r.populateMaterials(ctx, mats, opts)

	return mats, nil
}

func (r *repository) GetMaterialByID(ctx context.Context, id string, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	m, err := GetByID[material.Material](ctx, r.materialsColl, id)
	if err != nil {
		return nil, err
	}

	opts := material.ParseRetrieveOpts(options...)
	r.populateMaterial(ctx, m, opts)

	return m, nil
}

func (r *repository) CreateMaterial(ctx context.Context, mat *material.Material, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	m, err := InsertStruct(ctx, r.materialsColl, mat)
	if err != nil {
		return nil, err
	}

	opts := material.ParseRetrieveOpts(options...)
	r.populateMaterial(ctx, mat, opts)

	return m, err
}

func (r *repository) UpdateMaterialByID(ctx context.Context, id string, mat *material.Material, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	m, err := UpdateStructByID(ctx, r.materialsColl, id, mat)
	if err != nil {
		return nil, err
	}

	opts := material.ParseRetrieveOpts(options...)
	r.populateMaterial(ctx, mat, opts)

	return m, nil
}

func (r *repository) populateMaterials(ctx context.Context, mats []material.Material, opts *material.RetrieveOpts) {
	for _, material := range mats {
		r.populateMaterial(ctx, &material, opts)
	}
}

func (r *repository) populateMaterial(ctx context.Context, mat *material.Material, opts *material.RetrieveOpts) {
	if opts.PopulateSupplier {
		sup, err := r.GetSupplierByID(ctx, mat.SupplierID)
		if err == nil {
			mat.Supplier = sup
		}
	}
}
