package product

import (
	"context"
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

type ProductService interface {
	GetProducts(ctx context.Context, claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Product, error)
	GetProductByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	GetProductByVariantID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Product, error)
	CreateProduct(ctx context.Context, claims *jwtadapter.AccessClaims, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)
	UpdateProductByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, prod *Product, opts ...RetrieveOptsFunc) (*Product, error)

	// AddProductImage processes the image in r into its sizes, stores them
	// and appends the image to the product.
	AddProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id string, r io.Reader, alt string) (*Product, error)
	// UpdateProductImage sets an image's alt text and the variants it's
	// assigned to (variantIDs replaces the current assignment).
	UpdateProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID, alt string, variantIDs []string) (*Product, error)
	// ReorderProductImages sets the image order; imageIDs must list every
	// product image exactly once.
	ReorderProductImages(ctx context.Context, claims *jwtadapter.AccessClaims, id string, imageIDs []string) (*Product, error)
	// DeleteProductImage removes an image from the product, its variants and
	// the storage.
	DeleteProductImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID string) (*Product, error)

	// Storefront methods. They work with nil claims and only ever return
	// PublicProduct data.

	// GetPublishedProducts returns a page of the published catalog and the
	// total count of matches.
	GetPublishedProducts(ctx context.Context, claims *jwtadapter.AccessClaims, filter CatalogFilter, page Page) ([]PublicProduct, int, error)
	// GetPublishedProductBySlug finds a published product by its current or
	// a previous slug. redirectSlug is the current slug when slug is an old
	// one, and empty otherwise.
	GetPublishedProductBySlug(ctx context.Context, claims *jwtadapter.AccessClaims, slug string) (prod *PublicProduct, redirectSlug string, err error)
	// GetFeaturedProducts returns up to limit featured published products.
	GetFeaturedProducts(ctx context.Context, claims *jwtadapter.AccessClaims, limit int) ([]PublicProduct, error)
	// GetPublishedCategories summarizes the categories with published
	// products.
	GetPublishedCategories(ctx context.Context, claims *jwtadapter.AccessClaims) ([]CategorySummary, error)

	// ResolveLines prices the requested variants for the viewer (claims may
	// be nil) and flags lines that can't be ordered (unpublished, hidden,
	// sold out, not enough stock). Lines come back in request order.
	ResolveLines(ctx context.Context, claims *jwtadapter.AccessClaims, reqs []LineRequest) ([]CheckoutLine, error)
	// ReserveStock takes the lines' quantities off in-stock variants, all
	// or nothing (one transaction, joining the caller's): ErrOutOfStock
	// when a line is short. It's a system-level call for order placement
	// (no authorization).
	ReserveStock(ctx context.Context, lines []CheckoutLine) error
	// ReleaseStock gives reserved quantities back (e.g. when an order is
	// canceled), all or nothing. System-level.
	ReleaseStock(ctx context.Context, lines []CheckoutLine) error
}
