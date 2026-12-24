package sql

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/material"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

func TestSuppliers(t *testing.T) {
	tr := newTestRepo(t)

	s := tr.supplier()
	assert.True(t, ids.Valid(s.ID))
	assert.Equal(t, []string{"leather"}, s.Tags)

	upd := *s
	upd.Location = "Cairo"
	upd.Tags = []string{"thread", "dye"}
	got, err := tr.UpdateSupplierByID(tr.ctx, s.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, "Cairo", got.Location)
	assert.Equal(t, []string{"thread", "dye"}, got.Tags)
	assert.Equal(t, s.CreatedAt, got.CreatedAt)

	_, err = tr.CreateSupplier(tr.ctx, &upd)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	_, err = tr.GetSupplierByID(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.UpdateSupplierByID(tr.ctx, "x", &upd)
	assert.ErrorIs(t, err, errs.ErrInvalidID)

	all, err := tr.GetSuppliers(tr.ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestMaterials(t *testing.T) {
	tr := newTestRepo(t)
	s := tr.supplier()

	m := tr.material(s.ID)
	assert.Nil(t, m.Supplier)
	assert.Equal(t, s.ID, m.SupplierID)

	// Supplier population (never worked on Mongo).
	got, err := tr.GetMaterialByID(tr.ctx, m.ID, material.WithPopulatedSupplier)
	require.NoError(t, err)
	require.NotNil(t, got.Supplier)
	assert.Equal(t, s.Name, got.Supplier.Name)

	tr.material(s.ID)
	all, err := tr.GetMaterials(tr.ctx, material.WithPopulatedSupplier)
	require.NoError(t, err)
	require.Len(t, all, 2)
	for _, m := range all {
		require.NotNil(t, m.Supplier)
		assert.Equal(t, s.ID, m.Supplier.ID)
	}

	upd := *got
	upd.PricePerUnit = 20
	upd.LastPriceUpdate = time.Now()
	upd.Tags = []string{"veg-tan"}
	updated, err := tr.UpdateMaterialByID(tr.ctx, m.ID, &upd, material.WithPopulatedSupplier)
	require.NoError(t, err)
	assert.Equal(t, 20.0, updated.PricePerUnit)
	assert.Equal(t, sqldb.Norm(upd.LastPriceUpdate), updated.LastPriceUpdate)
	assert.Equal(t, []string{"veg-tan"}, updated.Tags)
	assert.NotNil(t, updated.Supplier)

	_, err = tr.CreateMaterial(tr.ctx, &material.Material{Name: "Orphan", Unit: material.UnitM, SupplierID: ids.New()})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown supplier")
	_, err = tr.CreateMaterial(tr.ctx, &material.Material{Name: "Bad", Unit: material.UnitM, SupplierID: "nope"})
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.CreateMaterial(tr.ctx, &material.Material{Name: m.Name, Unit: material.UnitM, SupplierID: s.ID})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	_, err = tr.UpdateMaterialByID(tr.ctx, ids.New(), &upd)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}
