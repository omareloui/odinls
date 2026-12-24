package sql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/application/core/material"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type productRow struct {
	ID              string                                     `db:"id"`
	Number          uint8                                      `db:"number"`
	Name            string                                     `db:"name"`
	Description     string                                     `db:"description"`
	Category        product.CategoryEnum                       `db:"category"`
	Slug            string                                     `db:"slug"`
	Published       bool                                       `db:"published"`
	Featured        bool                                       `db:"featured"`
	DepositPercent  float64                                    `db:"deposit_percent"`
	Images          sqldb.JSON[[]product.Image]                `db:"images"`
	Personalization sqldb.JSON[[]product.PersonalizationField] `db:"personalization"`
	CreatedAt       sqldb.Time                                 `db:"created_at"`
	UpdatedAt       sqldb.Time                                 `db:"updated_at"`
}

type variantRow struct {
	ID             string                        `db:"id"`
	ProductID      string                        `db:"product_id"`
	Position       int                           `db:"position"`
	Suffix         string                        `db:"suffix"`
	Name           string                        `db:"name"`
	Description    string                        `db:"description"`
	Options        sqldb.JSON[map[string]string] `db:"options"`
	Price          float64                       `db:"price"`
	WholesalePrice float64                       `db:"wholesale_price"`
	TimeToCraft    time.Duration                 `db:"time_to_craft_ns"`
	Hidden         bool                          `db:"hidden"`
	StockMode      product.StockModeEnum         `db:"stock_mode"`
	StockQty       int                           `db:"stock_qty"`
	Images         sqldb.JSON[[]product.Image]   `db:"images"`
}

type variantMaterialRow struct {
	VariantID  string  `db:"variant_id"`
	MaterialID string  `db:"material_id"`
	Quantity   float64 `db:"quantity"`
	Position   int     `db:"position"`
}

type slugRow struct {
	Slug      string `db:"slug"`
	ProductID string `db:"product_id"`
	Position  int    `db:"position"`
}

func productFromDomain(p *product.Product) productRow {
	return productRow{
		ID:              p.ID,
		Number:          p.Number,
		Name:            p.Name,
		Description:     p.Description,
		Category:        p.Category,
		Slug:            p.Slug,
		Published:       p.Published,
		Featured:        p.Featured,
		DepositPercent:  p.DepositPercent,
		Images:          sqldb.NewJSON(p.Images),
		Personalization: sqldb.NewJSON(p.Personalization),
		CreatedAt:       sqldb.T(p.CreatedAt),
	}
}

func (row *productRow) toDomain() product.Product {
	return product.Product{
		ID:              row.ID,
		Number:          row.Number,
		Name:            row.Name,
		Description:     row.Description,
		Category:        row.Category,
		Slug:            row.Slug,
		Published:       row.Published,
		Featured:        row.Featured,
		DepositPercent:  row.DepositPercent,
		Images:          row.Images.V,
		Personalization: row.Personalization.V,
		CreatedAt:       row.CreatedAt.Time,
		UpdatedAt:       row.UpdatedAt.Time,
	}
}

func variantFromDomain(productID string, pos int, v *product.Variant) variantRow {
	return variantRow{
		ID:             v.ID,
		ProductID:      productID,
		Position:       pos,
		Suffix:         v.Suffix,
		Name:           v.Name,
		Description:    v.Description,
		Options:        sqldb.NewJSON(v.Options),
		Price:          v.Price,
		WholesalePrice: v.WholesalePrice,
		TimeToCraft:    v.TimeToCraft,
		Hidden:         v.Hidden,
		StockMode:      v.StockMode,
		StockQty:       v.StockQty,
		Images:         sqldb.NewJSON(v.Images),
	}
}

func (row *variantRow) toDomain() product.Variant {
	return product.Variant{
		ID:             row.ID,
		Suffix:         row.Suffix,
		Name:           row.Name,
		Description:    row.Description,
		Options:        row.Options.V,
		Price:          row.Price,
		WholesalePrice: row.WholesalePrice,
		TimeToCraft:    row.TimeToCraft,
		Hidden:         row.Hidden,
		StockMode:      row.StockMode,
		StockQty:       row.StockQty,
		Images:         row.Images.V,
	}
}

