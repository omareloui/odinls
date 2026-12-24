package product

import (
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

type ProductService interface {
	GetProducts(claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Product, error)
	GetProductByID(claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	GetProductByVariantID(claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	CreateProduct(claims *jwtadapter.AccessClaims, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(claims *jwtadapter.AccessClaims, id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)

	// AddProductImage processes the image in r into its sizes, stores them
	// and appends the image to the product.
	AddProductImage(claims *jwtadapter.AccessClaims, id string, r io.Reader, alt string) (*Product, error)
	// UpdateProductImage sets an image's alt text and the variants it's
	// assigned to (variantIDs replaces the current assignment).
	UpdateProductImage(claims *jwtadapter.AccessClaims, id, imageID, alt string, variantIDs []string) (*Product, error)
	// ReorderProductImages sets the image order; imageIDs must list every
	// product image exactly once.
	ReorderProductImages(claims *jwtadapter.AccessClaims, id string, imageIDs []string) (*Product, error)
	// DeleteProductImage removes an image from the product, its variants and
	// the storage.
	DeleteProductImage(claims *jwtadapter.AccessClaims, id, imageID string) (*Product, error)

	// Storefront methods. They work with nil claims and only ever return
	// PublicProduct data.

	// GetPublishedProducts returns a page of the published catalog and the
	// total count of matches.
	GetPublishedProducts(claims *jwtadapter.AccessClaims, filter CatalogFilter, page Page) ([]PublicProduct, int, error)
	// GetPublishedProductBySlug finds a published product by its current or
	// a previous slug. redirectSlug is the current slug when slug is an old
	// one, and empty otherwise.
	GetPublishedProductBySlug(claims *jwtadapter.AccessClaims, slug string) (prod *PublicProduct, redirectSlug string, err error)
	// GetFeaturedProducts returns up to limit featured published products.
	GetFeaturedProducts(claims *jwtadapter.AccessClaims, limit int) ([]PublicProduct, error)
	// GetPublishedCategories summarizes the categories with published
	// products.
	GetPublishedCategories(claims *jwtadapter.AccessClaims) ([]CategorySummary, error)

	// ResolveLines prices the requested variants for the viewer (claims may
	// be nil) and flags lines that can't be ordered (unpublished, hidden,
	// sold out, not enough stock). Lines come back in request order.
	ResolveLines(claims *jwtadapter.AccessClaims, reqs []LineRequest) ([]CheckoutLine, error)
	// ReserveStock takes the lines' quantities off in-stock variants, all
	// or nothing: on failure (ErrOutOfStock) what was taken is restored.
	// It's a system-level call for order placement (no authorization).
	ReserveStock(lines []CheckoutLine) error
	// ReleaseStock gives reserved quantities back (e.g. when placing the
	// order fails, or it's canceled). System-level; failures are logged.
	ReleaseStock(lines []CheckoutLine)
}
