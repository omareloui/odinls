package product

type ProductRepository interface {
	GetProducts(opts ...RetrieveOptsFunc) ([]Product, error)
	GetProductByID(id string, opts ...RetrieveOptsFunc) (*Product, error)
	GetProductByVariantID(id string, opts ...RetrieveOptsFunc) (*Product, error)
	// GetProductBySlug returns the product whose current slug or slug
	// history matches slug.
	GetProductBySlug(slug string, opts ...RetrieveOptsFunc) (*Product, error)
	// SlugTaken reports whether a product other than excludeID uses slug as
	// its current slug or in its slug history.
	SlugTaken(slug, excludeID string) (bool, error)
	// FindPublishedProducts returns a page of published products matching
	// filter, and the total count of matches. Hidden variants and material
	// usage are stripped; products without a visible variant are left out.
	FindPublishedProducts(filter CatalogFilter, page Page) ([]Product, int, error)
	// GetPublishedProductBySlug is GetProductBySlug for the storefront: it
	// only matches published products, stripped like FindPublishedProducts.
	GetPublishedProductBySlug(slug string) (*Product, error)
	// GetPublishedCategories summarizes the categories that have published
	// products.
	GetPublishedCategories() ([]CategorySummary, error)
	// GetProductsByVariantIDs returns the products that have any of the
	// variants (published or not), without material usage.
	GetProductsByVariantIDs(variantIDs []string) ([]Product, error)
	// DecrementVariantStock atomically takes qty units off an in-stock
	// variant, returning ErrOutOfStock when fewer are left.
	DecrementVariantStock(variantID string, qty int) error
	// IncrementVariantStock gives qty units back to an in-stock variant.
	IncrementVariantStock(variantID string, qty int) error
	CreateProduct(prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	// UpdateProductImages replaces the product's images and, for every
	// variant id in variantImages, that variant's images.
	UpdateProductImages(id string, images []Image, variantImages map[string][]Image) (*Product, error)
}
