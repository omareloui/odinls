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
	// filter, and the total count of matches.
	FindPublishedProducts(filter CatalogFilter, page Page) ([]Product, int, error)
	CreateProduct(prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	// UpdateProductImages replaces the product's images and, for every
	// variant id in variantImages, that variant's images.
	UpdateProductImages(id string, images []Image, variantImages map[string][]Image) (*Product, error)
}