// productLoad says what loadProducts fills in.
type productLoad struct {
	// public keeps visible variants only (and never loads material usage).
	public bool
	// materials loads the variants' material usage.
	materials bool
	// populateMaterials fills MaterialUsage[].Material.
	populateMaterials bool
}

func loadFromOpts(opts *product.RetrieveOpts) productLoad {
	return productLoad{materials: true, populateMaterials: opts.PopulateUsedMaterial}
}

// loadProducts turns product rows into products: one query each for their
// variants, the variants' material usage and the slug history.
func (r *repo) loadProducts(ctx context.Context, rows []productRow, load productLoad) ([]product.Product, error) {
	out := make([]product.Product, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	productIDs := make([]string, len(rows))
	for i := range rows {
		productIDs[i] = rows[i].ID
		out[i] = rows[i].toDomain()
	}

	vq := `SELECT * FROM product_variants WHERE product_id IN (?)`
	if load.public {
		vq += ` AND hidden = 0`
	}
	variants, err := selectIn[variantRow](ctx, r.db, vq+` ORDER BY product_id, position`, productIDs)
	if err != nil {
		return nil, err
	}
	vs := make([]product.Variant, len(variants))
	for i := range variants {
		vs[i] = variants[i].toDomain()
	}

	if load.materials && !load.public && len(variants) > 0 {
		if err := r.attachMaterialUsage(ctx, vs, load.populateMaterials); err != nil {
			return nil, err
		}
	}

	byProduct := make(map[string][]product.Variant, len(rows))
	for i := range variants {
		byProduct[variants[i].ProductID] = append(byProduct[variants[i].ProductID], vs[i])
	}
	for i := range out {
		out[i].Variants = byProduct[out[i].ID]
	}

	if load.public {
		return out, nil
	}
	slugs, err := selectIn[slugRow](ctx, r.db,
		`SELECT * FROM product_slug_history WHERE product_id IN (?) ORDER BY product_id, position`, productIDs)
	if err != nil {
		return nil, err
	}
	sqldb.Attach(out, slugs,
		func(p *product.Product) string { return p.ID },
		func(s *slugRow) string { return s.ProductID },
		func(p *product.Product, rows []slugRow) {
			for _, s := range rows {
				p.SlugHistory = append(p.SlugHistory, s.Slug)
			}
		})
	return out, nil
}

func (r *repo) attachMaterialUsage(ctx context.Context, vs []product.Variant, populate bool) error {
	variantIDs := make([]string, len(vs))
	for i := range vs {
		variantIDs[i] = vs[i].ID
	}
	usage, err := selectIn[variantMaterialRow](ctx, r.db,
		`SELECT * FROM variant_materials WHERE variant_id IN (?) ORDER BY variant_id, position`, variantIDs)
	if err != nil {
		return err
	}

	var mats map[string]*material.Material
	if populate {
		materialIDs := make([]string, len(usage))
		for i := range usage {
			materialIDs[i] = usage[i].MaterialID
		}
		m, err := r.materialsByIDs(ctx, materialIDs)
		if err != nil {
			return err
		}
		mats = m
	}

	sqldb.Attach(vs, usage,
		func(v *product.Variant) string { return v.ID },
		func(u *variantMaterialRow) string { return u.VariantID },
		func(v *product.Variant, rows []variantMaterialRow) {
			v.MaterialUsage = make([]product.MaterialUsage, len(rows))
			for i, u := range rows {
				v.MaterialUsage[i] = product.MaterialUsage{MaterialID: u.MaterialID, Quantity: u.Quantity}
				if mats != nil {
					v.MaterialUsage[i].Material = mats[u.MaterialID]
				}
			}
		})
	return nil
}

func (r *repo) findProducts(ctx context.Context, load productLoad, q string, args ...any) ([]product.Product, error) {
	rows, err := selectIn[productRow](ctx, r.db, q, args...)
	if err != nil {
		return nil, err
	}
	return r.loadProducts(ctx, rows, load)
}

// productsByIDs loads the products with ids (and their material usage),
// keyed by id.
func (r *repo) productsByIDs(ctx context.Context, ids []string) (map[string]*product.Product, error) {
	ids = validIDs(ids)
	out := make(map[string]*product.Product, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	prods, err := r.findProducts(ctx, productLoad{materials: true}, `SELECT * FROM products WHERE id IN (?)`, ids)
	if err != nil {
		return nil, err
	}
	for i := range prods {
		out[prods[i].ID] = &prods[i]
	}
	return out, nil
}

func (r *repo) GetProducts(ctx context.Context, options ...product.RetrieveOptsFunc) ([]product.Product, error) {
	return r.findProducts(ctx, loadFromOpts(product.ParseRetrieveOpts(options...)),
		`SELECT * FROM products ORDER BY created_at, id`)
}

func (r *repo) GetProductByID(ctx context.Context, id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findProducts(ctx, loadFromOpts(product.ParseRetrieveOpts(options...)),
		`SELECT * FROM products WHERE id = ?`, id))
}

func (r *repo) GetProductByVariantID(ctx context.Context, id string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return first(r.findProducts(ctx, loadFromOpts(product.ParseRetrieveOpts(options...)),
		`SELECT p.* FROM products p JOIN product_variants v ON v.product_id = p.id WHERE v.id = ?`, id))
}

func (r *repo) GetProductBySlug(ctx context.Context, slug string, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	return first(r.findProducts(ctx, loadFromOpts(product.ParseRetrieveOpts(options...)),
		`SELECT * FROM products WHERE `+slugMatch+` ORDER BY (slug = ?) DESC LIMIT 1`, slug, slug, slug))
}

// slugMatch matches products whose current or a past slug is the arg (given
// twice).
const slugMatch = `(slug = ? OR id IN (SELECT product_id FROM product_slug_history WHERE slug = ?))`

func (r *repo) SlugTaken(ctx context.Context, slug, excludeID string) (bool, error) {
	if excludeID != "" {
		if err := sqldb.CheckID(excludeID); err != nil {
			return false, err
		}
	}
	taken, err := sqldb.Get[bool](ctx, r.db, `SELECT EXISTS (
		SELECT 1 FROM products WHERE slug = ? AND id <> ?
		UNION ALL
		SELECT 1 FROM product_slug_history WHERE slug = ? AND product_id <> ?)`,
		slug, excludeID, slug, excludeID)
	if err != nil {
		return false, err
	}
	return *taken, nil
}

// publishedWhere matches products the storefront can show: published, with
// at least one visible variant.
func publishedWhere() *sqldb.Where {
	return sqldb.NewWhere().
		And(`products.published = 1`).
		And(`EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id = products.id AND v.hidden = 0)`)
}

var publicLoad = productLoad{public: true}

func (r *repo) FindPublishedProducts(ctx context.Context, filter product.CatalogFilter, page product.Page) ([]product.Product, int, error) {
	page = page.Normalized()

	w := publishedWhere()
	if filter.Category != "" {
		w.And(`products.category = ?`, filter.Category)
	}
	if filter.FeaturedOnly {
		w.And(`products.featured = 1`)
	}
	join, order := "", `products.featured DESC, products.created_at DESC, products.id DESC`
	if q := strings.TrimSpace(filter.Query); q != "" {
		var cond string
		var args []any
		join, cond, order, args = r.db.Dialect().ProductSearch(q)
		w.And(cond, args...)
		order += `, products.id DESC`
	}
	if err := w.Err(); err != nil {
		return nil, 0, err
	}
	from := ` FROM products` + join + w.String()

	total, err := sqldb.Get[int](ctx, r.db, `SELECT COUNT(*)`+from, w.Args()...)
	if err != nil {
		return nil, 0, err
	}
	args := append(append([]any{}, w.Args()...), page.Size, page.Skip())
	prods, err := r.findProducts(ctx, publicLoad, `SELECT products.*`+from+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	return prods, *total, nil
}

func (r *repo) GetPublishedProductBySlug(ctx context.Context, slug string) (*product.Product, error) {
	w := publishedWhere().And(slugMatch, slug, slug)
	args := append(w.Args(), slug)
	return first(r.findProducts(ctx, publicLoad,
		`SELECT products.* FROM products`+w.String()+` ORDER BY (products.slug = ?) DESC LIMIT 1`, args...))
}

func (r *repo) GetPublishedCategories(ctx context.Context) ([]product.CategorySummary, error) {
	w := publishedWhere()
	rows, err := sqldb.Select[struct {
		Category product.CategoryEnum        `db:"category"`
		Count    int                         `db:"cnt"`
		Images   sqldb.JSON[[]product.Image] `db:"images"`
	}](ctx, r.db, `SELECT category, cnt, images FROM (
			SELECT products.category, products.images,
				COUNT(*) OVER (PARTITION BY products.category) AS cnt,
				ROW_NUMBER() OVER (PARTITION BY products.category
					ORDER BY products.featured DESC, products.created_at DESC, products.id DESC) AS rn
			FROM products`+w.String()+`
		) ranked
		WHERE rn = 1
		ORDER BY cnt DESC, category`, w.Args()...)
	if err != nil {
		return nil, err
	}

	out := make([]product.CategorySummary, len(rows))
	for i, row := range rows {
		p := product.Product{Images: row.Images.V}
		cover, _ := p.CoverImage()
		out[i] = product.CategorySummary{Category: row.Category, Count: row.Count, Cover: cover}
	}
	return out, nil
}

func (r *repo) GetProductsByVariantIDs(ctx context.Context, variantIDs []string) ([]product.Product, error) {
	variantIDs = validIDs(variantIDs)
	if len(variantIDs) == 0 {
		return []product.Product{}, nil
	}
	return r.findProducts(ctx, productLoad{},
		`SELECT * FROM products WHERE id IN (SELECT product_id FROM product_variants WHERE id IN (?)) ORDER BY created_at, id`,
		variantIDs)
}

func (r *repo) DecrementVariantStock(ctx context.Context, variantID string, qty int) error {
	if err := sqldb.CheckID(variantID); err != nil {
		return err
	}
	err := r.addVariantStock(ctx, variantID, -qty, `AND stock_qty >= ?`, qty)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return product.ErrOutOfStock
	}
	return err
}

func (r *repo) IncrementVariantStock(ctx context.Context, variantID string, qty int) error {
	if err := sqldb.CheckID(variantID); err != nil {
		return err
	}
	return r.addVariantStock(ctx, variantID, qty, "")
}

// addVariantStock adds delta to an in-stock variant's stock in one
// conditional update (cond adds to its WHERE), so the check and the change
// can't be split by another writer. No matching row is
// errs.ErrDocumentNotFound.
func (r *repo) addVariantStock(ctx context.Context, variantID string, delta int, cond string, condArgs ...any) error {
	return r.tx(ctx, func(ctx context.Context) error {
		args := append([]any{delta, variantID, product.InStock}, condArgs...)
		if err := sqldb.ExecOne(ctx, r.db,
			`UPDATE product_variants SET stock_qty = stock_qty + ? WHERE id = ? AND stock_mode = ? `+cond,
			args...); err != nil {
			return err
		}
		_, err := sqldb.Exec(ctx, r.db,
			`UPDATE products SET updated_at = ? WHERE id = (SELECT product_id FROM product_variants WHERE id = ?)`,
			sqldb.Now(), variantID)
		return err
	})
}

func (r *repo) CreateProduct(ctx context.Context, prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	row := productFromDomain(prod)
	row.ID = ""
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "products", &row); err != nil {
			return err
		}
		return r.saveProductChildren(ctx, row.ID, prod)
	})
	if err != nil {
		return nil, err
	}
	return r.GetProductByID(ctx, row.ID, options...)
}

