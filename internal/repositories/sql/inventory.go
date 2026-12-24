package sql

import (
	"context"
	stdsql "database/sql"

	"github.com/omareloui/odinls/internal/application/core/material"
	"github.com/omareloui/odinls/internal/application/core/supplier"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

// Suppliers -----------------------------------------------------------------

type supplierRow struct {
	ID        string               `db:"id"`
	Name      string               `db:"name"`
	Location  string               `db:"location"`
	Tags      sqldb.JSON[[]string] `db:"tags"`
	CreatedAt sqldb.Time           `db:"created_at"`
	UpdatedAt sqldb.Time           `db:"updated_at"`
}

func supplierFromDomain(s *supplier.Supplier) supplierRow {
	return supplierRow{
		ID:        s.ID,
		Name:      s.Name,
		Location:  s.Location,
		Tags:      sqldb.NewJSON(s.Tags),
		CreatedAt: sqldb.T(s.CreatedAt),
	}
}

func (row *supplierRow) toDomain() supplier.Supplier {
	return supplier.Supplier{
		ID:        row.ID,
		Name:      row.Name,
		Location:  row.Location,
		Tags:      row.Tags.V,
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}

func (r *repo) findSuppliers(ctx context.Context, q string, args ...any) ([]supplier.Supplier, error) {
	rows, err := selectIn[supplierRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]supplier.Supplier, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

func (r *repo) GetSuppliers(ctx context.Context) ([]supplier.Supplier, error) {
	return r.findSuppliers(ctx, `SELECT * FROM suppliers ORDER BY created_at, id`)
}

func (r *repo) GetSupplierByID(ctx context.Context, id string) (*supplier.Supplier, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findSuppliers(ctx, `SELECT * FROM suppliers WHERE id = ?`, id))
}

func (r *repo) CreateSupplier(ctx context.Context, sup *supplier.Supplier) (*supplier.Supplier, error) {
	row := supplierFromDomain(sup)
	row.ID = ""
	if err := sqldb.Insert(ctx, r.db, "suppliers", &row); err != nil {
		return nil, err
	}
	return r.GetSupplierByID(ctx, row.ID)
}

func (r *repo) UpdateSupplierByID(ctx context.Context, id string, sup *supplier.Supplier) (*supplier.Supplier, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	row := supplierFromDomain(sup)
	if err := sqldb.UpdateByID(ctx, r.db, "suppliers", id, &row); err != nil {
		return nil, err
	}
	return r.GetSupplierByID(ctx, id)
}

// Materials -----------------------------------------------------------------

type materialRow struct {
	ID              string                `db:"id"`
	Name            string                `db:"name"`
	Description     string                `db:"description"`
	Category        material.CategoryEnum `db:"category"`
	Unit            material.Unit         `db:"unit"`
	PricePerUnit    float64               `db:"price_per_unit"`
	QuantityOnHand  float64               `db:"quantity_on_hand"`
	ReorderLevel    float64               `db:"reorder_level"`
	ReorderQuantity float64               `db:"reorder_quantity"`
	Tags            sqldb.JSON[[]string]  `db:"tags"`
	SupplierID      stdsql.NullString     `db:"supplier_id"`
	LastPriceUpdate sqldb.Time            `db:"last_price_update"`
	CreatedAt       sqldb.Time            `db:"created_at"`
	UpdatedAt       sqldb.Time            `db:"updated_at"`
}

func materialFromDomain(m *material.Material) materialRow {
	return materialRow{
		ID:              m.ID,
		Name:            m.Name,
		Description:     m.Description,
		Category:        m.Category,
		Unit:            m.Unit,
		PricePerUnit:    m.PricePerUnit,
		QuantityOnHand:  m.QuantityOnHand,
		ReorderLevel:    m.ReorderLevel,
		ReorderQuantity: m.ReorderQuantity,
		Tags:            sqldb.NewJSON(m.Tags),
		SupplierID:      sqldb.NullString(m.SupplierID),
		LastPriceUpdate: sqldb.T(m.LastPriceUpdate),
		CreatedAt:       sqldb.T(m.CreatedAt),
	}
}

func (row *materialRow) toDomain() material.Material {
	return material.Material{
		ID:              row.ID,
		Name:            row.Name,
		Description:     row.Description,
		Category:        row.Category,
		Unit:            row.Unit,
		PricePerUnit:    row.PricePerUnit,
		QuantityOnHand:  row.QuantityOnHand,
		ReorderLevel:    row.ReorderLevel,
		ReorderQuantity: row.ReorderQuantity,
		Tags:            row.Tags.V,
		SupplierID:      row.SupplierID.String,
		LastPriceUpdate: row.LastPriceUpdate.Time,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	}
}

// findMaterials runs q (on materials) and, with PopulateSupplier, loads
// the suppliers in one more query.
func (r *repo) findMaterials(ctx context.Context, opts *material.RetrieveOpts, q string, args ...any) ([]material.Material, error) {
	rows, err := selectIn[materialRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]material.Material, len(rows))
	supplierIDs := make([]string, 0, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
		supplierIDs = append(supplierIDs, out[i].SupplierID)
	}
	if opts == nil || !opts.PopulateSupplier {
		return out, nil
	}

	supplierIDs = uniq(supplierIDs)
	if len(supplierIDs) == 0 {
		return out, nil
	}
	sups, err := r.findSuppliers(ctx, `SELECT * FROM suppliers WHERE id IN (?)`, supplierIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*supplier.Supplier, len(sups))
	for i := range sups {
		byID[sups[i].ID] = &sups[i]
	}
	for i := range out {
		out[i].Supplier = byID[out[i].SupplierID]
	}
	return out, nil
}

// materialsByIDs loads the materials with ids, keyed by id.
func (r *repo) materialsByIDs(ctx context.Context, ids []string) (map[string]*material.Material, error) {
	ids = validIDs(ids)
	out := make(map[string]*material.Material, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	mats, err := r.findMaterials(ctx, nil, `SELECT * FROM materials WHERE id IN (?)`, ids)
	if err != nil {
		return nil, err
	}
	for i := range mats {
		out[mats[i].ID] = &mats[i]
	}
	return out, nil
}

func (r *repo) GetMaterials(ctx context.Context, options ...material.RetrieveOptsFunc) ([]material.Material, error) {
	return r.findMaterials(ctx, material.ParseRetrieveOpts(options...), `SELECT * FROM materials ORDER BY created_at, id`)
}

func (r *repo) GetMaterialByID(ctx context.Context, id string, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findMaterials(ctx, material.ParseRetrieveOpts(options...), `SELECT * FROM materials WHERE id = ?`, id))
}

func (r *repo) CreateMaterial(ctx context.Context, mat *material.Material, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	if err := r.checkMaterialRefs(mat); err != nil {
		return nil, err
	}
	row := materialFromDomain(mat)
	row.ID = ""
	if err := sqldb.Insert(ctx, r.db, "materials", &row); err != nil {
		return nil, err
	}
	return r.GetMaterialByID(ctx, row.ID, options...)
}

func (r *repo) UpdateMaterialByID(ctx context.Context, id string, mat *material.Material, options ...material.RetrieveOptsFunc) (*material.Material, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	if err := r.checkMaterialRefs(mat); err != nil {
		return nil, err
	}
	row := materialFromDomain(mat)
	if err := sqldb.UpdateByID(ctx, r.db, "materials", id, &row); err != nil {
		return nil, err
	}
	return r.GetMaterialByID(ctx, id, options...)
}

func (r *repo) checkMaterialRefs(mat *material.Material) error {
	if mat.SupplierID == "" {
		return nil
	}
	return sqldb.CheckID(mat.SupplierID)
}
