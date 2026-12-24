package product

import "context"

type ProductRepository interface {
	GetProducts(ctx context.Context, opts ...RetrieveOptsFunc) ([]Product, error)
	GetProductByID(ctx context.Context, id string, opts ...RetrieveOptsFunc) (*Product, error)
	GetProductByVariantID(ctx context.Context, id string, opts ...RetrieveOptsFunc) (*Product, error)
	// GetProductBySlug returns the product whose current slug or slug
	// history matches slug.
	GetProductBySlug(ctx context.Context, slug string, opts ...RetrieveOptsFunc) (*Product, error)
	// SlugTaken reports whether a product other than excludeID uses slug as
	// its current slug or in its slug history.
	SlugTaken(ctx context.Context, slug, excludeID string) (bool, error)
	// FindPublishedProducts returns a page of published products matching
	// filter, and the total count of matches. Hidden variants and material
	// usage are stripped; products without a visible variant are left out.
	FindPublishedProducts(ctx context.Context, filter CatalogFilter, page Page) ([]Product, int, error)
	// GetPublishedProductBySlug is GetProductBySlug for the storefront: it
	// only matches published products, stripped like FindPublishedProducts.
	GetPublishedProductBySlug(ctx context.Context, slug string) (*Product, error)
	// GetPublishedCategories summarizes the categories that have published
	// products.
	GetPublishedCategories(ctx context.Context) ([]CategorySummary, error)
	// GetProductsByVariantIDs returns the products that have any of the
	// variants (published or not), without material usage.
	GetProductsByVariantIDs(ctx context.Context, variantIDs []string) ([]Product, error)
	// DecrementVariantStock atomically takes qty units off an in-stock
	// variant, returning ErrOutOfStock when fewer are left.
	DecrementVariantStock(ctx context.Context, variantID string, qty int) error
	// IncrementVariantStock gives qty units back to an in-stock variant.
	IncrementVariantStock(ctx context.Context, variantID string, qty int) error
	CreateProduct(ctx context.Context, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(ctx context.Context, id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	// UpdateProductImages replaces the product's images and, for every
	// variant id in variantImages, that variant's images.
	UpdateProductImages(ctx context.Context, id string, images []Image, variantImages map[string][]Image) (*Product, error)
}