func (r *repo) UpdateProductByID(ctx context.Context, id string, prod *product.Product, options ...product.RetrieveOptsFunc) (*product.Product, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	row := productFromDomain(prod)
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.UpdateByID(ctx, r.db, "products", id, &row); err != nil {
			return err
		}
		return r.saveProductChildren(ctx, id, prod)
	})
	if err != nil {
		return nil, err
	}
	return r.GetProductByID(ctx, id, options...)
}

// saveProductChildren syncs the product's variants (upserted by id, so
// cart and order references stay valid; the ones gone are deleted), their
// material usage and the slug history.
func (r *repo) saveProductChildren(ctx context.Context, productID string, prod *product.Product) error {
	keep := make([]string, len(prod.Variants))
	for i := range prod.Variants {
		v := &prod.Variants[i]
		if v.ID == "" {
			v.ID = ids.New()
		} else if err := sqldb.CheckID(v.ID); err != nil {
			return err
		}
		keep[i] = v.ID
		if err := r.upsertVariant(ctx, variantFromDomain(productID, i, v)); err != nil {
			return err
		}
	}

	if len(keep) == 0 {
		if _, err := sqldb.Exec(ctx, r.db, `DELETE FROM product_variants WHERE product_id = ?`, productID); err != nil {
			return err
		}
	} else {
		q, args, err := sqldb.In(`DELETE FROM product_variants WHERE product_id = ? AND id NOT IN (?)`, productID, keep)
		if err != nil {
			return err
		}
		if _, err := sqldb.Exec(ctx, r.db, q, args...); err != nil {
			return err
		}
	}

	for _, v := range prod.Variants {
		usage := make([]variantMaterialRow, len(v.MaterialUsage))
		for i, u := range v.MaterialUsage {
			if err := sqldb.CheckID(u.MaterialID); err != nil {
				return err
			}
			usage[i] = variantMaterialRow{MaterialID: u.MaterialID, Quantity: u.Quantity, Position: i}
		}
		if err := sqldb.ReplaceChildren(ctx, r.db, "variant_materials", "variant_id", v.ID, usage); err != nil {
			return err
		}
	}

	slugs := make([]slugRow, len(prod.SlugHistory))
	for i, s := range prod.SlugHistory {
		slugs[i] = slugRow{Slug: s, Position: i}
	}
	return sqldb.ReplaceChildren(ctx, r.db, "product_slug_history", "product_id", productID, slugs)
}

// upsertVariant inserts or updates the variant. A variant id another
// product owns is errs.ErrInvalidID.
func (r *repo) upsertVariant(ctx context.Context, v variantRow) error {
	n, err := sqldb.Exec(ctx, r.db, `INSERT INTO product_variants
		(id, product_id, position, suffix, name, description, options, price, wholesale_price,
		 time_to_craft_ns, hidden, stock_mode, stock_qty, images)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			position = excluded.position, suffix = excluded.suffix, name = excluded.name,
			description = excluded.description, options = excluded.options, price = excluded.price,
			wholesale_price = excluded.wholesale_price, time_to_craft_ns = excluded.time_to_craft_ns,
			hidden = excluded.hidden, stock_mode = excluded.stock_mode, stock_qty = excluded.stock_qty,
			images = excluded.images
		WHERE product_variants.product_id = excluded.product_id`,
		v.ID, v.ProductID, v.Position, v.Suffix, v.Name, v.Description, v.Options, v.Price, v.WholesalePrice,
		v.TimeToCraft, v.Hidden, v.StockMode, v.StockQty, v.Images)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: variant %s belongs to another product", errs.ErrInvalidID, v.ID)
	}
	return nil
}

func (r *repo) UpdateProductImages(ctx context.Context, id string, images []product.Image, variantImages map[string][]product.Image) (*product.Product, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.ExecOne(ctx, r.db, `UPDATE products SET images = ?, updated_at = ? WHERE id = ?`,
			sqldb.NewJSON(nonNil(images)), sqldb.Now(), id); err != nil {
			return err
		}
		for variantID, imgs := range variantImages {
			if err := sqldb.CheckID(variantID); err != nil {
				return err
			}
			if _, err := sqldb.Exec(ctx, r.db, `UPDATE product_variants SET images = ? WHERE id = ? AND product_id = ?`,
				sqldb.NewJSON(nonNil(imgs)), variantID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetProductByID(ctx, id)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
